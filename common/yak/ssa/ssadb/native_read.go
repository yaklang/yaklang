package ssadb

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils/damenggorm"
)

const defaultNativeQueryTimeout = 30 * time.Second

// nativeQueryTimeout is the default bound for native single-row / batch IR
// reads. Postgres hangs (e.g. raw "?" placeholders) must not block a scan
// forever.
func nativeQueryTimeout() time.Duration {
	return defaultNativeQueryTimeout
}

func nativeQueryContext(parent context.Context) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	if _, ok := parent.Deadline(); ok {
		return parent, func() {}
	}
	return context.WithTimeout(parent, nativeQueryTimeout())
}

// nativeIrCodeBatchReads is a test-only counter incremented every time
// nativeGetIrCodesByIds performs a batch read. Tests use it to prove that
// yieldIrCodes actually routes cold-cache misses through the native-SQL path
// (A2) instead of the old GORM FastPagination path.
var nativeIrCodeBatchReads atomic.Int64

// NativeIrCodeBatchReads returns the test-only batch-read counter.
func NativeIrCodeBatchReads() int64 {
	return nativeIrCodeBatchReads.Load()
}

// nativeConstTypeIDQueries is a test-only counter incremented every time
// nativeGetIrCodeIDsByConstType performs a ConstType ID query. Tests use it to
// prove that SearchVariableWithFileFilter routes the ConstType hot path
// (3.59M calls on hadoop) through native SQL instead of GORM Pluck.
var nativeConstTypeIDQueries atomic.Int64

// NativeConstTypeIDQueries returns the test-only ConstType query counter.
func NativeConstTypeIDQueries() int64 {
	return nativeConstTypeIDQueries.Load()
}

// Native-SQL fast paths for the hot single-row reads (GetIrTypeItemById /
// GetIrCodeItemById). GORM's First() builds a heavy query chain per call
// (Scope.Fields / DB.clone / search.clone / buildScanPlan — ~45GB combined in
// the hadoop scan window) that the native path skips entirely. The column list
// below is the exact GORM AutoMigrate column order, and the row scan populates
// the same fields (including the custom Int64Slice/Int64Map/StringSlice
// scanners and the soft-delete DeletedAt), so results are identical to GORM.
//
// Soft-delete semantics are preserved: the query adds "deleted_at IS NULL"
// exactly like GORM's non-Unscoped First().
//
// All native queries run through bindSQLPlaceholdersDB so Postgres gets $n
// placeholders (database/sql rejects raw "?").
func nativeGetIrCodeItemById(db *gorm.DB, progName string, id int64) *IrCode {
	ir, _ := nativeGetIrCodeItemByIdErr(db, progName, id)
	return ir
}

