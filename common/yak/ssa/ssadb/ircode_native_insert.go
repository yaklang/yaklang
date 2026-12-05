package ssadb

import (
	"context"
	"database/sql"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/gorm"
)

// irCodeInsertColumns is the physical column order of ir_codes without the
// auto-increment primary key. Keep it in sync with IrCode and the AutoMigrate
// schema; the native writer bypasses gorm's field reflection entirely.
var irCodeInsertColumns = []string{
	"created_at", "updated_at", "deleted_at",
	"code_id", "program_name", "version",
	"source_code_start_offset", "source_code_end_offset", "source_code_hash",
	"opcode", "opcode_name", "opcode_operator",
	"name", "verbose_name", "short_verbose_name", "string", "readable_name",
	"readable_name_short", "current_block", "current_function",
	"is_function", "formal_args", "free_values", "member_call_args",
	"side_effects", "is_variadic", "return_codes", "is_external",
	"code_blocks", "enter_block", "exit_block", "defer_block",
	"children_function", "parent_function",
	"is_block", "pred_block", "succ_block", "phis",
	"has_defs", "users", "occulatation",
	"is_object", "object_members", "object_member_pairs", "is_object_member",
	"object_parent", "object_key", "object_owner_pairs",
	"masked_codes", "is_masked", "variable",
	"program_compile_hash", "type_id", "point", "pointer",
	"extra_information", "const_type", "const_id",
}

// nativeInsertIrCodes inserts new IR rows with one multi-row INSERT per chunk.
// GORM's batch path builds a scope and resolves every field by reflection for
// every row (Scope.Fields / AddToVars / prepareBatchCreateRow), which is a
// large allocation source on Python/Java projects with millions of IR rows.
//
// Only SQLite and PostgreSQL are routed here. Other dialects keep the GORM
// path so their quoting and upsert behavior stay untouched.
func nativeInsertIrCodes(db *gorm.DB, items []*IrCode, batchSize int) (bool, error) {
	name := ""
	if db != nil {
		name = strings.ToLower(db.Dialect().GetName())
	}
	if name != "sqlite3" && name != "postgres" && name != "postgresql" && name != "cloudsqlpostgres" {
		return false, nil
	}
	if len(items) == 0 {
		return true, nil
	}
	if batchSize < 1 {
		batchSize = len(items)
	}
	if batchSize > 500 {
		batchSize = 500
	}

	columnList := make([]string, len(irCodeInsertColumns))
	for i, column := range irCodeInsertColumns {
		columnList[i] = QuoteIdent(db, column)
	}
	prefix := `INSERT INTO ` + QuoteIdent(db, TableIrCodes) + ` (` + strings.Join(columnList, ", ") + `) VALUES `
	width := len(irCodeInsertColumns)
	sqlite := name == "sqlite3"
	tx, inTransaction := db.CommonDB().(*sql.Tx)
	var prepared *sql.Stmt
	var preparedMask uint64
	defer func() {
		if prepared != nil {
			prepared.Close()
		}
	}()
	args := make([]any, 0, min(batchSize, len(items))*width)
	now := time.Now()
	for start := 0; start < len(items); start += batchSize {
		chunk := items[start:min(start+batchSize, len(items))]
		args = args[:0]
		for _, item := range chunk {
			if item == nil {
				continue
			}
			if item.CreatedAt.IsZero() {
				item.CreatedAt = now
			}
			if item.UpdatedAt.IsZero() {
				item.UpdatedAt = now
			}
			// Match the GORM BeforeSave sanitization on all dialects.
			sanitizeStructStringsForPG(item)
			args = appendIrCodeInsertArgs(args, item)
		}
		rowCount := len(args) / width
		if rowCount == 0 {
			continue
		}
		var common uint64
		if sqlite && rowCount > 1 {
			args, common = compactSQLiteIrCodeBindings(args, width)
		}
		ctx, cancel := nativeQueryContext(context.Background())
		started := time.Now()
		var err error
		if sqlite && inTransaction && rowCount == batchSize && len(items) > batchSize {
			if prepared == nil || preparedMask != common {
				if prepared != nil {
					prepared.Close()
				}
				prepared, err = tx.PrepareContext(ctx, irCodeInsertQuery(prefix, width, rowCount, common))
				preparedMask = common
			}
			if err == nil {
				_, err = prepared.ExecContext(ctx, args...)
			}
		} else {
			_, err = nativeExecContextDB(db, ctx, irCodeInsertQuery(prefix, width, rowCount, common), args...)
		}
		cancel()
		clear(args)
		RecordDBOp(DBOpCreate, time.Since(started), err != nil)
		if err != nil {
			return true, fmt.Errorf("insert IR rows: %w", err)
		}
	}
	for program, rows := range irCodeRowsByProgram(items) {
		irCodeWriteCounterFor(program).insertRows.Add(int64(rows))
	}
	return true, nil
}

