package ssadb

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yak/ssa/reportstore"
)

var SSAProjectTables = []any{
	// instruction
	&IrCode{},
	&IrConst{},
	&IrIndex{},
	&IrNamePool{},
	// source code
	&IrSource{},
	// type
	&IrType{},
	// program
	&IrProgram{},
	&IrOffset{},

	// memory analysis facts
	&IrMemObject{},
	&IrMemOp{},
	&IrAliasEdge{},

	// audit
	&AuditResult{},
	&AuditNode{},
	&AuditEdge{},
	&schema.SSARisk{},
	&schema.SSARiskDisposals{},

	&schema.SyntaxFlowScanTask{},

	// report
	&schema.ReportRecord{},
	&reportstore.SSAReportRecord{},
	&reportstore.SSAReportRecordFile{},

	//diff result
	&schema.SSADiffResult{},

	&schema.ProjectGeneralStorage{},
}

func init() {
	schema.RegisterDatabaseSchema(schema.KEY_SCHEMA_SSA_DATABASE, SSAProjectTables...)
	// A store whose version already matches this build needs neither patch:
	// the tables, indexes and column types are what this build writes.
	schema.RegisterDatabaseSchemaVersion(schema.KEY_SCHEMA_SSA_DATABASE, schema.DatabaseSchemaVersion{
		Current: currentIRSchemaVersion,
		Read:    readIRSchemaVersion,
		Write:   writeIRSchemaVersion,
	})
	schema.RegisterDatabasePatchChecked(schema.KEY_SCHEMA_SSA_DATABASE, ensureMySQLLongTextColumns)
	// Memory facts are derived from the IR and written again by every compile.
	// Stores written by the previous engine can hold rows the old write path
	// inserted more than once; collapse them before the required unique key is
	// installed, or every such store fails to open.
	schema.RegisterDatabasePatchChecked(schema.KEY_SCHEMA_SSA_DATABASE, dedupeIRMemFacts)
	// A table without its upsert conflict target cannot accept writes at all,
	// so a missing key is reported through ErrRequiredSchemaPatch and the open
	// fails instead of leaving a database that breaks late in a compile.
	schema.RegisterDatabasePatchChecked(schema.KEY_SCHEMA_SSA_DATABASE, ensureIRIndexes)
	// gorm.Open copies gorm.DefaultCallback exactly once and never re-reads
	// it, so the timing callbacks have to be on the default before the SSA
	// database opens. Importing ssadb is what triggers the open.
	EnsureDBOpCallbacks(nil)
}

// irLongTextTables are the MySQL tables that hold compiler-rendered content.
// GORM turns a `type:text` tag into MySQL TEXT (65,535 bytes, dialect_mysql.go
// DataTypeOf), and MySQL in strict mode rejects a longer value with
// `Error 1406 (22001): Data too long for column ...`; one rejected row aborts
// the whole instruction flush.
//
// A hand-maintained column list kept missing writers: compiling Apache OFBiz
// (19,743 files) overflowed ir_programs.extra_file, ir_codes.pointer and
// ir_codes.object_member_pairs, none of which the original seven-column list
// covered. Every text column in these tables can grow with the program
// (serialized []int64 relations, JSON metadata, source copies), so the patch
// widens all of them instead of tracking individual writers.
var irLongTextTables = []string{
	TableIrPrograms,
	TableIrSources,
	TableIrCodes,
	TableIrConsts,
	TableIrConstPool,
	TableIrTypes,
	TableIrOffsets,
	TableIrIndices,
	TableIrNamePool,
	TableIrMemObjects,
	TableIrMemOps,
	TableIrAliasEdges,
	TableAuditResults,
	TableAuditNodes,
	TableAuditEdges,
}

// boundedTextTypes are the text types smaller than LONGTEXT: TEXT is 65,535
// bytes, and tinytext/mediumtext are bounded as well.
var boundedTextTypes = []string{"text", "tinytext", "mediumtext"}

