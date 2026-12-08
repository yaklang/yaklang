package ssadb

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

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
const currentIRSchemaVersion = 2

// irSchemaVersionKey is the project_general_storages row holding the version.
// The table is already registered for the SSA store, so no new table is needed.
const irSchemaVersionKey = "ssa_ir_schema_version"

// readIRSchemaVersion returns the stored version. A store without the storage
// table or without the row is version 0, which runs the migration. The read is
// one raw SELECT: a GORM First would log a red "no such table" on the first
// open of every store, where the registry does not exist yet.
func readIRSchemaVersion(db *gorm.DB) (int, error) {
	if db == nil || db.Dialect() == nil {
		return 0, nil
	}
	row := db.CommonDB().QueryRow(
		"SELECT "+QuoteIdent(db, "value")+
			" FROM "+QuoteIdent(db, "project_general_storages")+
			" WHERE "+QuoteIdent(db, "key")+" = ? AND "+QuoteIdent(db, "deleted_at")+" IS NULL",
		irSchemaVersionKey)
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
	row := schema.ProjectGeneralStorage{Key: irSchemaVersionKey, Value: value}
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
