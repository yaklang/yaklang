package ssadb

import (
	"errors"
	"fmt"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils/damenggorm"
)

// irTypeUniqueIndex is the conflict target every type write upserts on. SQLite
// index names are unique per database, and a pre-v2 database still carries
// "ux_ir_types_program_type" on ir_types.
const irTypeUniqueIndex = "ux_ir_types_v2_program_type"

// irTypeLegacyUniqueIndex is the same key under its pre-v2 name; the migration
// proves it by catalog shape, not by name.
const irTypeLegacyUniqueIndex = "ux_ir_types_program_type"

// irTypeIndexCreateHook lets tests fail the CREATE INDEX step.
var irTypeIndexCreateHook func() error

// ErrIrTypeUniqueKeyManualMigration marks a MySQL store whose ir_types_v2 rows
// still contain duplicate (program_name, type_id) keys. An error wrapping it
// guarantees that no row and no index was removed.
var ErrIrTypeUniqueKeyManualMigration = errors.New("manual migration required for the ir_types_v2 unique key (program_name, type_id)")

// irTypeUniqueIndexSpec keeps the newest body of a duplicate group, except on
// MySQL, where DDL may commit before the key is proven.
func irTypeUniqueIndexSpec(db *gorm.DB) UniqueIndexSpec {
	spec := UniqueIndexSpec{
		IndexSpec: IndexSpec{
			Name:    irTypeUniqueIndex,
			Table:   TableIrTypes,
			Columns: []string{"program_name", "type_id"},
			Unique:  true,
		},
		MergeWithoutLegacy: true,
		ManualSentinel:     ErrIrTypeUniqueKeyManualMigration,
	}
	if dialectOf(db) == sqlDialectMySQL {
		spec.Duplicates = DuplicatesManual
	}
	spec.BeforeCreate = irTypeIndexCreateHook
	return spec
}

// ensureIrTypeIndexes installs the type conflict target.
func ensureIrTypeIndexes(db *gorm.DB) error {
	_, err := ensureIrTypeIndexesMerged(db)
	return err
}

// EnsureIrTypeIndexesForTest installs the unique key on a bare test database.
func EnsureIrTypeIndexesForTest(db *gorm.DB) error {
	return ensureIrTypeIndexes(db)
}

// ensureIrTypeIndexesMerged reports how many duplicate rows it merged.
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
	merged, err := ensureUniqueIndex(db, irTypeUniqueIndexSpec(db))
	if err != nil {
		return merged, fmt.Errorf("ensure unique key %s(program_name, type_id): %w", TableIrTypes, err)
	}
	return merged, nil
}

// irTypeConflictIndexName returns a usable unique index name, or "".
func irTypeConflictIndexName(db *gorm.DB) (string, error) {
	name, _, err := irTypeUniqueIndexSpec(db).findSatisfyingIndex(db)
	return name, err
}

func irTypeConflictTargetExists(db *gorm.DB) (bool, error) {
	name, err := irTypeConflictIndexName(db)
	return name != "", err
}
