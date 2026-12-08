package learning

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// Copy mode allocates IDs above the destination high water marks. References
// are rewritten against the same archive, never against an unrelated ID.
func planArchiveCopy(tx *gorm.DB, in Archive) (map[string][][]*string, error) {
	pending := make(map[string][][]*string, len(archiveTables))
	ids := make(map[string]map[string]string, len(archiveTables))
	var positions map[string]int64
	for _, table := range archiveTables {
		rows := in.Tables[table.name]
		ids[table.name] = make(map[string]string, len(rows))
		if len(rows) == 0 {
			continue
		}
		columns := strings.Fields(table.columns)
		var base int64
		if columns[0] == "id" {
			var err error
			base, err = archiveCopyBase(tx, table.name)
			if err != nil {
				return nil, err
			}
		}
		var reusedCategories map[string]string
		if table.name == "categories" {
			var err error
			reusedCategories, positions, err = matchArchiveCategories(tx, table, rows)
			if err != nil {
				return nil, err
			}
		}
		var destinationSigns map[[2]string][][]*string
		if table.name == "road_signs" {
			existing, err := exportArchiveTable(tx, table)
			if err != nil {
				return nil, err
			}
			destinationSigns = make(map[[2]string][][]*string)
			for _, row := range existing {
				if key, ok := activeArchiveSign(columns, row); ok {
					destinationSigns[key] = append(destinationSigns[key], row)
				}
			}
		}
		for _, source := range rows {
			oldID := *source[0]
			if id := reusedCategories[oldID]; id != "" {
				ids[table.name][oldID] = id
				continue
			}
			row := slices.Clone(source)
			if columns[0] == "id" {
				if base == math.MaxInt64 {
					return nil, Invalid("không còn ID khả dụng cho bảng " + table.name)
				}
				base++
				id := strconv.FormatInt(base, 10)
				row[0] = &id
			}
			for field, parent := range archiveReferences[table.name] {
				i := slices.Index(columns, field)
				if source[i] != nil {
					id := ids[parent][*source[i]]
					row[i] = &id
				}
			}
			switch table.name {
			case "road_signs":
				if key, ok := activeArchiveSign(columns, row); ok && len(destinationSigns[key]) > 0 {
					existing := destinationSigns[key]
					row[0] = existing[0][0]
					same, err := equalArchiveRow(table.name, columns, row, existing[0])
					if err != nil {
						return nil, err
					}
					if len(existing) != 1 || !same {
						return nil, fmt.Errorf("%w: biển báo ID %s có cùng mã và hạng nhưng khác nội dung hoặc chủ đề", ErrArchiveConflict, oldID)
					}
					ids[table.name][oldID] = *row[0]
					continue
				}
			case "questions":
				category := row[slices.Index(columns, "category_id")]
				if category != nil && positions[*category] > 0 {
					i := slices.Index(columns, "position")
					if row[i] == nil {
						return nil, Invalid("câu hỏi thiếu vị trí: ID " + oldID)
					}
					position, err := strconv.ParseInt(*row[i], 10, 64)
					if err != nil || position <= 0 || position > math.MaxInt64-positions[*category] {
						return nil, Invalid("vị trí câu hỏi không hợp lệ: ID " + oldID)
					}
					shifted := strconv.FormatInt(position+positions[*category], 10)
					row[i] = &shifted
				}
			case "answers":
				label, order := slices.Index(columns, "label"), slices.Index(columns, "order")
				if row[label] != nil && *row[label] == "archived-"+oldID && row[order] != nil && *row[order] == "-"+oldID {
					archivedLabel, archivedOrder := "archived-"+*row[0], "-"+*row[0]
					row[label], row[order] = &archivedLabel, &archivedOrder
				}
			case "exam_templates":
				i := slices.Index(columns, "config")
				if row[i] != nil {
					config, err := remapArchiveTemplate(*row[i], ids)
					if err != nil {
						return nil, err
					}
					row[i] = &config
				}
			}
			ids[table.name][oldID] = *row[0]
			pending[table.name] = append(pending[table.name], row)
		}
	}
	return pending, nil
}

func archiveCopyBase(tx *gorm.DB, table string) (int64, error) {
	var id int64
	query := "SELECT max(coalesce(max(id), 0), coalesce((SELECT seq FROM sqlite_sequence WHERE name = ?), 0)) FROM " + table
	if tx.Dialector.Name() == "postgres" {
		query = "SELECT greatest(coalesce(max(id), 0), coalesce(pg_sequence_last_value(pg_get_serial_sequence(?, 'id')::regclass), 0)) FROM " + table
	}
	err := tx.Raw(query, table).Scan(&id).Error
	return id, err
}

func matchArchiveCategories(tx *gorm.DB, table archiveTable, incoming [][]*string) (map[string]string, map[string]int64, error) {
	existing, err := exportArchiveTable(tx, table)
	if err != nil {
		return nil, nil, err
	}
	columns := strings.Fields(table.columns)
	deleted := slices.Index(columns, "deleted_at")
	kind, name, description := slices.Index(columns, "type"), slices.Index(columns, "name"), slices.Index(columns, "description")
	signature := func(row []*string) [3]string {
		var out [3]string
		for i, field := range [3]int{kind, name, description} {
			if row[field] != nil {
				out[i] = *row[field]
			}
		}
		return out
	}
	destinations := make(map[[3]string][]string)
	for _, row := range existing {
		if row[deleted] == nil {
			key := signature(row)
			destinations[key] = append(destinations[key], *row[0])
		}
	}
	matches := make(map[string]string)
	for _, row := range incoming {
		key := signature(row)
		if row[deleted] == nil && len(destinations[key]) == 1 {
			matches[*row[0]] = destinations[key][0]
			delete(destinations, key) // Keep distinct source categories distinct.
		}
	}
	positions := make(map[string]int64)
	if len(matches) == 0 {
		return matches, positions, nil
	}
	var maxima []struct {
		CategoryID int64
		Position   int64
	}
	err = tx.Raw("SELECT category_id, coalesce(max(position), 0) AS position FROM questions GROUP BY category_id").Scan(&maxima).Error
	for _, maximum := range maxima {
		positions[strconv.FormatInt(maximum.CategoryID, 10)] = maximum.Position
	}
	return matches, positions, err
}

func activeArchiveSign(columns []string, row []*string) ([2]string, bool) {
	code, license := row[slices.Index(columns, "code")], row[slices.Index(columns, "license_type")]
	if row[slices.Index(columns, "deleted_at")] != nil || code == nil || license == nil {
		return [2]string{}, false
	}
	return [2]string{*code, *license}, true
}

func remapArchiveTemplate(raw string, ids map[string]map[string]string) (string, error) {
	var config GenerateInput
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return "", err
	}
	for i := range config.Quotas {
		id := ids["categories"][strconv.FormatUint(uint64(config.Quotas[i].CategoryID), 10)]
		value, err := strconv.ParseUint(id, 10, strconv.IntSize)
		if err != nil {
			return "", err
		}
		config.Quotas[i].CategoryID = uint(value)
	}
	for i, questionID := range config.QuestionIDs {
		id := ids["questions"][strconv.FormatUint(uint64(questionID), 10)]
		value, err := strconv.ParseUint(id, 10, strconv.IntSize)
		if err != nil {
			return "", err
		}
		config.QuestionIDs[i] = uint(value)
	}
	encoded, err := json.Marshal(config)
	return string(encoded), err
}