func nativeGetIrCodeItemByIdErr(db *gorm.DB, progName string, id int64) (*IrCode, error) {
	if db == nil || id < 0 {
		return nil, nil
	}
	q := "SELECT " + nativeIrCodeColumnsFor(db) + " FROM " + QuoteIdent(db, TableIrCodes) + " WHERE code_id = ? AND program_name = ? AND deleted_at IS NULL LIMIT 1"
	args := []any{id, progName}
	started := time.Now()
	ctx, cancel := nativeQueryContext(context.Background())
	defer cancel()
	bound := bindSQLPlaceholdersDB(db, q)
	row := nativeQueryRowContext(db, ctx, bound, args...)
	if row == nil {
		RecordDBRead(time.Since(started), true)
		return nil, sql.ErrConnDone
	}
	ir := &IrCode{}
	var (
		deletedAt sql.NullTime
		createdAt time.Time
		updatedAt time.Time
	)
	err := row.Scan(
		&ir.ID, &createdAt, &updatedAt, &deletedAt,
		&ir.CodeID, &ir.ProgramName, &ir.Version,
		&ir.SourceCodeStartOffset, &ir.SourceCodeEndOffset, &ir.SourceCodeHash,
		&ir.Opcode, &ir.OpcodeName, &ir.OpcodeOperator,
		&ir.Name, &ir.VerboseName, &ir.ShortVerboseName, &ir.String, &ir.ReadableName, &ir.ReadableNameShort,
		&ir.CurrentBlock, &ir.CurrentFunction, &ir.IsFunction, &ir.FormalArgs, &ir.FreeValues, &ir.MemberCallArgs,
		&ir.SideEffects, &ir.IsVariadic, &ir.ReturnCodes, &ir.IsExternal, &ir.CodeBlocks,
		&ir.EnterBlock, &ir.ExitBlock, &ir.DeferBlock, &ir.ChildrenFunction, &ir.ParentFunction,
		&ir.IsBlock, &ir.PredBlock, &ir.SuccBlock, &ir.Phis, &ir.HasDefs, &ir.Users, &ir.Occulatation,
		&ir.IsObject, &ir.ObjectMembers, &ir.ObjectMemberPairs, &ir.IsObjectMember,
		&ir.ObjectParent, &ir.ObjectKey, &ir.ObjectOwnerPairs,
		&ir.MaskedCodes, &ir.IsMasked, &ir.Variable, &ir.ProgramCompileHash,
		&ir.TypeID, &ir.Point, &ir.Pointer, &ir.ExtraInformation, &ir.ConstType, &ir.ConstID, &ir.StorageFlags,
	)
	if err != nil {
		logNativeSQL(bound, time.Since(started), err)
		if errors.Is(err, sql.ErrNoRows) {
			// Miss is a normal lookup result, not a DB failure.
			RecordDBRead(time.Since(started), false)
			return nil, nil
		}
		RecordDBRead(time.Since(started), true)
		return nil, err
	}
	RecordDBRead(time.Since(started), false)
	logNativeSQL(bound, time.Since(started), nil)
	ir.expandStoredFields()
	ir.CreatedAt = createdAt
	ir.UpdatedAt = updatedAt
	if deletedAt.Valid {
		t := deletedAt.Time
		ir.DeletedAt = &t
	}
	warmIrConstValues(db, ir.ProgramName, []*IrCode{ir})
	return ir, nil
}

// nativeIrCodeColumns is the exact AutoMigrate column list for ir_codes, shared
// by the single-row and batch native reads so they stay in lockstep.
const nativeIrCodeColumns = `id, created_at, updated_at, deleted_at, code_id, program_name, version, ` +
	`source_code_start_offset, source_code_end_offset, source_code_hash, opcode, opcode_name, opcode_operator, ` +
	`name, verbose_name, short_verbose_name, "string", readable_name, readable_name_short, ` +
	`current_block, current_function, is_function, formal_args, free_values, member_call_args, ` +
	`side_effects, is_variadic, return_codes, is_external, code_blocks, enter_block, exit_block, defer_block, ` +
	`children_function, parent_function, is_block, pred_block, succ_block, phis, has_defs, users, occulatation, ` +
	`is_object, object_members, object_member_pairs, is_object_member, object_parent, object_key, object_owner_pairs, ` +
	`masked_codes, is_masked, variable, program_compile_hash, type_id, point, pointer, extra_information, const_type, `

const nativeIrCodeStorageColumns = `const_id, COALESCE(storage_flags,0)`

// Cache the projection per SQLite pool. A transaction can see an uncommitted
// schema, so it probes on its own connection and never populates this cache.
var nativeSQLiteIrCodeProjections sync.Map // *sql.DB -> string

// nativeIrCodeColumnsFor renders the shared column list for db. "string" is
// the only identifier that needs dialect-specific quoting: it is a keyword in
// some databases and MySQL does not accept double-quoted identifiers.
func nativeIrCodeColumnsFor(db *gorm.DB) string {
	switch dialectOf(db) {
	case sqlDialectMySQL:
		return strings.ReplaceAll(nativeIrCodeColumns, `"string"`, QuoteIdent(db, "string")) + nativeIrCodeStorageColumns
	case sqlDialectSQLite:
		pool, _ := db.CommonDB().(*sql.DB)
		if pool != nil {
			if projection, ok := nativeSQLiteIrCodeProjections.Load(pool); ok {
				return projection.(string)
			}
		}
		ctx, cancel := nativeQueryContext(context.Background())
		defer cancel()
		row := nativeQueryRowContext(db, ctx, `SELECT count(*), count(CASE WHEN name='const_id' THEN 1 END),
			count(CASE WHEN name='storage_flags' THEN 1 END) FROM pragma_table_info('ir_codes')`)
		var columns, constID, storageFlags int
		if row == nil || row.Scan(&columns, &constID, &storageFlags) != nil || columns == 0 {
			return nativeIrCodeColumns + nativeIrCodeStorageColumns
		}
		projection := nativeIrCodeColumns
		if constID != 0 {
			projection += `const_id, `
		} else {
			projection += `0, `
		}
		if storageFlags != 0 {
			projection += `COALESCE(storage_flags,0)`
		} else {
			projection += `0`
		}
		// Only the complete projection survives an additive migration.
		if pool != nil && constID != 0 && storageFlags != 0 {
			nativeSQLiteIrCodeProjections.Store(pool, projection)
		}
		return projection
	default:
		return nativeIrCodeColumns + nativeIrCodeStorageColumns
	}
}