// boundedTextColumns returns the (table, column) pairs in tables whose type is
// one of boundedTextTypes. The catalog query is MySQL's: it is the only
// supported dialect whose TEXT types carry a byte cap. One read covers every
// table, so an upgraded store pays a single query instead of one per column.
func boundedTextColumns(db *gorm.DB, tables []string) ([][2]string, error) {
	tablePlaceholders := strings.TrimSuffix(strings.Repeat("?, ", len(tables)), ", ")
	typePlaceholders := strings.TrimSuffix(strings.Repeat("?, ", len(boundedTextTypes)), ", ")
	args := make([]any, 0, len(tables)+len(boundedTextTypes))
	for _, table := range tables {
		args = append(args, table)
	}
	for _, dataType := range boundedTextTypes {
		args = append(args, dataType)
	}
	rows, err := nativeQueryContextDB(db, nil,
		`SELECT TABLE_NAME, COLUMN_NAME FROM information_schema.COLUMNS
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME IN (`+tablePlaceholders+`)
		 AND DATA_TYPE IN (`+typePlaceholders+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("read column types before widening to LONGTEXT: %w", err)
	}
	defer rows.Close()
	var columns [][2]string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return nil, fmt.Errorf("read column types before widening to LONGTEXT: %w", err)
		}
		columns = append(columns, [2]string{table, column})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read column types before widening to LONGTEXT: %w", err)
	}
	return columns, nil
}

// ensureMySQLLongTextColumns widens every bounded text column in
// irLongTextTables to LONGTEXT. SQLite and PostgreSQL TEXT are unbounded, so
// this is MySQL-only. The failure is reported, not fatal: the store still reads
// and writes short values, and the schema version stays unmarked so the next
// open retries the widening.
func ensureMySQLLongTextColumns(db *gorm.DB) error {
	if dialectOf(db) != sqlDialectMySQL {
		return nil
	}
	columns, err := boundedTextColumns(db, irLongTextTables)
	if err != nil {
		return err
	}
	// Group the columns by table and widen them in one ALTER. MySQL copies the
	// table for a TEXT -> LONGTEXT change, so one statement per column would
	// rebuild ir_codes once per relation column; an OFBiz-sized store
	// (4 GB ir_codes) would pay ~20 full rebuilds during a single upgrade.
	byTable := map[string][]string{}
	tables := make([]string, 0, len(columns))
	for _, column := range columns {
		if _, ok := byTable[column[0]]; !ok {
			tables = append(tables, column[0])
		}
		byTable[column[0]] = append(byTable[column[0]], column[1])
	}
	sort.Strings(tables)
	var failures []error
	for _, table := range tables {
		names := byTable[table]
		sort.Strings(names)
		clauses := make([]string, 0, len(names))
		for _, name := range names {
			clauses = append(clauses, "MODIFY COLUMN "+QuoteIdent(db, name)+" LONGTEXT")
		}
		ddl := "ALTER TABLE " + QuoteIdent(db, table) + " " + strings.Join(clauses, ", ")
		if err := nativeExec(db, ddl); err != nil {
			failures = append(failures, fmt.Errorf("widen %s text columns to LONGTEXT: %w", table, err))
			continue
		}
		log.Infof("MySQL: %s text columns changed to LONGTEXT: %s", table, strings.Join(names, ", "))
	}
	return errors.Join(failures...)
}

// irMemFactUniqueKeys names the derived memory-fact tables and the key their
// required unique index enforces. Every row is a compiler fact, so a key means
// the same fact; duplicates are an artifact of the legacy append-only write
// path, not user data.
var irMemFactUniqueKeys = []struct {
	table string
	index string
	keys  []string
}{
	{TableIrMemObjects, uxIrMemObjectsProgObj, []string{"program_name", "object_id"}},
	{TableIrMemOps, uxIrMemOpsProgSiteOrd, []string{"program_name", "site_id", "op_kind", "arg_ordinal"}},
	{TableIrAliasEdges, uxIrAliasEdgesProgEdge, []string{"program_name", "dst_id", "src_id", "edge_kind", "const_offset"}},
}

