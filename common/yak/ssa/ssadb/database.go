package ssadb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils/damenggorm"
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
	schema.RegisterDatabasePatch(schema.KEY_SCHEMA_SSA_DATABASE, patchIrSourceQuotedCode)
	schema.RegisterDatabasePatch(schema.KEY_SCHEMA_SSA_DATABASE, patchMySQLIRTextColumns)
	schema.RegisterDatabasePatchChecked(schema.KEY_SCHEMA_SSA_DATABASE, patchIrCodeIndex)
	// A type table without the upsert conflict target cannot accept writes at
	// all, so its failure is reported through ErrRequiredSchemaPatch and the
	// open fails instead of leaving a database that breaks late in a compile.
	schema.RegisterDatabasePatchChecked(schema.KEY_SCHEMA_SSA_DATABASE, patchIrTypeIndexes)
	// gorm.Open copies gorm.DefaultCallback exactly once and never re-reads
	// it, so the timing callbacks have to be on the default before the SSA
	// database opens. Importing ssadb is what triggers the open.
	EnsureDBOpCallbacks(nil)
}

// patchIrSourceQuotedCode patches the QuotedCode column type based on database dialect
// MySQL: use LONGTEXT for large text storage (up to 4GB)
// PostgreSQL: use TEXT (unlimited length)
// SQLite: use TEXT (supports up to 2GB, no modification needed)
func patchIrSourceQuotedCode(db *gorm.DB) {
	if !db.HasTable(TableIrSources) {
		return
	}

	dialect := db.Dialect().GetName()
	switch dialect {
	case "mysql":
		// For MySQL, change TEXT to LONGTEXT to support larger source files
		// TEXT in MySQL is limited to ~64KB, but LONGTEXT can store up to 4GB
		err := nativeExec(db, "ALTER TABLE "+QuoteIdent(db, TableIrSources)+" MODIFY COLUMN "+QuoteIdent(db, "quoted_code")+" LONGTEXT")
		if err != nil {
			log.Warnf("failed to modify %s.quoted_code to LONGTEXT for MySQL: %v", TableIrSources, err)
		} else {
			log.Infof("MySQL: %s.quoted_code column type changed to LONGTEXT", TableIrSources)
		}
	case "postgres", "postgresql":
		// PostgreSQL TEXT type already supports unlimited length, no modification needed
		log.Debugf("PostgreSQL: %s.quoted_code uses TEXT type (unlimited length)", TableIrSources)
	case "sqlite3", "sqlite":
		// SQLite TEXT type supports up to 2GB (SQLITE_MAX_LENGTH), no modification needed
		log.Debugf("SQLite: %s.quoted_code uses TEXT type (up to 2GB)", TableIrSources)
	default:
		// For other databases, use default TEXT type
		log.Debugf("Database dialect %s: using default TEXT type for %s.quoted_code", dialect, TableIrSources)
	}
}

// patchMySQLIRTextColumns lifts the 64 KiB TEXT limit on columns that hold
// source-derived text. GORM maps `type:text` to MySQL TEXT, and MySQL rejects
// a larger value with `Error 1406 (22001): Data too long for column 'string'`
// in strict mode. A single string constant above 64 KiB aborts the whole
// instruction flush, and the compile fails at persist. SQLite and PostgreSQL
// TEXT are unbounded, so this migration is MySQL-only.
//
// The column type is probed before ALTER so an already-migrated database pays
// one information_schema query per column instead of a table rebuild.
func patchMySQLIRTextColumns(db *gorm.DB) {
	if dialectOf(db) != sqlDialectMySQL {
		return
	}
	columns := []struct{ table, column string }{
		{TableIrCodes, "string"},
		{TableIrCodes, "readable_name"},
		{TableIrCodes, "extra_information"},
		{TableIrConstPool, "string"},
		{TableIrTypes, "string"},
		{TableIrTypes, "extra_information"},
	}
	for _, item := range columns {
		if !db.HasTable(item.table) {
			continue
		}
		if columnType, ok := tableColumnType(db, item.table, item.column); ok && columnType == "longtext" {
			continue
		}
		ddl := "ALTER TABLE " + QuoteIdent(db, item.table) +
			" MODIFY COLUMN " + QuoteIdent(db, item.column) + " LONGTEXT"
		if err := nativeExec(db, ddl); err != nil {
			log.Warnf("failed to widen %s.%s to LONGTEXT for MySQL: %v", item.table, item.column, err)
			continue
		}
		log.Infof("MySQL: %s.%s column type changed to LONGTEXT", item.table, item.column)
	}
}