// nativeIrCodeBatchChunk bounds the number of IN-list placeholders per query to
// stay under SQLite's MAX_VARIABLE_NUMBER (250000). 1000 is far below that and
// keeps each statement small.
const nativeIrCodeBatchChunk = 1000

// nativeGetIrCodesByIds reads the IrCodes for the given ids via a parameterized
// native-SQL IN query, chunked to respect SQLite's variable limit. It returns
// rows in stable code_id order (matching GORM Find's PK-ordered result for the
// same IN predicate), with missing ids simply absent and duplicates collapsed.
// Soft-delete semantics match GORM's non-Unscoped Find (deleted_at IS NULL).
//
// It returns (rows, error): a non-nil error is returned on any query/scan
// failure so callers can fall back to GORM instead of mistaking a DB error for
// an empty result. nil error + nil rows means "no matching rows".
func nativeGetIrCodesByIds(db *gorm.DB, progName string, ids []int64) ([]*IrCode, error) {
	return nativeGetIrCodesByIdsContext(context.Background(), db, progName, ids)
}

func nativeGetIrCodesByIdsContext(parent context.Context, db *gorm.DB, progName string, ids []int64) ([]*IrCode, error) {
	if db == nil || len(ids) == 0 {
		return nil, nil
	}
	// Dedup + drop non-positive ids, preserving first-seen order.
	seen := make(map[int64]struct{}, len(ids))
	clean := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(clean) == 0 {
		return nil, nil
	}
	nativeIrCodeBatchReads.Add(1)

	var out []*IrCode
	// Scan uses the same receiver addresses for the entire batch. Publish
	// a separate row after each scan so the next row can reuse that buffer.
	var decoded IrCode
	var deletedAt sql.NullTime
	destinations := []any{
		&decoded.ID, &decoded.CreatedAt, &decoded.UpdatedAt, &deletedAt,
		&decoded.CodeID, &decoded.ProgramName, &decoded.Version,
		&decoded.SourceCodeStartOffset, &decoded.SourceCodeEndOffset, &decoded.SourceCodeHash,
		&decoded.Opcode, &decoded.OpcodeName, &decoded.OpcodeOperator,
		&decoded.Name, &decoded.VerboseName, &decoded.ShortVerboseName, &decoded.String, &decoded.ReadableName, &decoded.ReadableNameShort,
		&decoded.CurrentBlock, &decoded.CurrentFunction, &decoded.IsFunction, &decoded.FormalArgs, &decoded.FreeValues, &decoded.MemberCallArgs,
		&decoded.SideEffects, &decoded.IsVariadic, &decoded.ReturnCodes, &decoded.IsExternal, &decoded.CodeBlocks,
		&decoded.EnterBlock, &decoded.ExitBlock, &decoded.DeferBlock, &decoded.ChildrenFunction, &decoded.ParentFunction,
		&decoded.IsBlock, &decoded.PredBlock, &decoded.SuccBlock, &decoded.Phis, &decoded.HasDefs, &decoded.Users, &decoded.Occulatation,
		&decoded.IsObject, &decoded.ObjectMembers, &decoded.ObjectMemberPairs, &decoded.IsObjectMember,
		&decoded.ObjectParent, &decoded.ObjectKey, &decoded.ObjectOwnerPairs,
		&decoded.MaskedCodes, &decoded.IsMasked, &decoded.Variable, &decoded.ProgramCompileHash,
		&decoded.TypeID, &decoded.Point, &decoded.Pointer, &decoded.ExtraInformation, &decoded.ConstType, &decoded.ConstID, &decoded.StorageFlags,
	}
	for start := 0; start < len(clean); start += nativeIrCodeBatchChunk {
		end := start + nativeIrCodeBatchChunk
		if end > len(clean) {
			end = len(clean)
		}
		chunk := clean[start:end]
		lookupIDs := chunk
		idColumn := "code_id"
		placeholders := make([]string, len(lookupIDs))
		args := make([]interface{}, 0, len(lookupIDs)+1)
		args = append(args, progName)
		for i, id := range lookupIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		q := bindSQLPlaceholdersDB(db, `SELECT `+nativeIrCodeColumnsFor(db)+` FROM `+QuoteIdent(db, TableIrCodes)+
			` WHERE program_name = ? AND `+idColumn+` IN (`+joinPlaceholders(placeholders)+`) AND deleted_at IS NULL ORDER BY code_id`)
		started := time.Now()
		ctx, cancel := nativeQueryContext(parent)
		rows, err := nativeQueryContextDB(db, ctx, q, args...)
		if err != nil {
			cancel()
			RecordDBRead(time.Since(started), true)
			logNativeSQL(q, time.Since(started), err)
			return nil, err
		}
		for rows.Next() {
			if err := rows.Scan(destinations...); err != nil {
				rows.Close()
				cancel()
				RecordDBRead(time.Since(started), true)
				logNativeSQL(q, time.Since(started), err)
				return nil, err
			}
			if deletedAt.Valid {
				t := deletedAt.Time
				decoded.DeletedAt = &t
			}
			decoded.expandStoredFields()
			row := decoded
			out = append(out, &row)
			decoded = IrCode{}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			cancel()
			RecordDBRead(time.Since(started), true)
			logNativeSQL(q, time.Since(started), err)
			return nil, err
		}
		rows.Close()
		cancel()
		RecordDBRead(time.Since(started), false)
		logNativeSQL(q, time.Since(started), nil)
	}
	warmIrConstValues(db, progName, out)
	return out, nil
}