const irMemFactDedupeTimeout = 10 * time.Minute

// dedupeIRMemFacts collapses duplicate rows in the derived memory-fact tables.
//
// Before the upsert path existed the engine inserted mem facts without a
// conflict target, so a store written by main can hold the same
// (program_name, object_id) more than once: compiling the 8 MB xxl-job project
// with main produces 2,098 object rows for 1,986 distinct keys. The PR makes
// these keys required, and a required key that cannot be built refuses the open;
// without this step every such store is unopenable after the upgrade.
//
// The rows are derived: the next compile rewrites them through the upsert
// path, and MemFactsSchemaVersion already makes readers treat a program without
// the current fact version as uncovered. The IR tables (ir_types_v2,
// ir_offsets_v2) keep the stricter rule and are never deduplicated here.
func dedupeIRMemFacts(db *gorm.DB) error {
	if db == nil || db.Dialect() == nil {
		return nil
	}
	var failures []error
	for _, target := range irMemFactUniqueKeys {
		if !db.HasTable(target.table) {
			continue
		}
		// The required unique key already proves the key is duplicate-free;
		// skipping avoids rewriting a store that an older build (or a
		// concurrent open) has already migrated. Verify its definition, not
		// only its name: a same-named non-unique, partial or wrong-column
		// index must fail explicitly instead of being mistaken for the key.
		spec := IndexSpec{
			Name:     target.index,
			Table:    target.table,
			Columns:  target.keys,
			Unique:   true,
			Required: true,
		}
		state, detail, err := checkIndexDefinition(db, spec)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		switch state {
		case indexMatches:
			continue
		case indexMismatch:
			failures = append(failures, fmt.Errorf("collapse duplicate %s rows: required unique index %s exists with a different definition (%s)", target.table, target.index, detail))
			continue
		}
		query, err := dedupeIRMemFactsDeleteSQL(db, target.table, target.keys)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), irMemFactDedupeTimeout)
		result, err := nativeExecContextDB(db, ctx, query)
		cancel()
		if err != nil {
			failures = append(failures, fmt.Errorf("collapse duplicate %s rows: %w", target.table, err))
			continue
		}
		if result != nil {
			if affected, err := result.RowsAffected(); err == nil && affected > 0 {
				log.Infof("SSA database: collapsed %d duplicate rows in %s before installing its unique key", affected, target.table)
			}
		}
	}
	return errors.Join(failures...)
}