// doSSAPatch 添加数据库索引以优化查询性能
func patchIrCodeIndex(db *gorm.DB) error {
	if damenggorm.IsDM(db) {
		if err := installDMIRIndexes(db); err != nil {
			return fmt.Errorf("install DM IR indexes: %w", err)
		}
		return nil
	}
	if !db.HasTable(TableIrCodes) {
		return nil
	}

	// 为 ir_codes 表添加复合索引 (program_name, code_id)
	// 这是最常见的查询模式: WHERE program_name = ? AND code_id IN (...)
	indexSpecs := []IndexSpec{
		// composite index for program+opcode lookups
		{Name: "idx_ir_codes_program_opcode", Table: TableIrCodes, Columns: []string{"program_name", "opcode"}},
		// 为 ir_indices 表添加复合索引以优化常见查询
		{Name: "idx_ir_indices_program_value", Table: TableIrIndices, Columns: []string{"program_name", "value_id"}},
		{Name: "idx_ir_name_pool_program_name_name", Table: TableIrNamePool, Columns: []string{"program_name", "name"}},
	}

	for _, spec := range append(indexSpecs, irSearchIndexes()...) {
		if err := EnsureIndex(db, spec); err != nil {
			log.Warnf("failed to add index %s: %v", spec.Name, err)
		}
	}

	// Add UNIQUE constraint on (program_name, code_id) to prevent
	// duplicate instruction INSERTs from race conditions in the async
	// persist pipeline. This is a hard database invariant.
	ensureUniqueIrCodesProgramCodeIndex(db)
	// The ir_offsets upgrade reports failure instead of dropping the old
	// unique index and silently leaving the table unconstrained.
	offsetsErr := ensureUniqueIrOffsetsIndex(db)
	ensureIrConstIndexes(db)
	ensureIrMemIndexes(db)

	// Supported SQLite and PostgreSQL databases shed these redundant indexes
	// without rewriting rows. Other dialects keep their legacy indexes until a
	// dialect-specific drop path is available.
	pruneRedundantIRIndexes(db)

	return offsetsErr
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

// hasNamedIndex asks the dialect whether an index exists. db.New() clears a
// program_name row scope while keeping the current connection.
func hasNamedIndex(db *gorm.DB, table, index string) bool {
	if db == nil || db.Dialect() == nil {
		return false
	}
	return db.New().Dialect().HasIndex(table, index)
}

// namedIndexDefinition returns the stored CREATE INDEX text for dialects whose
// catalog is readable. SQLite keeps it in sqlite_master; PostgreSQL exposes it
// through pg_indexes; MySQL exposes column parts and functional-key
// expressions through information_schema.STATISTICS. DM has no portable
// equivalent, so callers fall back to HasIndex and leave an existing index
// untouched.
func namedIndexDefinition(db *gorm.DB, table, index string) (string, bool) {
	definition, found, _ := lookupNamedIndexDefinition(db, table, index)
	return definition, found
}

// errIndexDefinitionUnsupported marks dialects whose catalog cannot report an
// index definition here. It is distinct from a catalog read failure: callers
// may fall back to HasIndex only for this sentinel.
var errIndexDefinitionUnsupported = errors.New("index definition is not exposed by this dialect")

// lookupNamedIndexDefinition separates a confirmed absence (found=false,
// err=nil) from a catalog read failure (err!=nil). Callers must not treat a
// failed query as "the index does not exist": a restore or recreate decision
// based on an unknown state can overwrite data.
func lookupNamedIndexDefinition(db *gorm.DB, table, index string) (string, bool, error) {
	if db == nil || db.Dialect() == nil {
		return "", false, fmt.Errorf("read index %s: nil database", index)
	}
	if dialectOf(db) == sqlDialectMySQL {
		return lookupMySQLIndexDefinition(db, table, index)
	}
	var query string
	switch dialectOf(db) {
	case sqlDialectSQLite:
		query = `SELECT sql FROM sqlite_master WHERE type = 'index' AND tbl_name = ? AND name = ?`
	case sqlDialectPostgres:
		query = `SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND tablename::text = ? AND indexname::text = ?`
	default:
		return "", false, errIndexDefinitionUnsupported
	}
	var ddl string
	row := nativeQueryRowContext(db, nil, query, table, index)
	if row == nil {
		return "", false, fmt.Errorf("read index %s: no query handle", index)
	}
	err := row.Scan(&ddl)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read index %s: %w", index, err)
	}
	ddl = strings.TrimSpace(ddl)
	if ddl == "" {
		return "", false, nil
	}
	return ddl, true, nil
}

