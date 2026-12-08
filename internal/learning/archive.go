package learning

import (
	"context"
	"database/sql"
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

var ErrArchiveConflict = errors.New("xung đột với học liệu đích")

// Archive contains database values for shared learning content only. Strings
// preserve exact IDs and numbers across browsers; nil preserves SQL NULL.
type Archive struct {
	Version int                    `json:"version"`
	Tables  map[string][][]*string `json:"tables"`
}

// ArchiveImportReceipt makes a copied file safe to retry after a lost response.
type ArchiveImportReceipt struct {
	Digest    string `gorm:"primaryKey;size:64"`
	CreatedAt time.Time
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

func (s *Service) ImportArchive(ctx context.Context, in Archive, copyDigest string) (map[string]int, error) {
	if in.Version != archiveVersion || len(in.Tables) != len(archiveTables) {
		return nil, Invalid("tệp học liệu không đúng định dạng hoặc phiên bản")
	}
	total := 0
	for _, table := range archiveTables {
		rows := in.Tables[table.name]
		if rows == nil {
			return nil, Invalid("tệp thiếu bảng " + table.name)
		}
		total += len(rows)
	}
	if total == 0 {
		return nil, Invalid("tệp không có học liệu để nhập")
	}
	index, err := indexArchive(in)
	if err != nil {
		return nil, err
	}

	counts := make(map[string]int, len(archiveTables))
	for _, table := range archiveTables {
		counts[table.name] = 0
	}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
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
		var pending map[string][][]*string
		var err error
		copyMode := copyDigest != ""
		if copyMode {
			receipt := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&ArchiveImportReceipt{Digest: copyDigest})
			if receipt.Error != nil || receipt.RowsAffected == 0 {
				return receipt.Error
			}
			pending, err = planArchiveCopy(tx, in)
		} else {
			pending, err = planArchiveImport(tx, in, index)
		}
		if err != nil {
			return err
		}
		for _, table := range archiveTables {
			count, err := importArchiveTable(tx, table, pending[table.name], copyMode)
			if err != nil {
				return err
			}
			counts[table.name] = count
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
	if err != nil {
		return nil, err
	}
	return counts, nil
}

func importArchiveTable(tx *gorm.DB, table archiveTable, rows [][]*string, copyMode bool) (int, error) {
	columns := strings.Fields(table.columns)
	count := 0
	for start := 0; start < len(rows); start += 50 {
		batch := rows[start:min(start+50, len(rows))]
		values := make([]map[string]any, len(batch))
		for i, row := range batch {
			record := make(map[string]any, len(columns))
			for j, column := range columns {
				value, err := archiveValue(column, row[j])
				if err != nil {
					return 0, Invalid(fmt.Sprintf("bảng %s, dòng %d có trường %s không hợp lệ", table.name, start+i+1, column))
				}
				record[column] = value
			}
			values[i] = record
		}
		insert := tx.Table(table.name)
		if copyMode && table.name == "crawl_records" {
			// Keep the destination's crawl history for a source key it already
			// knows. The imported question still has its source URL.
			insert = insert.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "source"}, {Name: "license_type"}, {Name: "remote_id"}},
				DoNothing: true,
			})
		}
		result := insert.Create(&values)
		if err := result.Error; err != nil {
			if translator, ok := tx.Dialector.(gorm.ErrorTranslator); ok &&
				errors.Is(translator.Translate(err), gorm.ErrDuplicatedKey) {
				return 0, fmt.Errorf("%w: bảng %s có bản ghi vi phạm ràng buộc duy nhất", ErrArchiveConflict, table.name)
			}
			return 0, fmt.Errorf("import %s: %w", table.name, err)
		}
		count += int(result.RowsAffected)
	}
	return count, nil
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