// dedupeIRMemFactsDeleteSQL deletes every row except the highest id per key.
// It must stay a single set-based statement: the legacy NOT IN (SELECT MAX(id)
// ... GROUP BY ...) form is planned as a per-row SubPlan on PostgreSQL when
// the subquery exceeds work_mem, turning a 4M-row dedupe into O(N^2).
func dedupeIRMemFactsDeleteSQL(db *gorm.DB, table string, keys []string) (string, error) {
	quotedTable := QuoteIdent(db, table)
	id := QuoteIdent(db, "id")
	partition := make([]string, 0, len(keys))
	for _, key := range keys {
		partition = append(partition, QuoteIdent(db, key))
	}
	ranked := "SELECT " + id + ", ROW_NUMBER() OVER (PARTITION BY " +
		strings.Join(partition, ", ") + " ORDER BY " + id + " DESC) AS " +
		QuoteIdent(db, "rn") + " FROM " + quotedTable
	switch dialectOf(db) {
	case sqlDialectPostgres:
		// DELETE ... USING joins the ranked rows by id, so PostgreSQL plans a
		// hash/merge join instead of evaluating a SubPlan for every target row.
		victim := QuoteIdent(db, "victim")
		rankedAlias := QuoteIdent(db, "ranked")
		return "DELETE FROM " + quotedTable + " AS " + victim +
			" USING (" + ranked + ") AS " + rankedAlias +
			" WHERE " + victim + "." + id + " = " + rankedAlias + "." + id +
			" AND " + rankedAlias + "." + QuoteIdent(db, "rn") + " > 1", nil
	case sqlDialectMySQL:
		// MySQL refuses to delete from a table referenced by a plain subquery;
		// the window-function derived table is materialized and joined by the
		// primary key instead.
		victim := QuoteIdent(db, "victim")
		duplicates := QuoteIdent(db, "duplicates")
		return "DELETE " + victim +
			" FROM " + quotedTable + " AS " + victim +
			" JOIN (SELECT " + id + " FROM (" + ranked + ") AS " + QuoteIdent(db, "ranked") +
			" WHERE " + QuoteIdent(db, "rn") + " > 1) AS " + duplicates +
			" ON " + victim + "." + id + " = " + duplicates + "." + id, nil
	case sqlDialectSQLite, sqlDialectDM:
		return "DELETE FROM " + quotedTable +
			" WHERE " + id + " IN (SELECT " + id + " FROM (" + ranked + ") AS " +
			QuoteIdent(db, "ranked") + " WHERE " + QuoteIdent(db, "rn") + " > 1)", nil
	default:
		return "", fmt.Errorf("collapse duplicate %s rows: unsupported SSA IR dialect %q", table, db.Dialect().GetName())
	}
}

// irCodeConstLookupIndex is the legacy covering lookup for ConstType searches.
// New databases write const text to ir_consts_v1 and never create this index;
// it survives only on databases written before the const table, where the
// legacy fallback query still uses it. Creating it again is intentionally not
// done: the partial predicate it needs is satisfied by short consts only, and
// a rebuilt index would be dead weight during every compile. The WHERE clause
// in constLookupSQL matches these literals; a bound opcode or const_type
// parameter makes SQLite ignore this index.
const irCodeConstLookupIndex = "idx_ir_codes_const_lookup"

// tableColumnType is the catalog read used by migrations and conformance
// checks. Callers must not query sqlite_master, pg_indexes, information_schema
// or ALL_TAB_COLUMNS directly; each dialect exposes a different catalog shape.
func tableColumnType(db *gorm.DB, table, column string) (string, bool) {
	if db == nil || db.Dialect() == nil {
		return "", false
	}
	if dialectOf(db) == sqlDialectSQLite {
		rows, err := nativeQueryContextDB(db, nil, `PRAGMA table_info(`+QuoteIdent(db, table)+`)`)
		if err != nil {
			return "", false
		}
		defer rows.Close()
		for rows.Next() {
			var cid, notNull, primaryKey int
			var name, columnType string
			var defaultValue interface{}
			if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
				return "", false
			}
			if strings.EqualFold(name, column) {
				return strings.ToLower(strings.TrimSpace(columnType)), true
			}
		}
		return "", false
	}
	var query string
	args := []interface{}{table, column}
	switch dialectOf(db) {
	case sqlDialectMySQL:
		query = `SELECT DATA_TYPE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`
	case sqlDialectPostgres:
		query = `SELECT data_type FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?`
	case sqlDialectDM:
		query = `SELECT DATA_TYPE FROM ALL_TAB_COLUMNS WHERE OWNER = SYS_CONTEXT('USERENV','CURRENT_SCHEMA') AND TABLE_NAME = ? AND COLUMN_NAME = ?`
		args = []interface{}{strings.ToUpper(table), strings.ToUpper(column)}
	default:
		return "", false
	}
	var columnType string
	row := nativeQueryRowContext(db, nil, query, args...)
	if row == nil {
		return "", false
	}
	if err := row.Scan(&columnType); err != nil {
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(columnType)), true
}

func GetDB() *gorm.DB {
	db := consts.GetGormSSAProjectDataBase()
	return db
}

