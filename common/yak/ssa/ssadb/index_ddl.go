package ssadb

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
)

// Index names. The table version is part of every unique-key name because
// SQLite index names are unique for the whole database, not per table: a
// database upgraded from the pre-v2 schema may still own a legacy index name.
const (
	irCodesUniqueIndex         = "ux_ir_codes_program_code"
	irCodesProgramOpcodeIndex  = "idx_ir_codes_program_opcode"
	irCodesOpcodeCoveringIndex = "idx_ir_codes_program_opcode_code"
	irIndicesProgramValueIndex = "idx_ir_indices_program_value"
	irNamePoolProgramNameIndex = "idx_ir_name_pool_program_name_name"
	// irTypeUniqueIndex is the conflict target every type write upserts on.
	irTypeUniqueIndex = "ux_ir_types_v2_program_type"
	// irOffsetsUniqueIndex treats a NULL variable name as the empty string, so
	// a repeated offset INSERT collides instead of duplicating the row.
	irOffsetsUniqueIndex = "ux_ir_offsets_v2_program_value_file_range"
)

// IndexSpec describes one index in dialect-neutral terms.
type IndexSpec struct {
	Name    string
	Table   string
	Columns []string
	// Expressions are bare key expressions such as COALESCE(variable_name, '').
	Expressions []string
	Unique      bool
	// Where makes the index partial on the dialects that support it.
	Where string
	// Prefixes bounds a key part on MySQL (InnoDB caps a key at 3072 bytes).
	Prefixes map[string]int
	// Required marks the key a write path upserts on. Without it the store
	// cannot serve writes, so a failure is reported instead of logged.
	Required bool
}

// keyList renders the key parts without quoting, for the DM catalog comparison
// and its CREATE INDEX, which both use bare identifiers.
func (s IndexSpec) keyList() string {
	return strings.Join(append(append([]string{}, s.Columns...), s.Expressions...), ",")
}

// irIndexSpecs is the only index list for the IR tables. The regular install
// path and the DM installer both consume it, so the two cannot drift.
func irIndexSpecs() []IndexSpec {
	return []IndexSpec{
		{Name: irCodesUniqueIndex, Table: TableIrCodes, Columns: []string{"program_name", "code_id"}, Unique: true, Required: true},
		{Name: irTypeUniqueIndex, Table: TableIrTypes, Columns: []string{"program_name", "type_id"}, Unique: true, Required: true},
		{
			// A NULL and an empty variable name are the same offset, so the key
			// coalesces them. ir_offsets_v2 is a new table: the key is built on
			// an empty table and never has to be upgraded in place.
			Name:        irOffsetsUniqueIndex,
			Table:       TableIrOffsets,
			Columns:     []string{"program_name", "value_id", "file_hash", "start_offset", "end_offset"},
			Expressions: []string{"COALESCE(variable_name, '')"},
			Unique:      true,
			Required:    true,
			// MySQL counts program_name and file_hash as VARCHAR(255); with the
			// expression the full key would exceed the 3072-byte InnoDB limit.
			Prefixes: map[string]int{"program_name": 191, "file_hash": 64},
		},
		{Name: irCodesProgramOpcodeIndex, Table: TableIrCodes, Columns: []string{"program_name", "opcode"}},
		{
			// Covering index for "SELECT code_id WHERE program_name=? AND opcode
			// IN (...)": without code_id in the key every match needs a heap
			// fetch. Measured on a 509k-instruction program, 188k rows cost
			// 24,606 buffer reads and 65ms locally, 25,823 reads and 2.1s on the
			// production store; the index-only scan reads 930 buffers (25.5ms).
			// Partial on the predicate every read carries; backends without
			// partial indexes create the same key in full.
			Name:    irCodesOpcodeCoveringIndex,
			Table:   TableIrCodes,
			Columns: []string{"program_name", "opcode", "code_id"},
			Where:   "deleted_at IS NULL",
		},
		{Name: irIndicesProgramValueIndex, Table: TableIrIndices, Columns: []string{"program_name", "value_id"}},
		{Name: irNamePoolProgramNameIndex, Table: TableIrNamePool, Columns: []string{"program_name", "name"}},

		// Relational memory analysis facts: the unique keys are upsert targets,
		// the rest back the per-program scans.
		{Name: uxIrMemObjectsProgObj, Table: TableIrMemObjects, Columns: []string{"program_name", "object_id"}, Unique: true, Required: true},
		{Name: idxIrMemObjectsKind, Table: TableIrMemObjects, Columns: []string{"program_name", "kind"}},
		{Name: idxIrMemObjectsFunc, Table: TableIrMemObjects, Columns: []string{"program_name", "func_id"}},
		{Name: uxIrMemOpsProgSiteOrd, Table: TableIrMemOps, Columns: []string{"program_name", "site_id", "op_kind", "arg_ordinal"}, Unique: true, Required: true},
		{Name: idxIrMemOpsKind, Table: TableIrMemOps, Columns: []string{"program_name", "op_kind"}},
		{Name: idxIrMemOpsTarget, Table: TableIrMemOps, Columns: []string{"program_name", "target_id"}},
		{Name: idxIrMemOpsFunc, Table: TableIrMemOps, Columns: []string{"program_name", "func_id"}},
		{Name: uxIrAliasEdgesProgEdge, Table: TableIrAliasEdges, Columns: []string{"program_name", "dst_id", "src_id", "edge_kind", "const_offset"}, Unique: true, Required: true},
		{Name: idxIrAliasEdgesDst, Table: TableIrAliasEdges, Columns: []string{"program_name", "dst_id"}},
		{Name: idxIrAliasEdgesSrc, Table: TableIrAliasEdges, Columns: []string{"program_name", "src_id"}},
		{Name: idxIrAliasEdgesFunc, Table: TableIrAliasEdges, Columns: []string{"program_name", "func_id"}},
	}
}