// mysqlIndexDefinition rebuilds one MySQL index from STATISTICS. EXPRESSION is
// empty for a plain column part; SUB_PART is the prefix length. An older MySQL
// without the EXPRESSION column returns an error here, and the caller keeps its
// previous HasIndex behavior instead of rewriting the index on every open.
func mysqlIndexDefinition(db *gorm.DB, table, index string) (string, bool) {
	definition, found, _ := lookupMySQLIndexDefinition(db, table, index)
	return definition, found
}

func lookupMySQLIndexDefinition(db *gorm.DB, table, index string) (string, bool, error) {
	rows, err := nativeQueryContextDB(db, nil,
		`SELECT COLUMN_NAME, EXPRESSION, SUB_PART FROM information_schema.STATISTICS
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = ?
		 ORDER BY SEQ_IN_INDEX`, table, index)
	if err != nil {
		return "", false, fmt.Errorf("read MySQL index %s: %w", index, err)
	}
	defer rows.Close()
	parts := make([]string, 0, 8)
	for rows.Next() {
		var column, expression sql.NullString
		var subPart sql.NullInt64
		if err := rows.Scan(&column, &expression, &subPart); err != nil {
			return "", false, fmt.Errorf("read MySQL index %s: %w", index, err)
		}
		part := column.String
		if expression.Valid && expression.String != "" {
			part = expression.String
		} else if subPart.Valid && subPart.Int64 > 0 {
			part += fmt.Sprintf("(%d)", subPart.Int64)
		}
		parts = append(parts, part)
	}
	if err := rows.Err(); err != nil {
		return "", false, fmt.Errorf("read MySQL index %s: %w", index, err)
	}
	if len(parts) == 0 {
		return "", false, nil
	}
	return strings.Join(parts, ","), true, nil
}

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

// ensureUniqueIrCodesProgramCodeIndex creates a UNIQUE INDEX on
// (program_name, code_id) for the ir_codes table.
//
// Duplicate rows from a legacy database are deliberately left in place: if
// they exist, CREATE UNIQUE INDEX fails and the error is logged. Deleting rows
// automatically would hide the write bug that produced them and discard data
// an operator may still need to inspect.
func ensureUniqueIrCodesProgramCodeIndex(db *gorm.DB) {
	if !db.HasTable(TableIrCodes) {
		return
	}

	indexName := "ux_ir_codes_program_code"
	existed := hasNamedIndex(db, TableIrCodes, indexName)
	spec := IndexSpec{
		Name:    indexName,
		Table:   TableIrCodes,
		Columns: []string{"program_name", "code_id"},
		Unique:  true,
	}
	if err := EnsureIndex(db, spec); err != nil {
		log.Errorf("[unique-constraint] failed to create UNIQUE INDEX %s: %v", indexName, err)
	} else if !existed {
		log.Infof("[unique-constraint] created UNIQUE INDEX %s on ir_codes (program_name, code_id)", indexName)
	}
}

