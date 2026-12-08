package learning

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

type archiveIndex map[string]map[string][]*string

var archiveReferences = map[string]map[string]string{
	"road_signs":      {"category_id": "categories"},
	"questions":       {"road_sign_id": "road_signs", "category_id": "categories"},
	"answers":         {"question_id": "questions"},
	"test_questions":  {"question_id": "questions", "test_id": "tests"},
	"crawl_records":   {"question_id": "questions"},
	"common_mistakes": {"question_id": "questions"},
}

func indexArchive(in Archive) (archiveIndex, error) {
	index := make(archiveIndex, len(archiveTables))
	for _, table := range archiveTables {
		columns := strings.Fields(table.columns)
		rows := in.Tables[table.name]
		keys := make(map[string][]*string, len(rows))
		for i, row := range rows {
			if len(row) != len(columns) || row[0] == nil {
				return nil, Invalid(fmt.Sprintf("bảng %s, dòng %d không hợp lệ", table.name, i+1))
			}
			key, err := strconv.ParseInt(*row[0], 10, 64)
			if err != nil || key <= 0 || *row[0] != strconv.FormatInt(key, 10) {
				return nil, Invalid(fmt.Sprintf("bảng %s, dòng %d có khóa không hợp lệ", table.name, i+1))
			}
			if keys[*row[0]] != nil {
				return nil, Invalid(fmt.Sprintf("bảng %s có ID %s lặp lại trong tệp", table.name, *row[0]))
			}
			keys[*row[0]] = row
		}
		index[table.name] = keys
	}
	for _, table := range archiveTables {
		for column, parent := range archiveReferences[table.name] {
			field := slices.Index(strings.Fields(table.columns), column)
			for _, row := range in.Tables[table.name] {
				if row[field] != nil && index[parent][*row[field]] == nil {
					return nil, Invalid(fmt.Sprintf("bảng %s, ID %s tham chiếu %s không có trong tệp", table.name, *row[0], parent))
				}
			}
		}
	}
	return index, index.validateTemplateReferences()
}

func (index archiveIndex) validateTemplateReferences() error {
	for id, row := range index["exam_templates"] {
		raw := row[len(row)-1] // config is the final column in archive version 1.
		if raw == nil {
			continue
		}
		var config GenerateInput
		if err := json.Unmarshal([]byte(*raw), &config); err != nil {
			return Invalid(fmt.Sprintf("bảng exam_templates, ID %s có cấu hình không hợp lệ", id))
		}
		for _, quota := range config.Quotas {
			if index["categories"][strconv.FormatUint(uint64(quota.CategoryID), 10)] == nil {
				return Invalid(fmt.Sprintf("bảng exam_templates, ID %s tham chiếu chủ đề không có trong tệp", id))
			}
		}
		for _, questionID := range config.QuestionIDs {
			if index["questions"][strconv.FormatUint(uint64(questionID), 10)] == nil {
				return Invalid(fmt.Sprintf("bảng exam_templates, ID %s tham chiếu câu hỏi không có trong tệp", id))
			}
		}
	}
	return nil
}

func planArchiveImport(tx *gorm.DB, in Archive, source archiveIndex) (map[string][][]*string, error) {
	pending := make(map[string][][]*string, len(archiveTables))
	matched := make(archiveIndex, len(archiveTables))
	for _, table := range archiveTables {
		// These child rows change the meaning of a question or test. Reuse a
		// destination parent only when its full child set matches the archive.
		var parent, reference string
		switch table.name {
		case "answers":
			parent, reference = "questions", "question_id"
		case "test_questions":
			parent, reference = "tests", "test_id"
		}
		parents := matched[parent]
		rows := in.Tables[table.name]
		if len(rows) == 0 && len(parents) == 0 {
			continue
		}
		columns := strings.Fields(table.columns)
		parentField := slices.Index(columns, reference)
		existing, err := exportArchiveTable(tx, table)
		if err != nil {
			return nil, fmt.Errorf("compare archive %s: %w", table.name, err)
		}
		same := make(map[string][]*string)
		for _, current := range existing {
			id := *current[0]
			if incoming := source[table.name][id]; incoming != nil {
				equal, err := equalArchiveRow(table.name, columns, incoming, current)
				if err != nil {
					return nil, err
				}
				if !equal {
					return nil, fmt.Errorf("%w: bảng %s, ID %s có nội dung khác", ErrArchiveConflict, table.name, id)
				}
				same[id] = incoming
			} else if parentField >= 0 && current[parentField] != nil && parents[*current[parentField]] != nil {
				return nil, archiveChildConflict(table.name, parent, *current[parentField])
			}
		}
		matched[table.name] = same
		for _, row := range rows {
			if same[*row[0]] != nil {
				continue
			}
			if parentField >= 0 && row[parentField] != nil && parents[*row[parentField]] != nil {
				return nil, archiveChildConflict(table.name, parent, *row[parentField])
			}
			pending[table.name] = append(pending[table.name], row)
		}
		if table.name == "road_signs" {
			if err := checkArchiveRoadSignCodes(columns, pending[table.name], existing); err != nil {
				return nil, err
			}
		}
	}
	return pending, nil
}

func checkArchiveRoadSignCodes(columns []string, incoming, existing [][]*string) error {
	deleted := slices.Index(columns, "deleted_at")
	code, license := slices.Index(columns, "code"), slices.Index(columns, "license_type")
	type signKey struct{ code, license string }
	live := make(map[signKey]string)
	for _, row := range existing {
		if row[deleted] == nil && row[code] != nil && row[license] != nil {
			live[signKey{*row[code], *row[license]}] = *row[0]
		}
	}
	for _, row := range incoming {
		if row[deleted] != nil || row[code] == nil || row[license] == nil {
			continue
		}
		if id := live[signKey{*row[code], *row[license]}]; id != "" && id != *row[0] {
			return fmt.Errorf("%w: bảng road_signs, ID %s trùng mã và hạng với ID %s ở máy đích", ErrArchiveConflict, *row[0], id)
		}
	}
	return nil
}

func archiveChildConflict(table, parent, parentID string) error {
	return fmt.Errorf("%w: bảng %s có liên kết khác cho %s ID %s", ErrArchiveConflict, table, parent, parentID)
}

func equalArchiveRow(table string, columns []string, incoming, current []*string) (bool, error) {
	for i, column := range columns {
		if column == "created_at" || column == "updated_at" {
			continue
		}
		then, err := archiveValue(column, incoming[i])
		if err != nil {
			return false, Invalid(fmt.Sprintf("bảng %s, ID %s có trường %s không hợp lệ", table, *incoming[0], column))
		}
		now, err := archiveValue(column, current[i])
		if err != nil {
			return false, fmt.Errorf("compare archive %s.%s: %w", table, column, err)
		}
		if timestamp, ok := then.(time.Time); ok {
			other, ok := now.(time.Time)
			difference := timestamp.Sub(other)
			if !ok || difference <= -time.Microsecond || difference >= time.Microsecond {
				return false, nil
			}
		} else if then != now {
			return false, nil
		}
	}
	return true, nil
}