// joinPlaceholders joins a slice of "?" placeholders with commas.
func joinPlaceholders(ps []string) string {
	if len(ps) == 0 {
		return ""
	}
	b := make([]byte, 0, len(ps)*2)
	for i, p := range ps {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, p...)
	}
	return string(b)
}

// irCodeConstOpcode is ssa.SSAOpcodeConstInst. irCodeConstTypeNormal is the
// only ConstType value this search accepts. Both stay SQL literals: a bound
// parameter hides them from the planner, and the partial const index is then
// ignored (the query falls back to scanning ir_codes).
const irCodeConstOpcode = 5
const irCodeConstTypeNormal = "normal"

func constLookupSQL(db *gorm.DB, operator, indexName string) string {
	from := QuoteIdent(db, TableIrCodes)
	// SQLite will not use the partial index for REGEXP while a plain opcode
	// index is present: REGEXP does not constrain "string", so the opcode
	// index looks cheaper and the query goes back to the wide rows. INDEXED BY
	// is SQLite-only; other dialects keep the literal predicate and their own
	// planner.
	if indexName != "" {
		from += ` INDEXED BY ` + QuoteIdent(db, indexName)
	}
	return fmt.Sprintf(
		`SELECT code_id FROM %s WHERE program_name = ? AND opcode = %d AND const_type = '%s' AND %s %s ? AND deleted_at IS NULL`,
		from, irCodeConstOpcode, irCodeConstTypeNormal, QuoteIdent(db, "string"), operator,
	)
}

// constLookupHintCache remembers whether the partial const index exists. The
// answer changes whenever a compile drops or rebuilds the IR secondary indexes,
// so it is tagged with an epoch instead of being cached forever.
var (
	constLookupHintCache sync.Map
	constLookupHintEpoch atomic.Uint64
)

type constLookupHintEntry struct {
	epoch uint64
	hint  string
}