func SetDB(db *gorm.DB) {
	consts.SetGormSSAProjectDatabase(db)
}

func DeleteProgram(db *gorm.DB, program string) {
	if err := DeleteProgramChecked(db, program); err != nil {
		log.Errorf("delete program %q: %v", program, err)
	}
}

// DeleteProgramChecked retries each table independently and reports all
// failures after attempting every child table. The program identity is removed
// last, only after its children are gone, so node-driven cleanup can retry a
// partial deletion instead of mistaking it for an already-absent program.
func DeleteProgramChecked(db *gorm.DB, program string) error {
	if err := validateProgramDeletion(db, program); err != nil {
		return err
	}
	if handled, err := deleteShardedProgram(db, program, true); handled || err != nil {
		return err
	}
	err := errors.Join(
		deleteProgramCodeOnly(db, program),
		deleteProgramAuditResult(db, program),
		deleteProgramRiskAndScanTask(db, program),
	)
	if err != nil {
		return err
	}
	return retryProgramDelete(TableIrPrograms, func() error {
		return db.Model(&IrProgram{}).Where("program_name = ?", program).Unscoped().Delete(&IrProgram{}).Error
	})
}

// DeleteProgramIrCode removes IR and dependent audit rows for recompilation.
// It returns the collected failures only after all tables have been attempted.
func DeleteProgramIrCode(db *gorm.DB, program string) error {
	if err := validateProgramDeletion(db, program); err != nil {
		return err
	}
	if handled, err := deleteShardedProgram(db, program, false); handled || err != nil {
		return err
	}
	return errors.Join(
		deleteProgramCodeOnly(db, program),
		deleteProgramAuditResult(db, program), // audit results depend on IR code
	)
}

func deleteProgramCodeOnly(db *gorm.DB, program string) error {
	deleteCache(program)
	DropIrConstPool(program)
	DropIrConstValueCache(program)
	return errors.Join(
		deleteProgramRows(db, TableIrCodes, "program_name = ?", program),
		deleteOptionalProgramRows(db, TableIrConsts, "program_name = ?", program),
		deleteOptionalProgramRows(db, TableIrConstPool, "program_name = ?", program),
		deleteOptionalProgramRows(db, TableIrMemObjects, "program_name = ?", program),
		deleteOptionalProgramRows(db, TableIrMemOps, "program_name = ?", program),
		deleteOptionalProgramRows(db, TableIrAliasEdges, "program_name = ?", program),
		deleteProgramRows(db, TableIrIndices, "program_name = ?", program),
		deleteProgramRows(db, TableIrNamePool, "program_name = ?", program),
		deleteProgramRows(db, TableIrSources, "program_name = ?", program),
		deleteProgramRows(db, TableIrSources, "folder_path = ? AND file_name = ?", "/", program),
		deleteProgramRows(db, TableIrTypes, "program_name = ?", program),
		deleteProgramRows(db, TableIrOffsets, "program_name = ?", program),
	)
}

func deleteProgramAuditResult(db *gorm.DB, program string) error {
	return errors.Join(
		deleteProgramRows(db, TableAuditResults, "program_name = ?", program),
		deleteProgramRows(db, TableAuditNodes, "program_name = ?", program),
		deleteProgramRows(db, TableAuditEdges, "program_name = ?", program),
	)
}

func deleteProgramRiskAndScanTask(db *gorm.DB, program string) error {
	return errors.Join(
		deleteProgramRows(db, schema.TableSSARisks, "program_name = ?", program),
		deleteProgramRows(db, schema.TableSyntaxFlowScanTask, "programs = ?", program),
	)
}

func validateProgramDeletion(db *gorm.DB, program string) error {
	if db == nil {
		return errors.New("SSA IR database is not configured")
	}
	if strings.TrimSpace(program) == "" {
		return errors.New("SSA IR program name is required")
	}
	return nil
}

