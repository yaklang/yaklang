package ssadb

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils/damenggorm"
)

// irTypeUniqueIndex is the conflict target every type write upserts on. It is
// UNIQUE, so a replayed flush cannot store one type id twice.
//
// The name is table-specific on purpose. SQLite index names are unique for the
// whole database, not per table: a database upgraded from the pre-v2 schema
// still carries "ux_ir_types_program_type" on the legacy ir_types table, so
// asking for that name on ir_types_v2 fails with
// "index ux_ir_types_program_type already exists" and leaves the new table
// without the constraint the upsert needs.
const irTypeUniqueIndex = "ux_ir_types_v2_program_type"

// irTypeLegacyUniqueIndex is the same key under its pre-v2 name. A database
// that already has it on ir_types_v2 satisfies the conflict target; the
// catalog checks below prove that by columns, not by index name.
const irTypeLegacyUniqueIndex = "ux_ir_types_program_type"

// irTypeIndexCreateHook lets tests fail the CREATE INDEX step. It is nil in
// production.
var irTypeIndexCreateHook func() error

// ErrIrTypeUniqueKeyManualMigration marks a MySQL store whose ir_types_v2 rows
// still contain duplicate (program_name, type_id) keys. MySQL commits CREATE
// INDEX implicitly, so the rows are not deduplicated automatically: the
// operator must resolve the duplicates first. An error wrapping this sentinel
// guarantees that no row and no index was removed.
var ErrIrTypeUniqueKeyManualMigration = errors.New("manual migration required for the ir_types_v2 unique key (program_name, type_id)")

// ensureIrTypeIndexes installs the type conflict target on a bare schema.
func ensureIrTypeIndexes(db *gorm.DB) error {
	_, err := ensureIrTypeIndexesMerged(db)
	return err
}

// EnsureIrTypeIndexesForTest installs the unique key on a bare test database
// that migrated the model directly.
func EnsureIrTypeIndexesForTest(db *gorm.DB) error {
	return ensureIrTypeIndexes(db)
}

// ensureIrTypeIndexesMerged makes sure TableIrTypes carries a usable unique key
// on (program_name, type_id). It reports how many duplicate rows it merged;
// MySQL never merges, so it always reports 0 there.
//
// Existence is judged from the catalog of the target table, not from an index
// name: an index with the expected name can belong to the legacy ir_types table
// (SQLite names are database-wide) or can be non-unique. Either case leaves the
// upsert without a conflict target.
func ensureIrTypeIndexesMerged(db *gorm.DB) (int64, error) {
	if db == nil || db.Dialect() == nil {
		return 0, fmt.Errorf("ensure unique key %s(program_name, type_id): no dialect", TableIrTypes)
	}
	if damenggorm.IsDM(db) {
		// installDMIRIndexes owns the DM key.
		return 0, nil
	}
	if !db.HasTable(TableIrTypes) {
		return 0, fmt.Errorf("ensure unique key %s(program_name, type_id): table is missing", TableIrTypes)
	}
	name, err := irTypeConflictIndexName(db)
	if err != nil {
		return 0, fmt.Errorf("ensure unique key %s(program_name, type_id): read index catalog: %w", TableIrTypes, err)
	}
	if name != "" {
		return 0, nil
	}
	merged, err := installIrTypeConflictTarget(db)
	if err != nil {
		return merged, fmt.Errorf("ensure unique key %s(program_name, type_id): %w", TableIrTypes, err)
	}
	return merged, nil
}