// invalidateConstLookupIndexHint makes the next const lookup probe sqlite_master
// again. Called when the IR secondary indexes are dropped or restored.
func invalidateConstLookupIndexHint() {
	constLookupHintEpoch.Add(1)
}

// constLookupIndexMissing reports the error SQLite raises when an INDEXED BY
// clause names an index that no longer exists.
func constLookupIndexMissing(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no such index")
}

func constLookupIndexHint(ctx context.Context, db *gorm.DB) (string, error) {
	if db == nil || db.Dialect() == nil || db.CommonDB() == nil {
		return "", nil
	}
	switch db.Dialect().GetName() {
	case "sqlite3", "sqlite":
	default:
		return "", nil
	}
	key := db.CommonDB()
	epoch := constLookupHintEpoch.Load()
	if v, ok := constLookupHintCache.Load(key); ok {
		if entry, ok := v.(constLookupHintEntry); ok && entry.epoch == epoch {
			return entry.hint, nil
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var indexName string
	err := db.DB().QueryRowContext(ctx,
		`SELECT name FROM sqlite_master WHERE type='index' AND tbl_name=? AND name=? LIMIT 1`,
		TableIrCodes, irCodeConstLookupIndex,
	).Scan(&indexName)
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}
	hint := ""
	if err == nil {
		hint = indexName
	}
	constLookupHintCache.Store(key, constLookupHintEntry{epoch: epoch, hint: hint})
	return hint, nil
}

// nativeGetIrCodeIDsByConstType returns the code_ids matching the ConstType
// search predicate (opcode=5, const_type='normal', string exact or REGEXP),
// mirroring the GORM Model(&IrCode{}) path used by searchVariableWithFileFilter
// (including soft-delete deleted_at IS NULL). It is the A3 fast path: the GORM
// version built Model+Where+Pluck+YieldIrCode per call (3.59M calls on hadoop).
func nativeGetIrCodeIDsByConstType(db *gorm.DB, progName string, compareMode CompareMode, value string) ([]int64, error) {
	return nativeGetIrCodeIDsByConstTypeContext(context.Background(), db, progName, compareMode, value)
}

func nativeGetIrCodeIDsByConstTypeContext(parent context.Context, db *gorm.DB, progName string, compareMode CompareMode, value string) ([]int64, error) {
	if db == nil || progName == "" {
		return nil, nil
	}
	nativeConstTypeIDQueries.Add(1)
	started := time.Now()
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, nativeQueryTimeout())
	defer cancel()
	// Const text lives in ir_const_pool_v1, referenced by ir_codes.const_id.
	// A database written before the pool keeps one row per const instruction in
	// ir_consts_v1; one written before either keeps the text in ir_codes.string
	// and uses the legacy covering index.
	if irConstPoolHasProgram(ctx, db, progName) {
		ids, query, err := nativeGetConstIDsFromPool(ctx, db, progName, compareMode, value)
		RecordDBRead(time.Since(started), err != nil)
		logNativeSQL(query, time.Since(started), err)
		return ids, err
	}
	if irConstTableHasProgram(ctx, db, progName) {
		ids, query, err := nativeGetConstIDsFromIrConsts(ctx, db, progName, compareMode, value)
		RecordDBRead(time.Since(started), err != nil)
		logNativeSQL(query, time.Since(started), err)
		return ids, err
	}
	hint, err := constLookupIndexHint(ctx, db)
	if err != nil {
		query := bindSQLPlaceholdersDB(db, `SELECT name FROM sqlite_master WHERE type='index' AND tbl_name=? AND name=? LIMIT 1`)
		RecordDBRead(time.Since(started), true)
		logNativeSQL(query, time.Since(started), err)
		return nil, err
	}
	operator := "="
	if compareMode != ExactCompare {
		operator = RegexpOperator(db)
	}
	queryFor := func(hint string) string {
		return bindSQLPlaceholdersDB(db, constLookupSQL(db, operator, hint))
	}
	args := []interface{}{progName, value}
	q := queryFor(hint)
	rows, err := nativeQueryContextDB(db, ctx, q, args...)
	if err != nil && hint != "" && constLookupIndexMissing(err) && ctx.Err() == nil {
		// Another project's compile can drop the index between the probe and
		// the query. SQLite rejects the statement instead of ignoring the
		// hint, so reprobe and retry without a stale INDEXED BY.
		invalidateConstLookupIndexHint()
		if currentHint, hintErr := constLookupIndexHint(ctx, db); hintErr == nil {
			q = queryFor(currentHint)
			rows, err = nativeQueryContextDB(db, ctx, q, args...)
		}
	}
	if err != nil {
		RecordDBRead(time.Since(started), true)
		logNativeSQL(q, time.Since(started), err)
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			RecordDBRead(time.Since(started), true)
			logNativeSQL(q, time.Since(started), err)
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		RecordDBRead(time.Since(started), true)
		logNativeSQL(q, time.Since(started), err)
		return nil, err
	}
	RecordDBRead(time.Since(started), false)
	logNativeSQL(q, time.Since(started), nil)
	return ids, nil
}