// ensureUniqueIrOffsetsIndex creates a UNIQUE INDEX for ir_offsets that treats
// NULL variable names as empty strings. This prevents duplicate offset INSERTs.
//
// Upgrading a legacy index must never leave the table without a uniqueness
// guarantee. The function therefore probes for rows the new key would reject,
// merges them, and replaces the index in one step:
//
//   - SQLite and PostgreSQL run the merge and both DDL statements in one
//     transaction, so any failure rolls back rows and index together.
//   - MySQL performs DML and DDL separately because DDL implicitly commits.
//     When no duplicate rows exist, a single ALTER TABLE drops the legacy index
//     and adds the COALESCE index atomically. When duplicates exist, the kept
//     rows are copied into a shadow table that already carries the new index,
//     then RENAME TABLE swaps it in; the original table is dropped only after
//     the new index is verified, so a failure keeps the legacy index and every
//     original row in place.
//
// A database without the legacy index keeps its rows on failure: the create
// error is returned and nothing is deleted. DM keeps its dialect-specific
// path because its catalog cannot report an index definition here.
func ensureUniqueIrOffsetsIndex(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("ensure %s: nil database", irOffsetsUniqueIndex)
	}
	if !db.HasTable(TableIrOffsets) {
		return nil
	}

	spec := irOffsetsUniqueIndexSpec(db)
	ddl, known, lookupErr := lookupNamedIndexDefinition(db, TableIrOffsets, spec.Name)
	if lookupErr != nil && !errors.Is(lookupErr, errIndexDefinitionUnsupported) {
		// A failed catalog read is not evidence that the index is absent. Do not
		// fall through to CREATE INDEX: that can hide the real error and, on a
		// legacy database, take the wrong branch.
		return fmt.Errorf("ensure %s: read index definition: %w", spec.Name, lookupErr)
	}
	switch {
	case known && strings.Contains(strings.ToUpper(ddl), "COALESCE"):
		// Already upgraded. This also retries a backup cleanup deferred by an
		// interrupted MySQL swap.
		cleanupIrOffsetsUpgradeTables(db)
		return nil
	case known:
		return upgradeLegacyIrOffsetsIndex(db, spec)
	case errors.Is(lookupErr, errIndexDefinitionUnsupported):
		// DM does not expose a portable definition. Its installer owns the
		// index and has already validated it.
		if hasNamedIndex(db, TableIrOffsets, spec.Name) {
			return nil
		}
		if err := EnsureIndex(db, spec); err != nil {
			return fmt.Errorf("create %s: %w (existing rows are kept)", spec.Name, err)
		}
		return nil
	default:
		// The catalog was read successfully and confirmed the index is absent.
		if err := EnsureIndex(db, spec); err != nil {
			return fmt.Errorf("create %s: %w (existing rows are kept)", spec.Name, err)
		}
		return nil
	}
}

const (
	irOffsetsUniqueIndex   = "ux_ir_offsets_program_value_file_range"
	irOffsetsUpgradeStage  = "ir_offsets__coalesce_stage"
	irOffsetsUpgradeBackup = "ir_offsets__coalesce_backup"
)

// irOffsetsPublishedIndexCheck re-reads the index after RENAME publishes the
// new table. Tests replace it to simulate a catalog failure at that boundary;
// production code leaves it at lookupNamedIndexDefinition.
var irOffsetsPublishedIndexCheck = lookupNamedIndexDefinition

// irOffsetsUniqueIndexSpec is the single definition of the offsets uniqueness
// key. Any change here must also update the duplicate grouping below.
func irOffsetsUniqueIndexSpec(db *gorm.DB) IndexSpec {
	return IndexSpec{
		Name:        irOffsetsUniqueIndex,
		Table:       TableIrOffsets,
		Columns:     []string{"program_name", "value_id", "file_hash", "start_offset", "end_offset"},
		Expressions: []string{"COALESCE(" + QuoteIdent(db, "variable_name") + ", '')"},
		Unique:      true,
		// MySQL counts program_name and file_hash as VARCHAR(255); with the
		// COALESCE expression the full key would exceed the 3072-byte limit.
		Prefixes: map[string]int{"program_name": 191, "file_hash": 64},
	}
}

// upgradeLegacyIrOffsetsIndex replaces an index that omitted COALESCE. Only
// NULL or empty variable names can collide under the new key: the legacy index
// already rejected every other duplicate.
func upgradeLegacyIrOffsetsIndex(db *gorm.DB, spec IndexSpec) error {
	switch dialectOf(db) {
	case sqlDialectSQLite, sqlDialectPostgres:
		return upgradeIrOffsetsIndexInTransaction(db, spec)
	case sqlDialectMySQL:
		return upgradeMySQLIrOffsetsIndex(db, spec)
	default:
		return nil
	}
}