// deleteOptionalProgramRows drops rows from a table that a database written by
// an older build may not have: the legacy const table is absent on new
// databases, and the const pool is absent on every database written before
// it. A missing table is not a failed delete, and it is a stable condition:
// retrying it only burns the backoff budget below.
func deleteOptionalProgramRows(db *gorm.DB, table, condition string, args ...any) error {
	// Skip the query when the table is absent. Relying on the missing-table
	// error alone still makes the ORM log a red error for a condition that is
	// expected on new databases.
	if !db.HasTable(table) {
		return nil
	}
	err := deleteProgramRows(db, table, condition, args...)
	if err != nil && isMissingTableError(err) {
		return nil
	}
	return err
}

// isMissingTableError reports the stable "this schema has no such table" case
// from every supported dialect. It is not transient, so a retry loop must not
// spend its backoff on it. Match the relation/table form, not a bare "does not
// exist": a missing column is a schema bug that must keep its original error.
func isMissingTableError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "no such table"): // SQLite
		return true
	case strings.Contains(message, "42p01"): // PostgreSQL SQLSTATE undefined_table
		return true
	case strings.Contains(message, `relation "`) && strings.Contains(message, "does not exist"): // PostgreSQL
		return true
	case strings.Contains(message, "error 1146"): // MySQL ER_NO_SUCH_TABLE
		return true
	case strings.Contains(message, "table") && strings.Contains(message, "doesn't exist"): // MySQL text form
		return true
	case strings.Contains(message, "error -2106"): // DM invalid table or view name
		return true
	default:
		return false
	}
}

// dropIndex uses the dialect's DROP INDEX syntax. MySQL rejects the
// IF EXISTS modifier, so it removes the index through ALTER TABLE.
func dropIndex(db *gorm.DB, table, index string) error {
	if dialectOf(db) == sqlDialectMySQL {
		return nativeExec(db, "ALTER TABLE "+QuoteIdent(db, table)+" DROP INDEX "+QuoteIdent(db, index))
	}
	return nativeExec(db, "DROP INDEX IF EXISTS "+QuoteIdent(db, index))
}

func deleteProgramRows(db *gorm.DB, table, condition string, args ...any) error {
	return retryProgramDelete(table, func() error {
		return nativeExec(db, "DELETE FROM "+QuoteIdent(db, table)+" WHERE "+condition, args...)
	})
}

const programDeleteAttempts = 3

func retryProgramDelete(name string, deleteFn func() error) error {
	var err error
	for attempt := 1; attempt <= programDeleteAttempts; attempt++ {
		if err = deleteFn(); err == nil {
			return nil
		}
		// A missing table will not appear on the next attempt. Returning at
		// once keeps the caller's "optional table" handling cheap: a schema
		// without the legacy const table used to spend 3 attempts and 150ms of
		// backoff on every program delete.
		if isMissingTableError(err) {
			return fmt.Errorf("%s: %w", name, err)
		}
		if attempt < programDeleteAttempts {
			time.Sleep(time.Duration(attempt) * 50 * time.Millisecond)
		}
	}
	return fmt.Errorf("%s: delete failed after %d attempts: %w", name, programDeleteAttempts, err)
}

