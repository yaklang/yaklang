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
	"github.com/yaklang/yaklang/common/schema"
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
	"extra_information", "const_type", "const_id", "storage_flags",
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
	if err := writeNativeIrCodes(db, items, batchSize, name == "sqlite3", false); err != nil {
		return true, err
	}
	for program, rows := range irCodeRowsByProgram(items) {
		irCodeWriteCounterFor(program).insertRows.Add(int64(rows))
	}
	return true, nil
}

func writeNativeIrCodes(db *gorm.DB, items []*IrCode, batchSize int, sqlite, upsert bool) error {
	if len(items) == 0 {
		return nil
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
	prefix := `INSERT INTO ` + QuoteIdent(db, TableIrCodes) + ` (` + strings.Join(columnList, ", ") + `)`
	width := len(irCodeInsertColumns)
	var suffix string
	op := DBOpCreate
	if upsert {
		op = DBOpUpdate
		updates := make([]string, 0, len(columnList)-3)
		for i, column := range irCodeInsertColumns {
			switch column {
			case "code_id", "program_name", "created_at":
				continue
			}
			quoted := columnList[i]
			updates = append(updates, quoted+"=excluded."+quoted)
		}
		suffix = " ON CONFLICT(program_name,code_id) DO UPDATE SET " + strings.Join(updates, ",")
	}
	query := func(rows int, common uint64, sparse string) string {
		if sparse != "" {
			return sparse
		}
		q := irCodeInsertQuery(prefix, width, rows, common)
		if upsert && common != 0 {
			// Disambiguate SQLite's SELECT ... ON (join) from ON CONFLICT.
			q += " WHERE true"
		}
		return q + suffix
	}
	tx, inTransaction := db.CommonDB().(*sql.Tx)
	var prepared *sql.Stmt
	var preparedMask uint64
	var preparedSparse string
	defer func() {
		if prepared != nil {
			prepared.Close()
		}
	}()
	args := make([]any, 0, min(batchSize, len(items))*width)
	now, timestamp := insertTimestamp(sqlite)
	bind := irCodeBindings{sqlite: sqlite}
	for start := 0; start < len(items); start += batchSize {
		chunk := items[start:min(start+batchSize, len(items))]
		args = args[:0]
		for _, item := range chunk {
			if item == nil {
				continue
			}
			// Match the GORM BeforeSave sanitization on all dialects.
			sanitizeIrCodeRow(item)
			args = appendModelTimes(args, &item.Model, now, timestamp, upsert)
			args = bind.appendRow(args, item)
		}
		rowCount := len(args) / width
		if rowCount == 0 {
			continue
		}
		var common uint64
		var sparse string
		if sqlite && rowCount > 1 {
			args, common = compactSQLiteIrCodeBindings(args, width)
			sparse, args = sparseSQLiteIrCodeQuery(prefix, suffix, width, common, args)
		}
		ctx, cancel := nativeQueryContext(context.Background())
		started := time.Now()
		var err error
		if sqlite && inTransaction && rowCount == batchSize && len(items) > batchSize {
			if prepared == nil || preparedMask != common || preparedSparse != sparse {
				if prepared != nil {
					prepared.Close()
				}
				prepared, err = tx.PrepareContext(ctx, query(rowCount, common, sparse))
				preparedMask, preparedSparse = common, sparse
			}
			if err == nil {
				_, err = prepared.ExecContext(ctx, args...)
			}
		} else {
			_, err = nativeExecContextDB(db, ctx, query(rowCount, common, sparse), args...)
		}
		cancel()
		clear(args)
		RecordDBOp(op, time.Since(started), err != nil)
		if err != nil {
			return fmt.Errorf("write IR rows: %w", err)
		}
	}
	return nil
}

// Factor constant columns out of VALUES. For a wide IR row this lets SQLite
// parse and execute just the varying expressions for each row in the chunk.
// The SELECT consumes the common bindings first, followed by the VALUES rows.
func irCodeInsertPrefix(prefix string, width int, common uint64) (string, int) {
	if common == 0 {
		return prefix + " VALUES ", width
	}
	cols := make([]string, width)
	varying := 0
	for col := range cols {
		if common&(uint64(1)<<col) != 0 {
			cols[col] = "?"
		} else {
			varying++
			cols[col] = "column" + strconv.Itoa(varying)
		}
	}
	return prefix + " SELECT " + strings.Join(cols, ",") + " FROM (VALUES ", varying
}

func irCodeInsertQuery(prefix string, width, count int, common uint64) string {
	start, varying := irCodeInsertPrefix(prefix, width, common)
	tuple := "(1)"
	if varying > 0 {
		tuple = "(" + strings.Repeat("?,", varying-1) + "?)"
	}
	end := ""
	if common != 0 {
		end = ")"
	}
	return start + tuple + strings.Repeat(","+tuple, count-1) + end
}

// Only fixed SQL tokens can be substituted. Empty relation lists serialize
// to empty TEXT. SQL NULL, blobs, timestamps and arbitrary text stay bound.
func sqliteIrCodeLiteral(arg any) string {
	switch v := scalarSQLiteIrCodeArg(arg).(type) {
	case int64:
		if v == 0 {
			return "0"
		}
	case bool:
		if v {
			return "1"
		}
		return "0"
	case string:
		if v == "" {
			return "''"
		}
	}
	return ""
}

// A few functions or blocks in a batch make entire columns vary even when
// most instructions have no such relations. Avoid allocating a NamedValue
// and crossing cgo for every empty cell. Keep the common SELECT bindings
// first, and preserve row order and all column values, including on upsert.
func sparseSQLiteIrCodeQuery(prefix, suffix string, width int, common uint64, args []any) (string, []any) {
	start := bits.OnesCount64(common)
	stride := width - start
	// Dense chunks are better served by the reusable VALUES template.
	// Sample one row before building a row-specific statement.
	empty := 0
	for _, v := range args[start:width] {
		if sqliteIrCodeLiteral(v) != "" {
			empty++
		}
	}
	if empty < 4 || empty*4 < stride {
		return "", args
	}
	head, _ := irCodeInsertPrefix(prefix, width, common)
	var q strings.Builder
	q.Grow(len(head) + len(suffix) + 3*len(args))
	q.WriteString(head)
	write := start
	for pos := start; pos < len(args); pos += stride {
		if pos > start {
			q.WriteByte(',')
		}
		q.WriteByte('(')
		for i, v := range args[pos : pos+stride] {
			if i != 0 {
				q.WriteByte(',')
			}
			if literal := sqliteIrCodeLiteral(v); literal != "" {
				q.WriteString(literal)
			} else if n, ok := v.(int64); ok && n > 0 && n < 100 {
				// Opcodes and storage flags fit in two decimal digits. Only
				// specialize statements already selected for sparse encoding.
				q.WriteString(strconv.FormatInt(n, 10))
			} else {
				q.WriteByte('?')
				args[write] = v
				write++
			}
		}
		q.WriteByte(')')
	}
	if common != 0 {
		q.WriteByte(')')
		if suffix != "" {
			q.WriteString(" WHERE true")
		}
	}
	q.WriteString(suffix)
	clear(args[write:])
	return q.String(), args[:write]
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
		case nil, string, int64, bool, time.Time, *time.Time, *int64, packedSourceHash:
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
	if common == 0 {
		return args, 0
	}
	// Save the first row before packing the common arguments in front of it.
	var original [64]any
	copy(original[:], first)
	write := 0
	for col, arg := range original[:width] {
		if common&(uint64(1)<<col) != 0 {
			args[write] = arg
			write++
		}
	}
	for col, arg := range original[:width] {
		if common&(uint64(1)<<col) == 0 {
			args[write] = arg
			write++
		}
	}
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

// Keep only the previous program and source. Adjacent instructions often
// share both. Reuse the boxed values before packing the common columns,
// without retaining a table of every file in the program.
type irCodeBindings struct {
	sqlite      bool
	program     any
	hash        string
	source      any
	sourceFlags int64
}

func (b *irCodeBindings) appendRow(args []any, item *IrCode) []any {
	opName, short, extra, flags := item.OpcodeName, item.ShortVerboseName, item.ExtraInformation, int64(0)
	if b.sqlite {
		opName, short, extra, flags = item.storedFields()
	}
	if b.program != item.ProgramName {
		b.program = item.ProgramName
	}
	if b.source == nil || b.hash != item.SourceCodeHash {
		b.hash, b.sourceFlags = item.SourceCodeHash, 0
		if b.sqlite {
			if packed, ok := encodeSourceHash(b.hash); ok {
				b.source, b.sourceFlags = packed, binarySourceHash
			}
		}
		if b.sourceFlags == 0 {
			b.source = b.hash
		}
	}
	flags |= b.sourceFlags
	args = append(args,
		item.CodeID, b.program, item.Version,
		item.SourceCodeStartOffset, item.SourceCodeEndOffset, b.source,
		item.Opcode, opName, item.OpcodeOperator,
		item.Name, item.VerboseName, short, item.String, item.ReadableName,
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
		extra, item.ConstType, item.ConstID, flags,
	)
	return args
}

// go-sqlite3 decodes integer seconds in a DATETIME column as time.Time.
// Compact only generated timestamps. An explicit timestamp keeps its
// fractional seconds and its UTC offset, including whole-second timestamps.
func insertTimestamp(sqlite bool) (time.Time, any) {
	now := time.Now()
	if sqlite {
		now = now.Truncate(time.Second)
		return now, now.Unix()
	}
	return now, now
}

func appendModelTimes(args []any, model *Model, now time.Time, timestamp any, update bool) []any {
	stamp := func(t *time.Time, replace bool) any {
		if !replace && !t.IsZero() {
			return *t
		}
		*t = now
		return timestamp
	}
	return append(args, stamp(&model.CreatedAt, false), stamp(&model.UpdatedAt, update), model.DeletedAt)
}

// insertSQLiteAuxRows shares the binding layout of the instruction writer.
// GORM handles explicit primary keys and other dialects. Plain SQLite inserts
// publish generated IDs just as CreateInBatches does.
func insertSQLiteAuxRows[T any](db *gorm.DB, items []*T, chunkSize int, prefix string, width int, model func(*T) *Model, appendFields func([]any, *T) []any, orIgnore ...bool) error {
	if db.Error != nil {
		return db.Error
	}
	// Duplicate-tolerant inserts exist for the SQLite IR path only: the caller
	// clears its dedup set per compile batch, so a duplicate can still reach the
	// UNIQUE index and must be skipped instead of failing the batch. Other
	// dialects keep their dedup set for the whole program and never take this
	// branch.
	ignoreDuplicates := len(orIgnore) > 0 && orIgnore[0]
	_, hasModifier := db.Get("gorm:insert_modifier")
	_, hasOption := db.Get("gorm:insert_option")
	if !schema.IsSQLite(db) || hasModifier || hasOption {
		return db.CreateInBatches(items, chunkSize).Error
	}
	for _, item := range items {
		if item != nil && model(item).ID != 0 {
			return db.CreateInBatches(items, chunkSize).Error
		}
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if tx.Error != nil {
			return tx.Error
		}
		// Offset and name-index writes append to a small set of B-tree leaves.
		// Each concurrent saver otherwise retains up to 256 MiB of private
		// SQLite pages throughout the front end's highest-memory phase.
		restore, err := limitSQLiteWriteCache(tx.CommonDB())
		if err != nil {
			return err
		}
		defer restore()
		now, timestamp := insertTimestamp(true)
		args := make([]any, 0, min(len(items), chunkSize)*width)
		for start := 0; start < len(items); start += chunkSize {
			chunk := items[start:min(start+chunkSize, len(items))]
			args = args[:0]
			for _, item := range chunk {
				if item == nil {
					continue
				}
				args = appendModelTimes(args, model(item), now, timestamp, false)
				args = appendFields(args, item)
			}
			count := len(args) / width
			if count == 0 {
				continue
			}
			var common uint64
			args, common = compactSQLiteIrCodeBindings(args, width)
			query := irCodeInsertQuery(prefix, width, count, common)
			if ignoreDuplicates {
				query = strings.Replace(query, "INSERT INTO", "INSERT OR IGNORE INTO", 1)
			}
			result, err := tx.CommonDB().Exec(query, args...)
			if err != nil {
				return err
			}
			affected, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if affected != int64(count) {
				continue
			}
			last, err := result.LastInsertId()
			if err != nil {
				return err
			}
			id := last - int64(count) + 1
			for _, item := range chunk {
				if item != nil {
					model(item).ID = uint(id)
					id++
				}
			}
		}
		return nil
	})
	// A later chunk (or Commit) may reject a batch after SQLite assigned
	// rowids to earlier chunks. A retry must request new generated IDs.
	if err != nil {
		for _, item := range items {
			if item != nil {
				model(item).ID = 0
			}
		}
	}
	return err
}