func upgradeIrOffsetsIndexInTransaction(db *gorm.DB, spec IndexSpec) error {
	var before, merged, after int64
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		if before, err = countIrOffsets(tx); err != nil {
			return err
		}
		if merged, err = mergeDuplicateIrOffsets(tx); err != nil {
			return err
		}
		if err := dropIndex(tx, TableIrOffsets, spec.Name); err != nil {
			return fmt.Errorf("drop legacy index: %w", err)
		}
		ddl, err := spec.BuildIndexDDL(tx)
		if err != nil {
			return err
		}
		if err := nativeExec(tx, ddl); err != nil {
			return fmt.Errorf("create COALESCE index: %w", err)
		}
		if after, err = countIrOffsets(tx); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("upgrade %s: %w (rolled back: legacy index and every row are kept)", spec.Name, err)
	}
	logIrOffsetsMerge(merged, before, after)
	return nil
}

// upgradeMySQLIrOffsetsIndex keeps the legacy index in place until the new one
// is proven usable. MySQL DDL implicitly commits, so this path must not depend
// on a transaction for rollback.
func upgradeMySQLIrOffsetsIndex(db *gorm.DB, spec IndexSpec) error {
	common, ok := db.CommonDB().(*sql.DB)
	if !ok || common == nil {
		return fmt.Errorf("upgrade %s: MySQL needs a *sql.DB handle", spec.Name)
	}
	ctx := context.Background()
	conn, err := common.Conn(ctx)
	if err != nil {
		return fmt.Errorf("upgrade %s: acquire connection: %w", spec.Name, err)
	}
	defer conn.Close()

	merged, err := countDuplicateIrOffsetsConn(ctx, conn, db)
	if err != nil {
		return fmt.Errorf("upgrade %s: probe duplicate rows: %w", spec.Name, err)
	}
	if merged > 0 {
		return shadowCopyMySQLIrOffsetsIndex(ctx, conn, db, spec, merged)
	}

	log.Infof("[unique-constraint] upgrading %s with one atomic ALTER TABLE", spec.Name)

	// No duplicate rows: one ALTER TABLE drops the old index and builds the new
	// one. MySQL applies it atomically, so a failure keeps the old index.
	ddl, err := spec.BuildMySQLReplaceIndexDDL(db, spec.Name)
	if err != nil {
		return fmt.Errorf("upgrade %s: render replacement: %w", spec.Name, err)
	}
	if _, err := conn.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("upgrade %s atomically: %w (legacy index and every row are kept)", spec.Name, err)
	}
	definition, found, lookupErr := lookupNamedIndexDefinition(db, TableIrOffsets, spec.Name)
	if lookupErr != nil {
		return fmt.Errorf("upgrade %s: replacement succeeded but the index could not be verified: %w (the ALTER TABLE is atomic; inspect the index before the next migration)", spec.Name, lookupErr)
	}
	if !found || !strings.Contains(strings.ToUpper(definition), "COALESCE") {
		return fmt.Errorf("upgrade %s: replacement did not produce a COALESCE index (definition %q)", spec.Name, definition)
	}
	return nil
}