// redundantIRIndexes are single-column B-trees that a composite index already
// answers, or that no IR query filters on. They cost a B-tree build on every
// compile and, on a Hue-sized database, about 860MB of the file. The model
// tags no longer create them; this list prunes databases created by older
// binaries. Removing a redundant index preserves every row and also improves
// writes when a populated database is recompiled.
var redundantIRIndexes = []struct{ table, index string }{
	{TableIrCodes, "idx_ir_codes_program_name"},           // ux_ir_codes_program_code is (program_name, code_id)
	{TableIrCodes, "idx_ir_codes_code_id"},                // every lookup also binds program_name
	{TableIrCodes, "idx_ircode_program_opcode"},           // idx_ir_codes_program_opcode is (program_name, opcode)
	{TableIrCodes, "idx_ir_codes_version"},                // version lives on ir_programs
	{TableIrCodes, "idx_ir_codes_program_compile_hash"},   // never a predicate
	{TableIrCodes, "idx_ir_codes_const_type"},             // const lookups use idx_ir_codes_const_lookup
	{TableIrOffsets, "idx_ir_offsets_program_name"},       // ux_ir_offsets_v2_program_value_file_range prefix
	{TableIrOffsets, "idx_ir_offsets_value_id"},           // the same UNIQUE index covers (program_name, value_id)
	{TableIrOffsets, "idx_ir_offsets_start_offset"},       // never a predicate
	{TableIrIndices, "idx_ir_indices_v1_program_name"},    // idx_ir_indices_program_value is (program_name, value_id)
	{TableIrIndices, "idx_ir_indices_v1_value_id"},        // the composite covers it
	{TableIrIndices, "idx_ir_indices_v1_owner_value_id"},  // never a predicate
	{TableIrIndices, "idx_ir_indices_v1_version_id"},      // read, never filtered
	{TableIrNamePool, "idx_ir_name_pool_v1_program_name"}, // idx_ir_name_pool_program_name_name prefix
	{TableIrNamePool, "idx_ir_name_pool_v1_name"},         // name lookups bind program_name too
	// deleted_at is NULL on every IR row (the IR tables are never soft
	// deleted), and every IR query binds program_name first, so these
	// B-trees have no selectivity and are never chosen. They come from
	// gorm.Model's `sql:"index"` tag, which IRModel drops.
	{TableIrCodes, "idx_ir_codes_deleted_at"},
	{TableIrOffsets, "idx_ir_offsets_deleted_at"},
	{TableIrIndices, "idx_ir_indices_v1_deleted_at"},
	{TableIrTypes, "idx_ir_types_v2_deleted_at"},
	// GetScope is the only scope_name reader and it is dead code
	// (GetScopeFromIrScopeName returns "not implemented").
	{TableIrIndices, "idx_ir_indices_v1_scope_name"},
	// idx_ir_codes_program_code duplicates ux_ir_codes_program_code exactly:
	// same two columns, same order. Production served 23,628,585 lookups through
	// the unique index and 474 through this copy, which still costs 5,073 MB of
	// disk and one btree insert per written row.
	{TableIrCodes, "idx_ir_codes_program_code"},
	// Scoped covering indexes serve these name lookups.
	{TableIrIndices, "idx_ir_indices_v1_variable_id"},
	{TableIrIndices, "idx_ir_indices_v1_class_id"},
	{TableIrIndices, "idx_ir_indices_v1_field_id"},
	// The SQLite offset query adds a unary "+" to variable_name on purpose: the
	// index makes SQLite pick a scan of every instruction named "this"
	// (about 40ms per lookup instead of 20us through the value prefix).
	// PostgreSQL rejects that syntax, so other dialects keep the plain column.
	{TableIrOffsets, "idx_ir_offsets_variable_name"},
	// GetValueBeforeEndOffset is the only end_offset reader; with the
	// file_hash index present SQLite picks file_hash (4ms against 77ms).
	{TableIrOffsets, "idx_ir_offsets_end_offset"},
}

func pruneRedundantIRIndexes(db *gorm.DB) {
	if db == nil || db.Dialect() == nil {
		return
	}
	if !indexDialectFor(db).SupportsIndexPruning() {
		return
	}
	dropped := 0
	for _, redundant := range redundantIRIndexes {
		if !hasNamedIndex(db, redundant.table, redundant.index) {
			continue
		}
		if err := nativeExec(db, `DROP INDEX IF EXISTS `+QuoteIdent(db, redundant.index)); err != nil {
			log.Warnf("[ir-index-prune] drop %s: %v", redundant.index, err)
			continue
		}
		dropped++
	}
	if dropped > 0 {
		log.Infof("[ir-index-prune] removed %d redundant IR indexes", dropped)
	}
}
