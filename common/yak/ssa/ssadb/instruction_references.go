package ssadb

import (
	"database/sql"
	"fmt"
	"sort"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

// RemapProgramInstructionRows runs after all savers have drained. The map
// includes placeholders that never reached ir_codes. Only published IDs
// can have a code row. A zero target means deletion without replacement.
func RemapProgramInstructionRows(db *gorm.DB, program string, targets map[int64]int64, published []int64) error {
	if len(targets) == 0 {
		return nil
	}
	if db == nil || program == "" {
		return utils.Error("missing program database for instruction deletion")
	}
	err := utils.GormTransaction(db, func(tx *gorm.DB) error {
		if schema.IsSQLite(tx) {
			restore, err := limitSQLiteWriteCache(tx.CommonDB())
			if err != nil {
				return err
			}
			defer restore()
		}
		for _, col := range instructionReferences {
			if err := col.remap(tx, program, targets); err != nil {
				return fmt.Errorf("remap %s.%s: %w", col.table, col.field, err)
			}
		}
		for remaining := published; len(remaining) > 0; {
			n := min(900, len(remaining))
			if err := tx.Exec("DELETE FROM "+TableIrCodes+" WHERE program_name=? AND code_id IN (?)", program, remaining[:n]).Error; err != nil {
				return err
			}
			remaining = remaining[n:]
		}
		return nil
	})
	if err != nil {
		return err
	}
	invalidateOffsetCache(shardCacheKey(db, program))
	cache := GetIrCodeCacheForDB(db, program)
	for _, id := range published {
		cache.Delete(id)
	}
	return nil
}

type instructionReference struct {
	table, field string
	// Remaining key columns for rows that may already exist on the
	// replacement. Memory objects and alias edges additionally require a
	// merge of non-key facts before their old rows can be retired.
	equivalent string
}

var instructionReferences = []instructionReference{
	{TableIrIndices, "owner_value_id", ""},
	{TableIrIndices, "value_id", `a.deleted_at IS NULL AND b.deleted_at IS NULL
 AND COALESCE(a.variable_id,0)=COALESCE(b.variable_id,0) AND COALESCE(a.class_id,0)=COALESCE(b.class_id,0)
 AND COALESCE(a.field_id,0)=COALESCE(b.field_id,0) AND COALESCE(a.scope_name,'')=COALESCE(b.scope_name,'')
 AND COALESCE(a.owner_value_id,0)=COALESCE(b.owner_value_id,0) AND a.version_id=b.version_id`},
	{TableIrOffsets, "value_id", `a.file_hash=b.file_hash AND a.start_offset=b.start_offset AND a.end_offset=b.end_offset
 AND COALESCE(a.variable_name,'')=COALESCE(b.variable_name,'')`},
	{TableIrMemObjects, "object_id", "1=1"},
	{TableIrMemObjects, "size_value_id", ""},
	{TableIrMemOps, "site_id", "a.op_kind=b.op_kind AND a.arg_ordinal=b.arg_ordinal"},
	{TableIrMemOps, "target_id", ""},
	{TableIrMemOps, "aux_value_id", ""},
	{TableIrAliasEdges, "src_id", "a.dst_id=b.dst_id AND a.edge_kind=b.edge_kind AND a.const_offset=b.const_offset"},
	{TableIrAliasEdges, "dst_id", "a.src_id=b.src_id AND a.edge_kind=b.edge_kind AND a.const_offset=b.const_offset"},
}

type referenceChange struct{ row, old, dest, ordinal int64 }

// Scan each narrow projection once. Some references have no secondary
// index. Repeating an IN query per batch of removed IDs otherwise scans
// millions of rows once per batch. Close the cursor before writing.
func (c instructionReference) changes(tx *gorm.DB, program string, targets map[int64]int64) ([]referenceChange, error) {
	cols := "id," + c.field
	site := c.table == TableIrMemOps && c.field == "site_id"
	if site {
		cols += ",arg_ordinal"
	}
	if c.table == TableIrAliasEdges {
		if c.field == "src_id" {
			cols += ",dst_id"
		} else {
			cols += ",src_id"
		}
	}
	rows, err := nativeQueryContextDB(tx, nil, "SELECT "+cols+" FROM "+c.table+" WHERE program_name=? AND "+c.field+">0", program)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []referenceChange
	var id, old, other int64
	scan := []any{&id, &old}
	if c.table == TableIrAliasEdges || site {
		scan = append(scan, &other)
	}
	for rows.Next() {
		if err := rows.Scan(scan...); err != nil {
			return nil, err
		}
		if dest, ok := targets[old]; ok {
			if dest == 0 && (c.field == "size_value_id" || c.field == "target_id" || c.field == "aux_value_id") {
				return nil, fmt.Errorf("live memory fact %d references deleted operand %d without replacement", id, old)
			}
			// RecordAliasEdge excludes self edges.
			if c.table == TableIrAliasEdges && dest == other {
				dest = 0
			}
			out = append(out, referenceChange{id, old, dest, other})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, rows.Close()
}

// Merge into the survivor inside the same transaction as the rebind. A
// matching unique key does not imply matching metadata.
func mergeReferenceFacts[T IrMemObject | IrAliasEdge](tx *gorm.DB, program string, old, dest int64, merge func(*T, T)) error {
	var from, to T
	const where = "program_name=? AND id=?"
	if err := tx.Where(where, program, old).First(&from).Error; err != nil {
		return err
	}
	if err := tx.Where(where, program, dest).First(&to).Error; err != nil {
		return err
	}
	merge(&to, from)
	return tx.Model(&to).Where(where, program, dest).UpdateColumns(&to).Error
}

func (c instructionReference) remap(tx *gorm.DB, program string, targets map[int64]int64) error {
	changes, err := c.changes(tx, program, targets)
	if err != nil || len(changes) == 0 {
		return err
	}
	// Staged SQLite builds suspend non-unique indexes until publication.
	// Restore the lookup index here, before probing the replacement rows.
	if schema.IsSQLite(tx) && c.table == TableIrIndices && c.field == "value_id" {
		if err := nativeExec(tx, "CREATE INDEX IF NOT EXISTS idx_ir_indices_program_value ON "+TableIrIndices+" (program_name, value_id)"); err != nil {
			return err
		}
	}
	prepare := func(q string) (*sql.Stmt, error) { return tx.CommonDB().Prepare(nativePrepareQuery(tx, q)) }
	where := " WHERE program_name=? AND id=?"
	remove, err := prepare("DELETE FROM " + c.table + where)
	if err != nil {
		return err
	}
	defer remove.Close()
	set := "UPDATE " + c.table + " SET " + c.field + "=?"
	update, err := prepare(set + where)
	if err != nil {
		return err
	}
	defer update.Close()
	var existing, appendOp *sql.Stmt
	if c.equivalent != "" {
		existing, err = prepare("SELECT COALESCE(MIN(b.id),0) FROM " + c.table + " a JOIN " + c.table + " b ON a.program_name=b.program_name AND b." + c.field + "=? WHERE a.program_name=? AND a.id=? AND " + c.equivalent)
		if err != nil {
			return err
		}
		defer existing.Close()
	}
	if c.table == TableIrMemOps && c.field == "site_id" {
		// Two different accesses can fold to the same site. Preserve both
		// blocks and instruction orders by assigning a free operation ordinal.
		sort.Slice(changes, func(i, j int) bool {
			if changes[i].old != changes[j].old {
				return changes[i].old < changes[j].old
			}
			return changes[i].ordinal < changes[j].ordinal
		})
		appendOp, err = prepare(set + ",arg_ordinal=?" + where)
		if err != nil {
			return err
		}
		defer appendOp.Close()
	}
	if c.table == TableIrAliasEdges || c.table == TableIrMemObjects {
		sort.Slice(changes, func(i, j int) bool { return changes[i].old < changes[j].old })
	}
	for _, ch := range changes {
		var existingID int64
		if existing != nil && ch.dest > 0 {
			if err := existing.QueryRow(ch.dest, program, ch.row).Scan(&existingID); err != nil {
				return err
			}
		}
		switch {
		case existingID > 0 && appendOp != nil:
			var next int64
			q := "SELECT MAX(b.arg_ordinal)+1 FROM " + c.table + " a JOIN " + c.table + " b ON a.program_name=b.program_name AND a.op_kind=b.op_kind AND b.site_id=? WHERE a.program_name=? AND a.id=?"
			if err := nativeQueryRowContext(tx, nil, q, ch.dest, program, ch.row).Scan(&next); err != nil {
				return err
			}
			_, err = appendOp.Exec(ch.dest, next, program, ch.row)
		case ch.dest == 0 || existingID > 0:
			if existingID > 0 {
				switch c.table {
				case TableIrMemObjects:
					err = mergeReferenceFacts(tx, program, ch.row, existingID, (*IrMemObject).MergeFacts)
				case TableIrAliasEdges:
					err = mergeReferenceFacts(tx, program, ch.row, existingID, (*IrAliasEdge).MergeFacts)
				}
				if err != nil {
					return err
				}
			}
			_, err = remove.Exec(program, ch.row)
		default:
			_, err = update.Exec(ch.dest, program, ch.row)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
