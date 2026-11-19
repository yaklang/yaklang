package ssadb

import (
	"fmt"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils/diagnostics"
)

// irIndexBatchChunk bounds the rows per CreateInBatches call so the bind-parameter
// count stays under SQLite's MAX_VARIABLE_NUMBER=250000 ceiling. 1000 rows is
// safe for the IrIndex model and reduces the number of INSERT statements.
const irIndexBatchChunk = 1000

// IrIndex is the database model for index entries (normalized with IDs).
type IrIndex struct {
	Model

	ProgramName string `json:"program_name" gorm:"not null"`
	ValueID     int64  `json:"value_id" gorm:"not null"`

	VariableID *int64 `json:"variable_id"`
	ClassID    *int64 `json:"class_id"`
	FieldID    *int64 `json:"field_id"`

	// scope
	ScopeName string `json:"scope_name"`

	// for object-key-member search
	// owner id + field id -> member
	OwnerValueID *int64 `json:"owner_value_id"`

	VersionID int64 `json:"version_id"`
}

func (i *IrIndex) TableName() string {
	return TableIrIndices
}

func CreateIndex(progName string) *IrIndex {
	ret := &IrIndex{
		ProgramName: progName,
	}
	return ret
}

func SaveIrIndex(db *gorm.DB, idx *IrIndex) {
	if idx == nil || db == nil {
		return
	}
	SaveIrIndexBatch(db, []*IrIndex{idx})
}

func SaveIrIndexBatch(db *gorm.DB, items []*IrIndex) error {
	if db == nil || len(items) == 0 {
		return nil
	}
	items = dedupeIndexBatch(items)
	err := diagnostics.TrackLow("Database.SaveIRIndexBatch", func() error {
		// ux_ir_indices_relationship is the authority on uniqueness. The bare
		// conflict spec matches any constraint, including that expression index.
		if err := db.Set("gorm:insert_option", "ON CONFLICT DO NOTHING").CreateInBatches(items, irIndexBatchChunk).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		fmt.Printf("SaveIrIndexBatch failed: %v\n", err)
	}
	return err
}

type IrVariable struct {
	VariableName string
	ValueID      int64
	VersionID    int64
}

func GetScope(programName, scopeName string, cache *NameCache) ([]IrVariable, error) {
	db := GetDB()
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if scopeName == "" {
		return []IrVariable{}, nil
	}

	// Select raw data from indices
	type result struct {
		VariableID *int64
		ValueID    int64
		VersionID  int64
	}
	var results []result

	err := db.Model(&IrIndex{}).
		Select("variable_id, value_id, version_id").
		Where("program_name = ? AND scope_name = ? AND deleted_at IS NULL", programName, scopeName).
		Where(`version_id = (
			SELECT max(sub.version_id) FROM ` + TableIrIndices + ` AS sub
			WHERE sub.variable_id = ` + TableIrIndices + `.variable_id
			  AND sub.scope_name = ` + TableIrIndices + `.scope_name
			  AND sub.program_name = ` + TableIrIndices + `.program_name
		)`).Scan(&results).Error

	if err != nil {
		return nil, err
	}

	// Resolve names locally using cache
	ret := make([]IrVariable, 0, len(results))
	for _, res := range results {
		if res.VariableID == nil {
			continue
		}
		name := cache.GetName(*res.VariableID)
		if name == "" {
			continue
		}
		ret = append(ret, IrVariable{
			VariableName: name,
			ValueID:      res.ValueID,
			VersionID:    res.VersionID,
		})
	}
	return ret, nil
}

// dedupeIndexBatch drops relationships repeated inside one batch, so the
// ordinary write path never sends the same row twice. Cross-batch repeats are
// left to the UNIQUE index.
func dedupeIndexBatch(items []*IrIndex) []*IrIndex {
	if len(items) < 2 {
		return items
	}
	seen := make(map[indexBatchKey]struct{}, len(items))
	out := items[:0]
	for _, item := range items {
		if item == nil {
			continue
		}
		key := indexBatchKey{
			program:  item.ProgramName,
			scope:    item.ScopeName,
			value:    item.ValueID,
			version:  item.VersionID,
			variable: nullableID(item.VariableID),
			class:    nullableID(item.ClassID),
			field:    nullableID(item.FieldID),
			owner:    nullableID(item.OwnerValueID),
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, item)
	}
	return out
}

// nullableID maps a NULL id to -1, the sentinel the unique index uses.
func nullableID(id *int64) int64 {
	if id == nil {
		return -1
	}
	return *id
}

type indexBatchKey struct {
	program, scope                                string
	value, version, variable, class, field, owner int64
}