// shadowCopyMySQLIrOffsetsIndex handles a legacy database that already holds
// NULL/empty-name duplicates. The original table is never modified: rows are
// copied into a shadow table that has the COALESCE index, verified, and then
// swapped in by one atomic RENAME TABLE. The original table is retained as a
// backup until the new index is re-read from the catalog.
func shadowCopyMySQLIrOffsetsIndex(ctx context.Context, conn *sql.Conn, db *gorm.DB, spec IndexSpec, probed int64) (err error) {
	table := QuoteIdent(db, TableIrOffsets)
	stage := QuoteIdent(db, irOffsetsUpgradeStage)
	backup := QuoteIdent(db, irOffsetsUpgradeBackup)

	tableExists := func(name string) (bool, error) {
		var n int64
		err := conn.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?",
			name).Scan(&n)
		return n > 0, err
	}
	for _, name := range []string{irOffsetsUpgradeStage, irOffsetsUpgradeBackup} {
		exists, err := tableExists(name)
		if err != nil {
			return fmt.Errorf("upgrade %s: inspect leftover tables: %w", spec.Name, err)
		}
		if exists {
			return fmt.Errorf("upgrade %s: leftover table %s must be inspected and dropped first", spec.Name, name)
		}
	}

	// CREATE TABLE ... LIKE copies indexes, not triggers or foreign keys. This
	// store creates neither, but refusing beats losing one silently.
	var dependent, triggers int64
	if err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM information_schema.REFERENTIAL_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = DATABASE() AND (TABLE_NAME = ? OR REFERENCED_TABLE_NAME = ?)",
		TableIrOffsets, TableIrOffsets).Scan(&dependent); err != nil {
		return fmt.Errorf("upgrade %s: inspect foreign keys: %w", spec.Name, err)
	}
	if err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = DATABASE() AND EVENT_OBJECT_TABLE = ?",
		TableIrOffsets).Scan(&triggers); err != nil {
		return fmt.Errorf("upgrade %s: inspect triggers: %w", spec.Name, err)
	}
	if dependent > 0 || triggers > 0 {
		return fmt.Errorf("upgrade %s: %s has %d foreign key(s) and %d trigger(s); the shadow copy cannot preserve them, so the index was left unchanged", spec.Name, TableIrOffsets, dependent, triggers)
	}

	if _, err := conn.ExecContext(ctx, "CREATE TABLE "+stage+" LIKE "+table); err != nil {
		return fmt.Errorf("upgrade %s: create shadow table: %w", spec.Name, err)
	}
	defer func() {
		if err != nil {
			// After a successful RENAME this name no longer exists and the drop is
			// a no-op; the backup is kept for the post-publish failure path.
			_, _ = conn.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+stage)
		}
	}()

	stageSpec := spec
	stageSpec.Table = irOffsetsUpgradeStage
	indexDDL, err := stageSpec.BuildMySQLReplaceIndexDDL(db, spec.Name)
	if err != nil {
		return fmt.Errorf("upgrade %s: render shadow index: %w", spec.Name, err)
	}
	if _, err := conn.ExecContext(ctx, indexDDL); err != nil {
		return fmt.Errorf("upgrade %s: build COALESCE index on shadow table: %w", spec.Name, err)
	}

	// Verify the shadow index before publishing it. After RENAME the table is
	// visible to writers, and a verification failure must not swap it back over
	// writes that may already have landed in the new table.
	stageDefinition, stageFound, verifyErr := lookupMySQLIndexDefinition(db, irOffsetsUpgradeStage, spec.Name)
	if verifyErr != nil {
		return fmt.Errorf("upgrade %s: verify the shadow index before publishing: %w (the original table is unchanged)", spec.Name, verifyErr)
	}
	if !stageFound || !strings.Contains(strings.ToUpper(stageDefinition), "COALESCE") {
		return fmt.Errorf("upgrade %s: shadow index is missing before publishing (definition %q); the original table is unchanged", spec.Name, stageDefinition)
	}

	// The copy runs under a write lock so rows inserted after CREATE TABLE LIKE
	// cannot be missed. The source is also locked under an alias because the
	// duplicate filter references it twice in one statement.
	if _, err := conn.ExecContext(ctx, "LOCK TABLES "+table+" WRITE, "+stage+" WRITE, "+table+" AS source READ"); err != nil {
		return fmt.Errorf("upgrade %s: lock tables: %w", spec.Name, err)
	}
	locked := true
	defer func() {
		if locked {
			_, _ = conn.ExecContext(context.Background(), "UNLOCK TABLES")
		}
	}()

	var before, currentMerged int64
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&before); err != nil {
		return fmt.Errorf("upgrade %s: count rows under lock: %w", spec.Name, err)
	}
	if currentMerged, err = countDuplicateIrOffsetsConn(ctx, conn, db); err != nil {
		return fmt.Errorf("upgrade %s: re-probe duplicates under lock: %w", spec.Name, err)
	}
	if currentMerged != probed {
		return fmt.Errorf("upgrade %s: duplicate rows changed from %d to %d while upgrading; retry the migration", spec.Name, probed, currentMerged)
	}

	var autoIncrement sql.NullInt64
	// MySQL 8 caches table statistics for information_schema. Without this
	// session switch the AUTO_INCREMENT read can return a stale value, and the
	// swap would rewind the counter below ids already used.
	_, _ = conn.ExecContext(ctx, "SET SESSION information_schema_stats_expiry = 0")
	if err := conn.QueryRowContext(ctx,
		"SELECT AUTO_INCREMENT FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?",
		TableIrOffsets).Scan(&autoIncrement); err != nil {
		return fmt.Errorf("upgrade %s: read auto_increment: %w", spec.Name, err)
	}

	// Keep the smallest id of each duplicated key. The rows differ only in that
	// id and in timestamps; every offset lookup returns all kept columns.
	copySQL := "INSERT INTO " + stage + " SELECT " + table + ".* FROM " + table +
		" WHERE " + table + ".id NOT IN (" +
		"SELECT id FROM (SELECT source.id AS id, ROW_NUMBER() OVER (PARTITION BY source.program_name, source.value_id, source.file_hash, source.start_offset, source.end_offset ORDER BY source.id) AS rn FROM " + table + " AS source WHERE source.variable_name IS NULL OR source.variable_name = '') AS ranked WHERE ranked.rn > 1)"
	if _, err := conn.ExecContext(ctx, copySQL); err != nil {
		return fmt.Errorf("upgrade %s: copy kept rows into shadow table: %w", spec.Name, err)
	}
	var staged int64
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+stage).Scan(&staged); err != nil {
		return fmt.Errorf("upgrade %s: count shadow rows: %w", spec.Name, err)
	}
	if expected := before - currentMerged; staged != expected {
		return fmt.Errorf("upgrade %s: shadow table holds %d rows, expected %d", spec.Name, staged, expected)
	}
	if autoIncrement.Valid && autoIncrement.Int64 > 0 {
		log.Infof("[unique-constraint] preserving %s auto_increment=%d across the swap", TableIrOffsets, autoIncrement.Int64)
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s AUTO_INCREMENT = %d", stage, autoIncrement.Int64)); err != nil {
			return fmt.Errorf("upgrade %s: preserve auto_increment: %w", spec.Name, err)
		}
	} else {
		log.Infof("[unique-constraint] %s reports no auto_increment (%v) during the swap", TableIrOffsets, autoIncrement)
	}

	if _, err := conn.ExecContext(ctx, "RENAME TABLE "+table+" TO "+backup+", "+stage+" TO "+table); err != nil {
		return fmt.Errorf("upgrade %s: swap shadow table: %w (original table and legacy index are kept)", spec.Name, err)
	}
	if _, err := conn.ExecContext(ctx, "UNLOCK TABLES"); err != nil {
		return fmt.Errorf("upgrade %s: unlock after swap: %w", spec.Name, err)
	}
	locked = false
	logIrOffsetsMerge(currentMerged, before, before-currentMerged)

	// The new table is live: writers can insert before this read finishes. A
	// catalog error here says the state is unverified, not that the migration
	// failed. Never restore the old table or drop the new one; keep the backup
	// and report the uncertain state so an operator can inspect it.
	definition, found, verifyErr := irOffsetsPublishedIndexCheck(db, TableIrOffsets, spec.Name)
	if verifyErr != nil {
		return fmt.Errorf("upgrade %s: the new table is live but the index could not be re-read: %w (backup %s is kept; verify the index before dropping it)", spec.Name, verifyErr, irOffsetsUpgradeBackup)
	}
	if !found || !strings.Contains(strings.ToUpper(definition), "COALESCE") {
		return fmt.Errorf("upgrade %s: the new table is live but the catalog does not report the COALESCE index (definition %q); backup %s is kept and the migration status is uncertain", spec.Name, definition, irOffsetsUpgradeBackup)
	}

	if _, err := conn.ExecContext(ctx, "DROP TABLE "+backup); err != nil {
		// The migration succeeded. Keeping the backup is safer than failing the
		// open; the next run retries the cleanup.
		log.Warnf("keep %s as a backup after a successful upgrade: %v", irOffsetsUpgradeBackup, err)
	}
	logIrOffsetsMerge(currentMerged, before, before-currentMerged)
	return nil
}