// nativeGetConstIDsFromPool answers a ConstType search from the const pool.
// Exact lookups seek (program_name, const_id) and join the partial
// (program_name, const_id) index on ir_codes; a pattern has no range
// constraint, so it reads the narrow pool in row order and joins only the
// candidates. Either way the wide ir_codes row is touched once per hit.
func nativeGetConstIDsFromPool(ctx context.Context, db *gorm.DB, progName string, compareMode CompareMode, value string) ([]int64, string, error) {
	poolTable := QuoteIdent(db, TableIrConstPool)
	codesTable := QuoteIdent(db, TableIrCodes)
	from := ` FROM ` + poolTable + ` p JOIN ` + codesTable + ` c` +
		` ON c.program_name = p.program_name AND c.const_id = p.const_id`
	where := ` WHERE p.program_name = ? AND c.const_id <> 0 AND c.deleted_at IS NULL`
	var query string
	var args []interface{}
	if compareMode == ExactCompare {
		// The search value is text, but new pool keys also cover the kind.
		// Probe every kind so `1` finds both int 1 and the string "1". Include
		// the legacy text-only key so databases written before typed pool ids
		// remain searchable until their next compile.
		query = `SELECT c.code_id` + from + where + ` AND p.const_id IN (?,?,?,?,?,?)`
		args = []interface{}{progName}
		for kind := IrConstKindNil; kind <= IrConstKindString; kind++ {
			args = append(args, IrConstPoolID(kind, value))
		}
		args = append(args, IrConstHash(value))
	} else {
		// Match the narrow pool before joining instruction rows. DISTINCT
		// prevents SQLite from flattening the subquery into a full IR scan.
		// Encoded literals must be matched against their original bytes,
		// never against the database representation.
		col := QuoteIdent(db, "string")
		query = `SELECT c.code_id, p.encoded FROM (SELECT DISTINCT const_id, ` +
			`CASE WHEN kind = ? THEN ` + col + ` ELSE NULL END AS encoded FROM ` + poolTable +
			` WHERE program_name = ? AND (kind = ? OR ` + col + ` ` + RegexpOperator(db) + ` ?)) p` +
			` JOIN ` + codesTable + ` c ON c.const_id = p.const_id` +
			` WHERE c.program_name = ? AND c.const_id <> 0 AND c.deleted_at IS NULL`
		args = []interface{}{irConstEncodedString, progName, irConstEncodedString, value, progName}
	}
	query = bindSQLPlaceholdersDB(db, query)
	rows, err := nativeQueryContextDB(db, ctx, query, args...)
	if err != nil {
		return nil, query, err
	}
	defer rows.Close()
	var ids []int64
	var pattern *regexp.Regexp
	var id int64
	var encoded sql.NullString
	for rows.Next() {
		if compareMode == ExactCompare {
			err = rows.Scan(&id)
		} else {
			err = rows.Scan(&id, &encoded)
		}
		if err != nil {
			return nil, query, err
		}
		if encoded.Valid {
			if pattern == nil {
				pattern, err = regexp.Compile(value)
				if err != nil {
					return nil, query, err
				}
			}
			raw, err := base64.StdEncoding.DecodeString(encoded.String)
			if err != nil {
				return nil, query, err
			}
			if !pattern.Match(raw) {
				continue
			}
		}
		ids = append(ids, id)
	}
	return ids, query, rows.Err()
}