// installIrTypeConflictTarget adds the missing unique key. SQLite and
// PostgreSQL do the merge and the CREATE INDEX in one transaction, so a failed
// index creation restores every merged row. MySQL commits DDL implicitly, so it
// never deletes anything: see installMySQLIrTypeConflictTarget.
func installIrTypeConflictTarget(db *gorm.DB) (int64, error) {
	if dialectOf(db) == sqlDialectMySQL {
		return installMySQLIrTypeConflictTarget(db)
	}
	var merged int64
	err := db.Transaction(func(tx *gorm.DB) error {
		// Another opener may have installed the key between the caller's check
		// and this transaction. Re-check under the transaction before deleting
		// anything.
		name, err := irTypeConflictIndexName(tx)
		if err != nil {
			return fmt.Errorf("read index catalog: %w", err)
		}
		if name != "" {
			return nil
		}
		if hasNamedIndex(tx, TableIrTypes, irTypeUniqueIndex) {
			// The name is taken on this table but the key does not qualify
			// (non-unique, partial, extra columns). CREATE INDEX IF NOT EXISTS
			// would silently keep it.
			if err := dropIrTypeIndex(tx); err != nil {
				return fmt.Errorf("drop unqualified index %s: %w", irTypeUniqueIndex, err)
			}
		}
		merged, err = mergeDuplicateIrTypeRows(tx)
		if err != nil {
			return fmt.Errorf("merge duplicate rows: %w", err)
		}
		if irTypeIndexCreateHook != nil {
			if err := irTypeIndexCreateHook(); err != nil {
				return err
			}
		}
		if err := createIrTypeUniqueIndex(tx); err != nil {
			return err
		}
		name, err = irTypeConflictIndexName(tx)
		if err != nil {
			return fmt.Errorf("re-read index catalog: %w", err)
		}
		if name == "" {
			return fmt.Errorf("index %s is absent after CREATE INDEX", irTypeUniqueIndex)
		}
		return nil
	})
	if err != nil {
		// Another process may have installed the key between our catalog read
		// and CREATE INDEX. Trust the committed catalog, not the statement.
		if name, checkErr := irTypeConflictIndexName(db); checkErr == nil && name != "" {
			return merged, nil
		}
		return merged, err
	}
	logIrTypeIndexMerge(merged)
	return merged, nil
}

func installMySQLIrTypeConflictTarget(db *gorm.DB) (int64, error) {
	// MySQL 8.4 implicitly commits CREATE INDEX, DROP INDEX and ALTER TABLE
	// (manual 15.3.3), so a merge that is committed before the key is built
	// cannot be undone when the build fails. This path therefore changes no
	// row and no old index: it only adds the unique key. Rows that are not
	// unique yet stay exactly as they are and the open fails with a
	// manual-migration error; a same-named index that is not usable is kept
	// and the key is added under another name.
	if name, err := irTypeConflictIndexName(db); err != nil {
		return 0, fmt.Errorf("read index catalog: %w", err)
	} else if name != "" {
		// Another opener installed the key after the caller's check.
		return 0, nil
	}
	if irTypeIndexCreateHook != nil {
		if err := irTypeIndexCreateHook(); err != nil {
			return 0, mysqlIrTypeBuildError(db, fmt.Errorf("index build failed: %w", err))
		}
	}
	indexName, err := mysqlIrTypeCreateIndexName(db)
	if err != nil {
		return 0, err
	}
	if err := createIrTypeUniqueIndexNamed(db, indexName); err != nil {
		if name, checkErr := irTypeConflictIndexName(db); checkErr == nil && name != "" {
			// A concurrent opener won the race between our catalog read and
			// CREATE INDEX. The statement did not remove anything.
			return 0, nil
		}
		return 0, mysqlIrTypeBuildError(db, err)
	}
	name, err := irTypeConflictIndexName(db)
	if err != nil {
		return 0, fmt.Errorf("index %s was created but the unique key could not be re-read: %v; migration status is uncertain, every row and the legacy index are preserved", indexName, err)
	}
	if name == "" {
		return 0, fmt.Errorf("index %s is absent after CREATE INDEX; migration status is uncertain, every row and the legacy index are preserved", indexName)
	}
	return 0, nil
}