// EnsureIrTypeIndexesForTest installs the type conflict target on a bare test
// database that migrated IrType directly. The ssa package's persistence tests
// build that minimal schema instead of opening a full store, so the helper has
// to stay exported; it installs only the key those writes upsert on.
func EnsureIrTypeIndexesForTest(db *gorm.DB) error {
	return EnsureIndex(db, IndexSpec{
		Name:     irTypeUniqueIndex,
		Table:    TableIrTypes,
		Columns:  []string{"program_name", "type_id"},
		Unique:   true,
		Required: true,
	})
}

// ensureIRIndexes installs every IR index. A missing required key is reported
// through ErrRequiredSchemaPatch: the store cannot serve writes without it, so
// the open fails instead of breaking late inside a compile. Duplicate rows that
// block a key are never deleted here; the operator resolves them.
func ensureIRIndexes(db *gorm.DB) error {
	if db == nil || db.Dialect() == nil {
		return fmt.Errorf("ensure IR indexes: no database")
	}
	// A backend with its own installer owns every index decision; the template
	// below never asks which backend it is running on.
	if installer, ok := indexDialectFor(db).(indexSetInstaller); ok {
		if err := installer.InstallIndexSet(db); err != nil {
			return fmt.Errorf("%w: install DM IR indexes: %v", schema.ErrRequiredSchemaPatch, err)
		}
		return nil
	}
	var required []error
	for _, spec := range append(irIndexSpecs(), irSearchIndexes()...) {
		err := EnsureIndex(db, spec)
		switch {
		case err == nil:
		case spec.Required:
			required = append(required, fmt.Errorf("%w: %w", schema.ErrRequiredSchemaPatch, err))
		default:
			log.Warnf("failed to add index %s: %v", spec.Name, err)
		}
	}
	if db.HasTable(TableIrConstPool) {
		ensureIrConstIndexes(db)
	}
	pruneRedundantIRIndexes(db)
	return errors.Join(required...)
}

// installDMIRIndexes installs the same irIndexSpecs list on DM. DM rejects a
// second index on the same ordered columns, so an equivalent index is reused,
// and duplicate rows fail the install before any index is dropped.
func installDMIRIndexes(db *gorm.DB) error {
	for _, spec := range append(irIndexSpecs(), irSearchIndexes()...) {
		if hasNamedIndex(db, spec.Table, spec.Name) {
			continue
		}
		rows, err := nativeQueryContextDB(db, nil, `SELECT I.INDEX_NAME,I.UNIQUENESS,C.COLUMN_NAME FROM ALL_INDEXES I JOIN ALL_IND_COLUMNS C ON C.INDEX_OWNER=I.OWNER AND C.INDEX_NAME=I.INDEX_NAME WHERE I.OWNER=SYS_CONTEXT('USERENV','CURRENT_SCHEMA') AND I.TABLE_NAME=? ORDER BY I.INDEX_NAME,C.COLUMN_POSITION`, strings.ToUpper(spec.Table))
		if err != nil {
			return err
		}
		unique, columns := map[string]bool{}, map[string][]string{}
		for rows.Next() {
			var name, kind string
			var column sql.NullString
			if err = rows.Scan(&name, &kind, &column); err != nil {
				rows.Close()
				return err
			}
			unique[name] = kind == "UNIQUE"
			columns[name] = append(columns[name], strings.ToLower(column.String))
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		key := spec.keyList()
		matched, reused := []string{}, false
		for name, parts := range columns {
			if strings.Join(parts, ",") != key {
				continue
			}
			if !spec.Unique || unique[name] {
				reused = true
				break
			}
			matched = append(matched, name)
		}
		if reused {
			continue
		}
		if spec.Unique {
			row := nativeQueryRowContext(db, nil, "SELECT COUNT(*) FROM (SELECT "+key+" FROM "+QuoteIdent(db, spec.Table)+" GROUP BY "+key+" HAVING COUNT(*)>1)")
			if row == nil {
				return sql.ErrConnDone
			}
			var duplicates int64
			if err = row.Scan(&duplicates); err != nil {
				return err
			}
			if duplicates > 0 {
				return fmt.Errorf("DM IR index %s requires explicit duplicate repair", spec.Name)
			}
		}
		for _, name := range matched {
			if err = nativeExec(db, "DROP INDEX "+QuoteIdent(db, name)); err != nil {
				return err
			}
		}
		indexName := spec.Name
		if len(matched) > 0 {
			indexName = matched[0]
		}
		kind := ""
		if spec.Unique {
			kind = "UNIQUE "
		}
		if err = nativeExec(db, "CREATE "+kind+"INDEX "+QuoteIdent(db, indexName)+" ON "+QuoteIdent(db, spec.Table)+" ("+key+")"); err != nil {
			return err
		}
	}
	return nil
}