// irCodeInsertQuery reuses each common column's ordinal from the first row.
// Other occurrences use anonymous parameters in the order compact returns them.
func irCodeInsertQuery(prefix string, width, count int, common uint64) string {
	first := make([]byte, 0, width*3)
	other := make([]byte, 0, width*3)
	first, other = append(first, '('), append(other, '(')
	for column := 0; column < width; column++ {
		first, other = append(first, '?'), append(other, '?')
		if common&(uint64(1)<<column) != 0 {
			first = strconv.AppendInt(first, int64(column+1), 10)
			other = strconv.AppendInt(other, int64(column+1), 10)
		}
		first, other = append(first, ','), append(other, ',')
	}
	first[len(first)-1], other[len(other)-1] = ')', ')'
	return prefix + string(first) + strings.Repeat(","+string(other), count-1)
}

// SQLite binds each argument through database/sql and cgo. Reuse a single
// binding when the whole column carries the same scalar. IR chunks commonly
// share timestamps, program names and empty relation columns.
func compactSQLiteIrCodeBindings(args []any, width int) ([]any, uint64) {
	if width > 64 {
		return args, 0
	}
	first := args[:width]
	var common uint64
	for col, arg := range first {
		first[col] = scalarSQLiteIrCodeArg(arg)
		switch first[col].(type) {
		case string, int64, bool, time.Time, *time.Time:
			common |= uint64(1) << col
		}
	}
	for pos := width; pos < len(args) && common != 0; pos += width {
		for candidates := common; candidates != 0; candidates &= candidates - 1 {
			col := bits.TrailingZeros64(candidates)
			if first[col] != scalarSQLiteIrCodeArg(args[pos+col]) {
				common &^= uint64(1) << col
			}
		}
	}
	write := width
	for pos := width; pos < len(args); pos += width {
		for col, arg := range args[pos : pos+width] {
			if common&(uint64(1)<<col) == 0 {
				args[write] = arg
				write++
			}
		}
	}
	clear(args[write:])
	return args[:write], common
}

func scalarSQLiteIrCodeArg(value any) any {
	switch v := value.(type) {
	case Int64Slice:
		if len(v) == 0 {
			return ""
		}
	case Int64Map:
		if len(v) == 0 {
			return ""
		}
	case StringSlice:
		if len(v) == 0 {
			return ""
		}
	}
	return value
}

func appendIrCodeInsertArgs(args []interface{}, item *IrCode) []interface{} {
	args = append(args,
		item.CreatedAt, item.UpdatedAt, item.DeletedAt,
		item.CodeID, item.ProgramName, item.Version,
		item.SourceCodeStartOffset, item.SourceCodeEndOffset, item.SourceCodeHash,
		item.Opcode, item.OpcodeName, item.OpcodeOperator,
		item.Name, item.VerboseName, item.ShortVerboseName, item.String, item.ReadableName,
		item.ReadableNameShort, item.CurrentBlock, item.CurrentFunction,
		item.IsFunction, item.FormalArgs, item.FreeValues, item.MemberCallArgs,
		item.SideEffects, item.IsVariadic, item.ReturnCodes, item.IsExternal,
		item.CodeBlocks, item.EnterBlock, item.ExitBlock, item.DeferBlock,
		item.ChildrenFunction, item.ParentFunction,
		item.IsBlock, item.PredBlock, item.SuccBlock, item.Phis,
		item.HasDefs, item.Users, item.Occulatation,
		item.IsObject, item.ObjectMembers, item.ObjectMemberPairs, item.IsObjectMember,
		item.ObjectParent, item.ObjectKey, item.ObjectOwnerPairs,
		item.MaskedCodes, item.IsMasked, item.Variable,
		item.ProgramCompileHash, item.TypeID, item.Point, item.Pointer,
		item.ExtraInformation, item.ConstType, item.ConstID,
	)
	return args
}