// nativeGetConstIDsFromIrConsts answers a ConstType search from the legacy
// const table. Exact lookups seek (program_name, const_hash) and verify the text; a
// pattern has no range constraint, so it reads the narrow table in row order
// instead of dragging ir_codes' wide rows. SQLite would otherwise pick the hash
// index and add one row lookup per const.
func nativeGetConstIDsFromIrConsts(ctx context.Context, db *gorm.DB, progName string, compareMode CompareMode, value string) ([]int64, string, error) {
	table := QuoteIdent(db, TableIrConsts)
	stringColumn := QuoteIdent(db, "string")
	query := `SELECT code_id FROM ` + table + ` WHERE program_name = ? AND ` + stringColumn + ` ` + RegexpOperator(db) + ` ?`
	args := []interface{}{progName, value}
	if compareMode == ExactCompare {
		query = `SELECT code_id FROM ` + table + ` WHERE program_name = ? AND const_hash = ? AND ` + stringColumn + ` = ?`
		args = []interface{}{progName, IrConstHash(value), value}
	} else if schema.IsSQLite(db) {
		// SQLite would otherwise pick the hash index and add one row lookup per
		// const; the pattern has no range constraint, so scan the narrow table.
		query = `SELECT code_id FROM ` + table + ` NOT INDEXED WHERE program_name = ? AND ` + stringColumn + ` REGEXP ?`
	}
	query = bindSQLPlaceholdersDB(db, query)
	rows, err := nativeQueryContextDB(db, ctx, query, args...)
	if err != nil {
		return nil, query, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, query, err
		}
		ids = append(ids, id)
	}
	return ids, query, rows.Err()
}

func nativeContextErr(err error) bool {
	return err != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded))
}

// nativePrepareQuery is the single place native SQL is adapted to a dialect:
// "?" becomes "$n" for Postgres and DM receives its normalized query form.
// Callers may still pass a pre-bound query; binding is idempotent.
func nativePrepareQuery(db *gorm.DB, query string) string {
	query = bindSQLPlaceholdersDB(db, query)
	if damenggorm.IsDM(db) {
		query = damenggorm.NormalizeQuery(query)
	}
	return query
}

func nativeQueryRowContext(db *gorm.DB, ctx context.Context, query string, args ...interface{}) *sql.Row {
	if db == nil {
		return nil
	}
	common := db.CommonDB()
	if common == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	query = nativePrepareQuery(db, query)
	switch q := common.(type) {
	case *sql.DB:
		return q.QueryRowContext(ctx, query, args...)
	case *sql.Tx:
		return q.QueryRowContext(ctx, query, args...)
	default:
		return common.QueryRow(query, args...)
	}
}

func nativeQueryContextDB(db *gorm.DB, ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	if db == nil {
		return nil, sql.ErrConnDone
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if db.Error != nil {
		return nil, db.Error
	}
	query = nativePrepareQuery(db, query)
	common := db.CommonDB()
	if common == nil {
		return nil, sql.ErrConnDone
	}
	switch q := common.(type) {
	case *sql.DB:
		return q.QueryContext(ctx, query, args...)
	case *sql.Tx:
		return q.QueryContext(ctx, query, args...)
	default:
		return common.Query(query, args...)
	}
}

// nativeExecContextDB executes a statement on the database or transaction
// behind a gorm handle without building a gorm scope.
func nativeExecContextDB(db *gorm.DB, ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	if db == nil {
		return nil, sql.ErrConnDone
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query = nativePrepareQuery(db, query)
	common := db.CommonDB()
	if common == nil {
		return nil, sql.ErrConnDone
	}
	switch q := common.(type) {
	case *sql.DB:
		return q.ExecContext(ctx, query, args...)
	case *sql.Tx:
		return q.ExecContext(ctx, query, args...)
	default:
		return common.Exec(query, args...)
	}
}

// nativeExec runs a statement through the dialect-aware native executor with a
// background context. Business code must use this instead of db.Exec/tx.Exec
// when it issues hand-written SQL.
func nativeExec(db *gorm.DB, query string, args ...interface{}) error {
	_, err := nativeExecContextDB(db, context.Background(), query, args...)
	return err
}
