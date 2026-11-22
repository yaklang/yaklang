package ssadb

import (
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
	schema.RegisterDatabasePatch(schema.KEY_SCHEMA_SSA_DATABASE, patchIrCodeIndex)
	schema.RegisterDatabasePatch(schema.KEY_SCHEMA_SSA_DATABASE, patchIrTypeIndexes)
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
		err := db.Exec("ALTER TABLE " + TableIrSources + " MODIFY COLUMN quoted_code LONGTEXT").Error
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

// doSSAPatch 添加数据库索引以优化查询性能
func patchIrCodeIndex(db *gorm.DB) {
	if damenggorm.IsDM(db) {
		if err := installDMIRIndexes(db); err != nil {
			db.AddError(err)
		}
		return
	}
	if !db.HasTable(TableIrCodes) {
		return
	}
	// The IR uniqueness invariants live in the same patch: a database that
	// needs one of them repaired needs both.
	ensureUniqueIrOffsetsIndex(db)
	// A fresh process must know name->id before it reads any IR row, or the
	// read falls back to the name hash.
	LoadProgramIDs(db)

	// 为 ir_codes 表添加复合索引 (program_name, code_id)
	// 这是最常见的查询模式: WHERE program_name = ? AND code_id IN (...)
	indexQueries := []struct {
		name  string
		query string
	}{
		{
			"idx_ir_codes_program_opcode",
			// composite index for program+opcode lookups
			`CREATE INDEX IF NOT EXISTS "idx_ir_codes_program_opcode" ON "` + TableIrCodes + `" ("program_name", "opcode");`,
		},
		// idx_ir_indices_program_value is intentionally not created:
		// ux_ir_indices_relationship starts with (program_name, value_id), and
		// SQLite uses that prefix for the same seek. The plain index was 57MB
		// on core, 84MB on flink and 387MB on the yaklang project, and every
		// database paid its write cost. redundantIRIndexes drops it from
		// databases an older binary created.
		{
			"idx_ir_name_pool_program_name_name",
			`CREATE INDEX IF NOT EXISTS "idx_ir_name_pool_program_name_name" ON "` + TableIrNamePool + `" ("program_name", "name");`,
		},
		{
			// Rebuilding a released value resolves its range through the source
			// hash. Without this index every miss scans ir_sources, whose rows
			// hold the file text: a batch that reloads many values spent more
			// than half its CPU inside sqlite3 for that one query.
			"idx_ir_sources_source_code_hash",
			`CREATE INDEX IF NOT EXISTS "idx_ir_sources_source_code_hash" ON "` + TableIrSources + `" ("source_code_hash");`,
		},
	}

	for _, idx := range indexQueries {
		if err := db.Exec(idx.query).Error; err != nil {
			log.Warnf("failed to add index %s: %v", idx.name, err)
		}
	}

	// Add UNIQUE constraint on (program_name, code_id) to prevent
	// duplicate instruction INSERTs from race conditions in the async
	// persist pipeline. This is a hard database invariant.
	ensureUniqueIrCodesProgramCodeIndex(db)
	ensureUniqueIrOffsetsIndex(db)
	ensureUniqueIrIndexRelationship(db)
	ensureIrConstIndexes(db)

	// Supported SQLite and PostgreSQL databases shed these redundant indexes
	// without rewriting rows. Other dialects keep their legacy indexes until a
	// dialect-specific drop path is available.
	pruneRedundantIRIndexes(db)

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

// deleteDuplicateIrCodes removes every row except the oldest (MIN id) per
// (program_name, code_id) using a single window query, and returns the number
// of removed rows. The oldest row is exactly what normal single-read paths
// return, so existing databases keep behaving identically after the cleanup.
func deleteDuplicateIrCodes(db *gorm.DB) (int64, error) {
	res := db.Exec(`DELETE FROM ` + TableIrCodes + ` WHERE id IN (
		SELECT id FROM (
			SELECT id, ROW_NUMBER() OVER (PARTITION BY program_name, code_id ORDER BY id) AS rn
			FROM ` + TableIrCodes + `
		) WHERE rn > 1
	)`)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// deleteDuplicateIrOffsets removes every row except the oldest (MIN id) per
// composite key using a single window query, and returns the number of
// removed rows.
func deleteDuplicateIrOffsets(db *gorm.DB) (int64, error) {
	res := db.Exec(`DELETE FROM ` + TableIrOffsets + ` WHERE id IN (
		SELECT id FROM (
			SELECT id, ROW_NUMBER() OVER (
				PARTITION BY program_id, value_id, offset_key
				ORDER BY id
			) AS rn
			FROM ` + TableIrOffsets + `
		) WHERE rn > 1
	)`)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// ensureUniqueIrCodesProgramCodeIndex creates a UNIQUE INDEX on
// (program_name, code_id) for the ir_codes table. If duplicate rows already
// exist, the extras are removed (keeping MIN(id)) before the index is
// created, so legacy databases upgrade cleanly.
func ensureUniqueIrCodesProgramCodeIndex(db *gorm.DB) {
	if !db.HasTable(TableIrCodes) {
		return
	}

	indexName := "ux_ir_codes_program_code"

	// Check if the unique index already exists
	var exists int64
	db.Raw(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND tbl_name='ir_codes' AND name=?`, indexName).Row().Scan(&exists)
	if exists > 0 {
		return // already created
	}

	// Legacy async-persist runs can leave duplicate rows. Remove every row
	// except the oldest (MIN id) per (program_name, code_id) in one window
	// query, so the unique index can be created. This runs only once: after
	// the index exists the function returns at the top.
	removed, err := deleteDuplicateIrCodes(db)
	if err != nil {
		log.Warnf("[unique-constraint] failed to remove duplicate ir_codes rows: %v", err)
		return
	}
	if removed > 0 {
		log.Infof("[unique-constraint] removed %d duplicate ir_codes rows (kept MIN(id) per (program_name, code_id))", removed)
	}

	// No duplicates — safe to create the UNIQUE INDEX
	query := `CREATE UNIQUE INDEX IF NOT EXISTS "ux_ir_codes_program_code" ON "` + TableIrCodes + `" ("program_name", "code_id");`
	if err := db.Exec(query).Error; err != nil {
		log.Errorf("[unique-constraint] failed to create UNIQUE INDEX %s: %v", indexName, err)
	} else {
		log.Infof("[unique-constraint] created UNIQUE INDEX %s on ir_codes (program_name, code_id)", indexName)
	}
}

// ensureUniqueIrOffsetsIndex creates a UNIQUE INDEX for ir_offsets that treats
// NULL variable names as empty strings. This prevents duplicate offset INSERTs.
//
// If an older non-COALESCE index with the same name exists, it is dropped and
// recreated with COALESCE. If duplicate rows exist, the extras are removed
// (keeping MIN(id)) before the index is created.
// backfillIrOffsetKeys fills the key for rows a caller wrote around the saver.
// SQLite treats NULL keys as distinct, so without this a legacy row would stay
// outside the uniqueness invariant.
func backfillIrOffsetKeys(db *gorm.DB) {
	if db == nil || !db.HasTable(TableIrOffsets) {
		return
	}
	for round := 0; round < 64; round++ {
		var rows []*IrOffset
		if err := db.Model(&IrOffset{}).Where("offset_key IS NULL").Limit(2000).Find(&rows).Error; err != nil {
			log.Warnf("[unique-constraint] backfill offsets key: %v", err)
			return
		}
		if len(rows) == 0 {
			return
		}
		updated := 0
		for _, row := range rows {
			row.ensureOffsetKey()
			if err := db.Model(row).UpdateColumn("offset_key", row.OffsetKey).Error; err != nil {
				log.Warnf("[unique-constraint] backfill offsets key row %d: %v", row.ID, err)
				return
			}
			updated++
		}
		if updated == 0 {
			return
		}
	}
}

func ensureUniqueIrOffsetsIndex(db *gorm.DB) {
	if !db.HasTable(TableIrOffsets) {
		return
	}
	indexName := irOffsetKeyIndex
	// The six-column expression index is superseded; drop it so a database an
	// older binary created does not pay for both.
	if err := db.Exec(`DROP INDEX IF EXISTS "ux_ir_offsets_program_value_file_range"`).Error; err != nil {
		log.Warnf("[unique-constraint] failed to drop legacy offsets index: %v", err)
	}
	// Key first: the dedup below partitions by it, and a row written around
	// the saver has no key yet.
	backfillIrOffsetKeys(db)
	removed, err := deleteDuplicateIrOffsets(db)
	if err != nil {
		log.Warnf("[unique-constraint] failed to remove duplicate ir_offsets rows: %v", err)
		return
	}
	if removed > 0 {
		log.Infof("[unique-constraint] removed %d duplicate ir_offsets rows (kept MIN(id) per offset key)", removed)
	}
	query := `CREATE UNIQUE INDEX IF NOT EXISTS "` + indexName + `" ON "` + TableIrOffsets + `" ("program_id", "value_id", "offset_key");`
	if err := db.Exec(query).Error; err != nil {
		log.Errorf("[unique-constraint] failed to create UNIQUE INDEX %s: %v", indexName, err)
	} else {
		log.Infof("[unique-constraint] created UNIQUE INDEX %s on ir_offsets (program_id, value_id, offset_key)", indexName)
	}
}

// ensureUniqueIrIndexRelationship adds the invariant that one index
// relationship row exists per (program, value, name, owner, scope, version).
//
// The in-memory indexSaved map used to enforce this as the only authority, so
// a 3.3M-line compile held ~1.6GB of relationship keys for its whole lifetime.
// The database can enforce the same equality, and the saver then only needs a
// batch-local dedup filter. COALESCE turns nullable id columns into a sentinel
// (-1) that no real id takes, because SQLite treats NULLs as distinct in a
// UNIQUE index.
func ensureUniqueIrIndexRelationship(db *gorm.DB) {
	if !isSQLiteDB(db) || !db.HasTable(TableIrIndices) {
		return
	}
	const indexName = "ux_ir_indices_relationship"
	var exists int64
	db.Raw(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, indexName).Row().Scan(&exists)
	if exists > 0 {
		return
	}
	// Databases written before the unique index may carry duplicates. Keep
	// the oldest row per key so query results do not change after the upgrade.
	res := db.Exec(`DELETE FROM ` + TableIrIndices + ` WHERE id IN (
		SELECT id FROM (
			SELECT id, ROW_NUMBER() OVER (
				PARTITION BY program_name, value_id, COALESCE(variable_id,-1), COALESCE(class_id,-1),
					COALESCE(field_id,-1), COALESCE(owner_value_id,-1), COALESCE(scope_name,''), version_id
				ORDER BY id
			) AS rn
			FROM ` + TableIrIndices + `
		) WHERE rn > 1
	)`)
	if res.Error != nil {
		log.Warnf("[unique-constraint] failed to remove duplicate ir_indices rows: %v", res.Error)
		return
	}
	if res.RowsAffected > 0 {
		log.Infof("[unique-constraint] removed %d duplicate ir_indices rows", res.RowsAffected)
	}
	ddl := `CREATE UNIQUE INDEX IF NOT EXISTS "` + indexName + `" ON "` + TableIrIndices +
		`" (program_name, value_id, COALESCE(variable_id,-1), COALESCE(class_id,-1), ` +
		`COALESCE(field_id,-1), COALESCE(owner_value_id,-1), COALESCE(scope_name,''), version_id)`
	if err := db.Exec(ddl).Error; err != nil {
		log.Errorf("[unique-constraint] failed to create %s: %v", indexName, err)
	}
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
		return
	}
	// The program is gone for good here (error cleanup, explicit delete), so
	// the pages of its IR rows will never be reused. Reclaim them instead of
	// leaving a multi-gigabyte empty tail in the file.
	if err := shrinkAfterProgramDelete(db); err != nil {
		log.Warnf("shrink ssadb after deleting program %q: %v", program, err)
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
		deleteProgramRows(db, TableIrIndices, "program_name = ?", program),
		deleteProgramRows(db, TableIrNamePool, "program_name = ?", program),
		deleteProgramRows(db, TableIrSources, "program_name = ?", program),
		deleteProgramRows(db, TableIrSources, "folder_path = ? AND file_name = ?", "/", program),
		deleteProgramRows(db, TableIrTypes, "program_name = ?", program),
		deleteProgramRows(db, TableIrOffsets, "program_id = ?", ResolveProgramID(db, program)),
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
	// An optional table is one an older schema does not have (ir_consts_v1 in
	// a database written by the const-pool build). Deleting from it anyway
	// works — the error is swallowed — but gorm logs the failed statement, so a
	// normal recompile prints "no such table: ir_consts_v1" as if it broke.
	// Probe the schema first and skip the statement.
	if isSQLiteDB(db) && !sqliteTableExists(db, table) {
		return nil
	}
	err := deleteProgramRows(db, table, condition, args...)
	if err != nil && isMissingTableError(err) {
		return nil
	}
	return err
}

// sqliteTableExists reports whether the schema has the named table. sqlite_master
// is tiny and cannot fail, so this is cheaper than a failed DELETE.
func sqliteTableExists(db *gorm.DB, table string) bool {
	if db == nil || table == "" {
		return false
	}
	if db.DB() == nil {
		return true
	}
	var n int64
	// gorm's Scan needs a slice or struct; a plain QueryRow keeps this to one
	// statement on the pool.
	if err := db.DB().QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n); err != nil {
		return true // unknown: keep the original behaviour
	}
	return n > 0
}

// isMissingTableError reports the stable "this schema has no such table" case.
// It is not transient, so a retry loop must not spend its backoff on it.
func isMissingTableError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no such table")
}

func deleteProgramRows(db *gorm.DB, table, condition string, args ...any) error {
	// Bounded batches keep the write lock short and let the WAL checkpoint
	// between batches. See program_delete_bounded.go for the evidence.
	return retryProgramDelete(table, func() error {
		return deleteRowsBounded(db, table, condition, args...)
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
	{TableIrCodes, "idx_ir_codes_program_name"},                // ux_ir_codes_program_code is (program_name, code_id)
	{TableIrCodes, "idx_ir_codes_code_id"},                     // every lookup also binds program_name
	{TableIrCodes, "idx_ircode_program_opcode"},                // idx_ir_codes_program_opcode is (program_name, opcode)
	{TableIrCodes, "idx_ir_codes_version"},                     // version lives on ir_programs
	{TableIrCodes, "idx_ir_codes_program_compile_hash"},        // never a predicate
	{TableIrCodes, "idx_ir_codes_const_type"},                  // const lookups use idx_ir_codes_const_lookup
	{TableIrOffsets, "idx_ir_offsets_program_name"},            // irOffsetKeyIndex prefix
	{TableIrOffsets, "ux_ir_offsets_program_value_file_range"}, // replaced by (program_name, offset_key)
	{TableIrOffsets, "idx_ir_offsets_value_id"},                // the same UNIQUE index covers (program_name, value_id)
	{TableIrOffsets, "idx_ir_offsets_start_offset"},            // never a predicate
	{TableIrIndices, "idx_ir_indices_v1_program_name"},         // ux_ir_indices_relationship is (program_name, value_id, ...)
	{TableIrIndices, "idx_ir_indices_program_value"},           // same prefix; the planner seeks ux_ir_indices_relationship
	{TableIrIndices, "idx_ir_indices_v1_value_id"},             // the composite covers it
	{TableIrIndices, "idx_ir_indices_v1_owner_value_id"},       // never a predicate
	{TableIrIndices, "idx_ir_indices_v1_version_id"},           // read, never filtered
	{TableIrNamePool, "idx_ir_name_pool_v1_program_name"},      // idx_ir_name_pool_program_name_name prefix
	{TableIrNamePool, "idx_ir_name_pool_v1_name"},              // name lookups bind program_name too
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
	// applyMatchCondition builds an OR over variable_id/class_id/field_id,
	// but yieldFromIrIndex always adds program_name, so the planner uses
	// idx_ir_indices_program_value for every production query.
	{TableIrIndices, "idx_ir_indices_v1_variable_id"},
	{TableIrIndices, "idx_ir_indices_v1_class_id"},
	{TableIrIndices, "idx_ir_indices_v1_field_id"},
	// offsetVariableQuery adds a unary "+" to variable_name on purpose: the
	// index makes SQLite pick a scan of every instruction named "this"
	// (about 40ms per lookup instead of 20us through the value prefix).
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
		if err := db.Exec(`DROP INDEX IF EXISTS ` + quoteSQLIdent(redundant.index)).Error; err != nil {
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
func patchIrTypeIndexes(db *gorm.DB) {
	if db == nil || db.Dialect() == nil {
		return
	}
	if damenggorm.IsDM(db) {
		// installDMIRIndexes creates this key for the DM dialect.
		return
	}
	if err := ensureIrTypeIndexes(db); err != nil {
		log.Warnf("[ir-type] index patch: %v", err)
	}
}