// cleanupIrOffsetsUpgradeTables removes scratch tables left by an interrupted
// MySQL upgrade. It runs only when the COALESCE index is already present, so a
// pending upgrade can never lose its source rows to it.
func cleanupIrOffsetsUpgradeTables(db *gorm.DB) {
	if dialectOf(db) != sqlDialectMySQL {
		return
	}
	for _, name := range []string{irOffsetsUpgradeStage, irOffsetsUpgradeBackup} {
		var exists int64
		row := nativeQueryRowContext(db, nil,
			"SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?", name)
		if row == nil || row.Scan(&exists) != nil || exists == 0 {
			continue
		}
		if err := nativeExec(db, "DROP TABLE "+QuoteIdent(db, name)); err != nil {
			log.Warnf("drop leftover upgrade table %s: %v", name, err)
		}
	}
}

func countIrOffsets(db *gorm.DB) (int64, error) {
	row := nativeQueryRowContext(db, nil, "SELECT COUNT(*) FROM "+QuoteIdent(db, TableIrOffsets))
	if row == nil {
		return 0, fmt.Errorf("count %s: no database handle", TableIrOffsets)
	}
	var n int64
	return n, row.Scan(&n)
}

const irOffsetsDuplicateGroupBy = "program_name, value_id, file_hash, start_offset, end_offset"