// mysqlIrTypeCreateIndexName picks a name for the new key without touching the
// index that may already own the canonical name. MySQL index names are scoped
// to the table, and an older build may have left a non-unique index under
// irTypeUniqueIndex; legacy readers can still use it, so it is kept and the key
// is added under a deterministic suffix.
func mysqlIrTypeCreateIndexName(db *gorm.DB) (string, error) {
	for i := 1; i <= 8; i++ {
		candidate := irTypeUniqueIndex
		if i > 1 {
			candidate = fmt.Sprintf("%s_%d", irTypeUniqueIndex, i)
		}
		if !hasNamedIndex(db, TableIrTypes, candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: every candidate index name on %s is taken", ErrIrTypeUniqueKeyManualMigration, TableIrTypes)
}

// mysqlIrTypeBuildError reports a failed ADD without claiming that any data
// changed. Duplicate counts are read best-effort: when they are zero, the same
// error is a transient build failure that a retry can clear; when they are not,
// the operator has to decide which type body to keep.
func mysqlIrTypeBuildError(db *gorm.DB, cause error) error {
	groups, redundant, statErr := mysqlIrTypeDuplicateStats(db)
	if statErr != nil {
		return fmt.Errorf("create the unique key on %s (program_name, type_id) failed: %w; no row and no index was removed (duplicate count unavailable: %v)", TableIrTypes, cause, statErr)
	}
	if redundant == 0 {
		return fmt.Errorf("create the unique key on %s (program_name, type_id) failed: %w; no row and no index was removed", TableIrTypes, cause)
	}
	return fmt.Errorf("%w: duplicate_groups=%d redundant_rows=%d on %s: %w; no row and no index was removed",
		ErrIrTypeUniqueKeyManualMigration, groups, redundant, TableIrTypes, cause)
}

func mysqlIrTypeDuplicateStats(db *gorm.DB) (groups, redundant int64, err error) {
	row := nativeQueryRowContext(db, nil,
		`SELECT COUNT(*), COALESCE(SUM(c - 1), 0) FROM (SELECT COUNT(*) AS c FROM `+QuoteIdent(db, TableIrTypes)+
			` GROUP BY program_name, type_id HAVING COUNT(*) > 1) dup`)
	if row == nil {
		return 0, 0, sql.ErrConnDone
	}
	if err := row.Scan(&groups, &redundant); err != nil {
		return 0, 0, err
	}
	return groups, redundant, nil
}

func logIrTypeIndexMerge(merged int64) {
	if merged > 0 {
		log.Warnf("[ir-type] merged %d duplicate rows in %s before adding the unique key (program_name, type_id) kept the newest row of each group", merged, TableIrTypes)
	}
}

// mergeDuplicateIrTypeRows deletes every row except the newest one (MAX(id))
// for duplicated (program_name, type_id) keys. The newest row is the last body
// a flush wrote; before the unique key existed, repeated flushes appended a new
// row instead of updating the existing one.
//
// The caller must run this inside a transaction together with CREATE INDEX, as
// SQLite and PostgreSQL do. MySQL never calls it: its DDL commits implicitly,
// so a failed index build would leave the deleted rows deleted.
func mergeDuplicateIrTypeRows(db *gorm.DB) (int64, error) {
	table := QuoteIdent(db, TableIrTypes)
	row := nativeQueryRowContext(db, nil,
		`SELECT COALESCE(SUM(c - 1), 0) FROM (SELECT COUNT(*) AS c FROM `+table+
			` GROUP BY program_name, type_id HAVING COUNT(*) > 1) dup`)
	if row == nil {
		return 0, sql.ErrConnDone
	}
	var merged int64
	if err := row.Scan(&merged); err != nil {
		return 0, err
	}
	if merged == 0 {
		return 0, nil
	}
	if dialectOf(db) == sqlDialectMySQL {
		return 0, fmt.Errorf("merge duplicate rows: MySQL DDL cannot roll back; never called on this dialect")
	}
	query := `DELETE FROM ` + table + ` WHERE id NOT IN (SELECT MAX(id) FROM ` + table +
		` GROUP BY program_name, type_id)`
	if err := nativeExec(db, query); err != nil {
		return 0, err
	}
	return merged, nil
}

func createIrTypeUniqueIndex(db *gorm.DB) error {
	return createIrTypeUniqueIndexNamed(db, irTypeUniqueIndex)
}

func createIrTypeUniqueIndexNamed(db *gorm.DB, name string) error {
	ddl, err := (IndexSpec{
		Name:    name,
		Table:   TableIrTypes,
		Columns: []string{"program_name", "type_id"},
		Unique:  true,
	}).BuildIndexDDL(db)
	if err != nil {
		return err
	}
	if err := nativeExec(db, ddl); err != nil {
		return fmt.Errorf("create unique index %s on %s: %w", name, TableIrTypes, err)
	}
	return nil
}

// dropIrTypeIndex removes the non-qualifying index that occupies the canonical
// name on SQLite and PostgreSQL, where DDL rolls back with the transaction that
// wraps the merge. MySQL never calls it: it keeps the old index and adds the
// key under another name.
func dropIrTypeIndex(db *gorm.DB) error {
	return nativeExec(db, `DROP INDEX IF EXISTS `+QuoteIdent(db, irTypeUniqueIndex))
}

// irTypeConflictIndexName returns the name of a usable unique index on
// TableIrTypes(program_name, type_id), or "" when none exists. "Usable" means
// a plain, valid, non-partial unique index whose key is exactly those two
// columns in that order; an index with the expected name but different
// properties does not count.
func irTypeConflictIndexName(db *gorm.DB) (string, error) {
	switch dialectOf(db) {
	case sqlDialectSQLite:
		return sqliteIrTypeConflictIndexName(db)
	case sqlDialectPostgres:
		return irTypeIndexNameQuery(db, `
SELECT i.relname
FROM pg_index x
JOIN pg_class i ON i.oid = x.indexrelid
JOIN pg_class t ON t.oid = x.indrelid
WHERE t.oid = to_regclass(?)
  AND x.indisunique AND x.indisvalid AND x.indisready
  AND x.indpred IS NULL AND x.indexprs IS NULL
  AND x.indnkeyatts = 2 AND x.indnatts = 2
  AND x.indkey[0] = (SELECT attnum FROM pg_attribute WHERE attrelid = t.oid AND attname = 'program_name' AND NOT attisdropped)
  AND x.indkey[1] = (SELECT attnum FROM pg_attribute WHERE attrelid = t.oid AND attname = 'type_id' AND NOT attisdropped)`, TableIrTypes)
	case sqlDialectMySQL:
		return irTypeIndexNameQuery(db, `
SELECT INDEX_NAME
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
  AND NON_UNIQUE = 0 AND SUB_PART IS NULL
GROUP BY INDEX_NAME
HAVING COUNT(*) = 2
   AND SUM(CASE WHEN COLUMN_NAME = 'program_name' AND SEQ_IN_INDEX = 1 THEN 1 ELSE 0 END) = 1
   AND SUM(CASE WHEN COLUMN_NAME = 'type_id' AND SEQ_IN_INDEX = 2 THEN 1 ELSE 0 END) = 1`, TableIrTypes)
	case sqlDialectDM:
		// installDMIRIndexes owns the DM key.
		return "", nil
	default:
		return "", fmt.Errorf("dialect %s has no IR type catalog check", dialectOf(db))
	}
}

func irTypeConflictTargetExists(db *gorm.DB) (bool, error) {
	name, err := irTypeConflictIndexName(db)
	return name != "", err
}

func irTypeIndexNameQuery(db *gorm.DB, query string, args ...interface{}) (string, error) {
	row := nativeQueryRowContext(db, nil, query, args...)
	if row == nil {
		return "", sql.ErrConnDone
	}
	var name string
	err := row.Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return name, nil
}

func sqliteIrTypeConflictIndexName(db *gorm.DB) (string, error) {
	rows, err := nativeQueryContextDB(db, nil,
		`SELECT name, "unique", partial FROM pragma_index_list(`+sqlString(TableIrTypes)+`)`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var candidates []string
	for rows.Next() {
		var name string
		var unique, partial int
		if err := rows.Scan(&name, &unique, &partial); err != nil {
			return "", err
		}
		if unique != 0 && partial == 0 {
			candidates = append(candidates, name)
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	for _, name := range candidates {
		ok, err := sqliteIndexHasIrTypeKey(db, name)
		if err != nil {
			return "", err
		}
		if ok {
			return name, nil
		}
	}
	return "", nil
}

func sqliteIndexHasIrTypeKey(db *gorm.DB, index string) (bool, error) {
	rows, err := nativeQueryContextDB(db, nil,
		`SELECT name FROM pragma_index_info(`+sqlString(index)+`) ORDER BY seqno`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var name sql.NullString
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		if !name.Valid {
			// Expression key parts have no column name and cannot serve
			// ON CONFLICT (program_name, type_id).
			return false, nil
		}
		columns = append(columns, name.String)
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return len(columns) == 2 && columns[0] == "program_name" && columns[1] == "type_id", nil
}
