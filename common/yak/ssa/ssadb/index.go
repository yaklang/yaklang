package ssadb

import (
	"fmt"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils/diagnostics"
)

// irIndexBatchChunk bounds the number of rows and bindings per INSERT.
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

// Exclude soft-deleted entries as well as absent names so a normal symbol
// lookup can answer the entire query from a single index leaf.
func irSearchIndexes() []IndexSpec {
	specs := []IndexSpec{
		{Name: "idx_ir_indices_scope_version", Table: TableIrIndices, Columns: []string{"program_name", "scope_name", "variable_id", "version_id"}, Where: "scope_name <> ''"},
		{Name: "idx_ir_sources_folder_file", Table: TableIrSources, Columns: []string{"folder_path", "file_name"}},
	}
	for _, entry := range []struct{ name, column string }{
		{"idx_ir_indices_program_var_val", "variable_id"},
		{"idx_ir_indices_program_class_val", "class_id"},
		{"idx_ir_indices_program_field_val", "field_id"},
	} {
		specs = append(specs, IndexSpec{Name: entry.name, Table: TableIrIndices,
			// SQLite still reads deleted_at to check visibility on versions that
			// do not substitute partial-index predicates during code generation.
			Columns: []string{"program_name", entry.column, "value_id", "deleted_at"},
			Where:   entry.column + " IS NOT NULL AND " + entry.column + " <> 0 AND deleted_at IS NULL"})
	}
	return specs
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
	err := diagnostics.TrackLow("Database.SaveIRIndexBatch", func() error {
		return insertSQLiteAuxRows(db, items, irIndexBatchChunk,
			"INSERT INTO "+TableIrIndices+" (created_at,updated_at,deleted_at,program_name,value_id,variable_id,class_id,field_id,scope_name,owner_value_id,version_id)",
			11, func(item *IrIndex) *Model { return &item.Model }, func(args []any, item *IrIndex) []any {
				return append(args, item.ProgramName, item.ValueID, item.VariableID, item.ClassID, item.FieldID, item.ScopeName, item.OwnerValueID, item.VersionID)
			})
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

func scopeLookupSQL(partial bool) string {
	var outer, inner string
	if partial {
		outer = " AND scope_name <> ''"
		inner = " AND sub.scope_name <> ''"
	}
	return `SELECT variable_id, value_id, version_id FROM ` + TableIrIndices + ` WHERE program_name = ? AND scope_name = ?` + outer + ` AND deleted_at IS NULL AND version_id = (
	SELECT max(sub.version_id) FROM ` + TableIrIndices + ` AS sub
	WHERE sub.variable_id = ` + TableIrIndices + `.variable_id
	  AND sub.scope_name = ` + TableIrIndices + `.scope_name
	  AND sub.program_name = ` + TableIrIndices + `.program_name` + inner + ")"
}

func GetScope(programName, scopeName string, cache *NameCache) ([]IrVariable, error) {
	db := programIRDB(GetDB(), programName)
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

	err := db.Raw(scopeLookupSQL(indexDialectFor(db).SupportsPartialIndex()), programName, scopeName).Scan(&results).Error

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