// countDuplicateIrOffsets reports how many rows the COALESCE uniqueness key
// would reject. Only NULL and empty variable names can collide: the legacy
// unique index already rejected every other duplication.
func countDuplicateIrOffsets(db *gorm.DB) (int64, error) {
	table := QuoteIdent(db, TableIrOffsets)
	query := "SELECT COALESCE(SUM(n - 1), 0) FROM (SELECT COUNT(*) AS n FROM " + table +
		" WHERE variable_name IS NULL OR variable_name = '' GROUP BY " + irOffsetsDuplicateGroupBy +
		" HAVING COUNT(*) > 1) AS duplicate_groups"
	row := nativeQueryRowContext(db, nil, query)
	if row == nil {
		return 0, fmt.Errorf("count duplicate %s rows: no database handle", TableIrOffsets)
	}
	var n int64
	return n, row.Scan(&n)
}

func countDuplicateIrOffsetsConn(ctx context.Context, conn *sql.Conn, db *gorm.DB) (int64, error) {
	table := QuoteIdent(db, TableIrOffsets)
	query := "SELECT COALESCE(SUM(n - 1), 0) FROM (SELECT COUNT(*) AS n FROM " + table +
		" WHERE variable_name IS NULL OR variable_name = '' GROUP BY " + irOffsetsDuplicateGroupBy +
		" HAVING COUNT(*) > 1) AS duplicate_groups"
	var n int64
	return n, conn.QueryRowContext(ctx, query).Scan(&n)
}

// mergeDuplicateIrOffsets deletes every row except the smallest id of each
// COALESCE-equal key group and returns the number of removed rows. It is only
// called inside a transaction that also replaces the index.
func mergeDuplicateIrOffsets(db *gorm.DB) (int64, error) {
	merged, err := countDuplicateIrOffsets(db)
	if err != nil || merged == 0 {
		return merged, err
	}
	table := QuoteIdent(db, TableIrOffsets)
	query := "DELETE FROM " + table + " WHERE (variable_name IS NULL OR variable_name = '')" +
		" AND id NOT IN (SELECT keep_id FROM (SELECT MIN(id) AS keep_id FROM " + table +
		" WHERE variable_name IS NULL OR variable_name = '' GROUP BY " + irOffsetsDuplicateGroupBy +
		") AS keepers)"
	if err := nativeExec(db, query); err != nil {
		return 0, fmt.Errorf("merge duplicate rows: %w", err)
	}
	return merged, nil
}

func logIrOffsetsMerge(merged, before, after int64) {
	if merged <= 0 {
		return
	}
	log.Warnf("[unique-constraint] merged %d duplicate %s rows (kept the smallest id per COALESCE key); rows %d -> %d",
		merged, TableIrOffsets, before, after)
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
	{TableIrOffsets, "idx_ir_offsets_program_name"},       // ux_ir_offsets_program_value_file_range prefix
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
	dialect := db.Dialect().GetName()
	if dialect != "sqlite3" && dialect != "sqlite" && dialect != "postgres" && dialect != "postgresql" {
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

// patchIrTypeIndexes installs the UNIQUE key the type writes conflict on.
func patchIrTypeIndexes(db *gorm.DB) error {
	if db == nil || db.Dialect() == nil {
		return nil
	}
	if damenggorm.IsDM(db) {
		// installDMIRIndexes creates this key for the DM dialect.
		return nil
	}
	if err := ensureIrTypeIndexes(db); err != nil {
		return fmt.Errorf("%w: %w", schema.ErrRequiredSchemaPatch, err)
	}
	return nil
}
