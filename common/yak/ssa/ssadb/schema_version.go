package ssadb

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
)

// currentIRSchemaVersion is the version of the IR schema this build writes. It
// gates the whole schema step: a store already at this version is opened with
// one version read and no DDL at all.
//
// Bump it whenever SSAProjectTables, an IR index or an IR column type changes.
// A store that keeps an older version then runs AutoMigrate, the patches and
// the schema version write once, and every later open skips them again.
//
// Version 3 adds ir_programs.compile_state (main's interrupted-build marker)
// to the stores version 2 created here. Without the bump those stores skip
// AutoMigrate and every program write fails on the missing column.
//
// Version 4 widens every bounded TEXT column in the IR tables to LONGTEXT.
// Version 3 stores were created by a seven-column list that missed
// ir_programs.extra_file, ir_codes.pointer and ir_codes.object_member_pairs;
// without the bump those stores skip the patch and a large program keeps
// failing with Error 1406 on its first big flush.
//
// Version 5 renames the derived memory-fact tables to their v2 names
// (ir_mem_objects_v2, ir_mem_ops_v2, ir_alias_edges_v2) so their required
// unique keys are installed on empty tables without touching legacy rows.
//
// Rolling-upgrade gate: this build refuses a store whose recorded version is
// newer (schema.ErrSchemaVersionTooNew), but binaries released before that
// guard only compare for equality and replay every patch when they see a
// newer version. Stop all older workers before opening or migrating a v5
// shared store, and roll back from a snapshot instead of reconnecting an
// older worker to the upgraded store.
const currentIRSchemaVersion = 5

// irSchemaVersionKey is the project_general_storages row holding the version.
// The table is already registered for the SSA store, so no new table is needed.
const irSchemaVersionKey = "ssa_ir_schema_version"

// irSchemaVersionExpiry keeps the version row from ever expiring. The column is
// a non-pointer time.Time, so leaving it at the zero value writes
// '0000-00-00' and MySQL in strict mode rejects the insert with Error 1292.
// The write would then fail on every open and the store would keep migrating.
var irSchemaVersionExpiry = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

// readIRSchemaVersion returns the stored version. A store without the storage
// table or without the row is version 0, which runs the migration. The read is
// one raw SELECT: a GORM First would log a red "no such table" on the first
// open of every store, where the registry does not exist yet.
func readIRSchemaVersion(db *gorm.DB) (int, error) {
	if db == nil || db.Dialect() == nil {
		return 0, nil
	}
	// The placeholders are written for SQLite/MySQL/DM and bound for
	// PostgreSQL: its wire protocol rejects "?" and requires "$1".
	query := bindSQLPlaceholdersDB(db,
		"SELECT "+QuoteIdent(db, "value")+
			" FROM "+QuoteIdent(db, "project_general_storages")+
			" WHERE "+QuoteIdent(db, "key")+" = ? AND "+QuoteIdent(db, "deleted_at")+" IS NULL")
	row := db.CommonDB().QueryRow(query, irSchemaVersionKey)
	var value string
	if err := row.Scan(&value); err != nil {
		if errors.Is(err, sql.ErrNoRows) || isMissingTableError(err) {
			return 0, nil
		}
		return 0, err
	}
	version, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		// An unreadable version is not a reason to refuse the store: migrate.
		return 0, nil
	}
	return version, nil
}

// writeIRSchemaVersion records a completed migration.
func writeIRSchemaVersion(db *gorm.DB, version int) error {
	if db == nil || db.Dialect() == nil {
		return nil
	}
	value := strconv.Itoa(version)
	var count int64
	if err := db.Model(&schema.ProjectGeneralStorage{}).
		Where(schema.ProjectGeneralStorage{Key: irSchemaVersionKey}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return db.Model(&schema.ProjectGeneralStorage{}).
			Where(schema.ProjectGeneralStorage{Key: irSchemaVersionKey}).
			Update("value", value).Error
	}
	row := schema.ProjectGeneralStorage{Key: irSchemaVersionKey, Value: value, ExpiredAt: irSchemaVersionExpiry}
	if err := db.Create(&row).Error; err != nil {
		// A concurrent opener inserted the row first; its value is the same.
		return db.Model(&schema.ProjectGeneralStorage{}).
			Where(schema.ProjectGeneralStorage{Key: irSchemaVersionKey}).
			Update("value", value).Error
	}
	return nil
}

// readShardSchemaVersion reads the version of a program shard. A shard is a
// standalone SQLite file without the registry tables, so the version lives in
// SQLite's user_version slot.
func readShardSchemaVersion(db *gorm.DB) (int, error) {
	if db == nil {
		return 0, nil
	}
	var version int
	if err := db.Raw("PRAGMA user_version").Row().Scan(&version); err != nil {
		return 0, err
	}
	return version, nil
}

func writeShardSchemaVersion(db *gorm.DB, version int) error {
	if db == nil {
		return nil
	}
	return db.Exec(fmt.Sprintf("PRAGMA user_version = %d", version)).Error
}
