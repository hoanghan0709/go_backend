package learning

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ArchiveMaxBytes = 64 << 20
const archiveVersion = 1

var ErrArchiveTargetNotEmpty = errors.New("cơ sở dữ liệu đích đã có học liệu")

// Archive contains database values for shared learning content only. Strings
// preserve exact IDs and numbers across browsers; nil preserves SQL NULL.
type Archive struct {
	Version int                    `json:"version"`
	Tables  map[string][][]*string `json:"tables"`
}

type archiveTable struct {
	name    string
	columns string
}

const archiveModelColumns = "id created_at updated_at deleted_at "

// Keep dependencies first. Version 1 uses this fixed column order.
var archiveTables = []archiveTable{
	{"categories", archiveModelColumns + "type name description"},
	{"road_signs", archiveModelColumns + "code name image meaning description sign_type license_type category_id published"},
	{"questions", archiveModelColumns + "road_sign_id title content image explanation source_url published is_critical position license_type category_id"},
	{"answers", archiveModelColumns + "content label order is_correct question_id"},
	{"tests", archiveModelColumns + "category_type license_type version published critical_fail name description duration total_question passing_score"},
	{"test_questions", archiveModelColumns + "test_id question_id order score"},
	{"exam_templates", archiveModelColumns + "name license_type category_type published config"},
	{"crawl_records", "id source license_type remote_id question_id source_url fingerprint created_at"},
	{"study_lessons", "id license_type title content source_url published"},
	{"common_mistakes", "question_id"},
}

func (s *Service) ExportArchive(ctx context.Context) (Archive, error) {
	out := Archive{Version: archiveVersion, Tables: make(map[string][][]*string, len(archiveTables))}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, table := range archiveTables {
			rows, err := exportArchiveTable(tx, table)
			if err != nil {
				return fmt.Errorf("export %s: %w", table.name, err)
			}
			out.Tables[table.name] = rows
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return out, err
}

func exportArchiveTable(tx *gorm.DB, table archiveTable) ([][]*string, error) {
	columns := strings.Fields(table.columns)
	selected := make([]clause.Column, len(columns))
	for i, column := range columns {
		selected[i] = clause.Column{Name: column}
	}
	query := tx.Table(table.name).Clauses(clause.Select{Columns: selected}).Order(columns[0])
	rows, err := query.Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([][]*string, 0)
	for rows.Next() {
		values := make([]*string, len(columns))
		dest := make([]any, len(columns))
		for i := range dest {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		out = append(out, values)
	}
	return out, rows.Err()
}

func (s *Service) ImportArchive(ctx context.Context, in Archive) (map[string]int, error) {
	if in.Version != archiveVersion || len(in.Tables) != len(archiveTables) {
		return nil, Invalid("tệp học liệu không đúng định dạng hoặc phiên bản")
	}
	counts := make(map[string]int, len(archiveTables))
	total := 0
	for _, table := range archiveTables {
		rows := in.Tables[table.name]
		if rows == nil {
			return nil, Invalid("tệp thiếu bảng " + table.name)
		}
		counts[table.name] = len(rows)
		total += len(rows)
	}
	if total == 0 {
		return nil, Invalid("tệp không có học liệu để nhập")
	}

	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		postgres := tx.Dialector.Name() == "postgres"
		if postgres {
			names := make([]string, 0, len(archiveTables))
			for _, table := range archiveTables {
				names = append(names, table.name)
			}
			if err := tx.Exec("SET LOCAL lock_timeout = '10s'").Error; err != nil {
				return err
			}
			if err := tx.Exec("LOCK TABLE " + strings.Join(names, ", ") + " IN SHARE ROW EXCLUSIVE MODE").Error; err != nil {
				return err
			}
		}
		for _, table := range archiveTables {
			var exists bool
			if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM " + table.name + ")").Scan(&exists).Error; err != nil {
				return err
			}
			if exists {
				return ErrArchiveTargetNotEmpty
			}
		}
		for _, table := range archiveTables {
			if err := importArchiveTable(tx, table, in.Tables[table.name]); err != nil {
				return err
			}
		}
		for _, table := range []string{"crawl_records", "common_mistakes"} {
			var orphan bool
			query := "SELECT EXISTS (SELECT 1 FROM " + table + " AS ref WHERE NOT EXISTS (SELECT 1 FROM questions WHERE id = ref.question_id))"
			if err := tx.Raw(query).Scan(&orphan).Error; err != nil {
				return err
			}
			if orphan {
				return Invalid("bảng " + table + " tham chiếu câu hỏi không tồn tại")
			}
		}
		if postgres {
			for _, table := range archiveTables {
				if strings.HasPrefix(table.columns, "id ") && counts[table.name] > 0 {
					if err := advanceArchiveSequence(tx, table.name); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	return counts, err
}

func importArchiveTable(tx *gorm.DB, table archiveTable, rows [][]*string) error {
	columns := strings.Fields(table.columns)
	for start := 0; start < len(rows); start += 50 {
		batch := rows[start:min(start+50, len(rows))]
		values := make([]map[string]any, len(batch))
		for i, row := range batch {
			if len(row) != len(columns) || row[0] == nil {
				return Invalid(fmt.Sprintf("bảng %s, dòng %d không hợp lệ", table.name, start+i+1))
			}
			key, err := strconv.ParseInt(*row[0], 10, 64)
			if err != nil || key <= 0 {
				return Invalid(fmt.Sprintf("bảng %s, dòng %d có khóa không hợp lệ", table.name, start+i+1))
			}
			record := make(map[string]any, len(columns))
			for j, column := range columns {
				value, err := archiveValue(column, row[j])
				if err != nil {
					return Invalid(fmt.Sprintf("bảng %s, dòng %d có trường %s không hợp lệ", table.name, start+i+1, column))
				}
				record[column] = value
			}
			values[i] = record
		}
		if err := tx.Table(table.name).Create(&values).Error; err != nil {
			return fmt.Errorf("import %s: %w", table.name, err)
		}
	}
	return nil
}

func archiveValue(column string, value *string) (any, error) {
	if value == nil {
		return nil, nil
	}
	switch column {
	case "created_at", "updated_at", "deleted_at":
		return time.Parse(time.RFC3339Nano, *value)
	case "published", "critical_fail", "is_critical", "is_correct":
		return strconv.ParseBool(*value)
	case "score":
		return strconv.ParseFloat(*value, 64)
	case "config":
		var config GenerateInput
		if err := json.Unmarshal([]byte(*value), &config); err != nil {
			return nil, err
		}
		return *value, nil
	case "order", "position", "duration", "total_question", "passing_score":
		return strconv.ParseInt(*value, 10, 64)
	default:
		if column == "id" || strings.HasSuffix(column, "_id") {
			return strconv.ParseInt(*value, 10, 64)
		}
		return *value, nil
	}
}

func advanceArchiveSequence(tx *gorm.DB, table string) error {
	// RESTART is transactional, unlike setval, and never lowers the next ID.
	query := fmt.Sprintf(`DO $$
DECLARE
    sequence_name regclass := pg_get_serial_sequence('%[1]s', 'id');
    next_id bigint;
BEGIN
    IF sequence_name IS NULL THEN
        RAISE EXCEPTION 'Missing ID sequence for %[1]s';
    END IF;
    SELECT greatest(coalesce(max(id), 0) + 1,
                    coalesce(pg_sequence_last_value(sequence_name) + 1, 1))
      INTO next_id FROM %[1]s;
    EXECUTE format('ALTER SEQUENCE %%s RESTART WITH %%s', sequence_name, next_id);
END $$;`, table)
	return tx.Exec(query).Error
}
