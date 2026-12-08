package ssadb

import (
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
// migration proves that by catalog shape, not by index name.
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

// irTypeUniqueIndexSpec is the whole difference between this invariant and the
// offsets one: the key parts, the merge policy and the conflict target name.
// SQLite and PostgreSQL merge a duplicate group and keep the newest body;
// MySQL may commit DDL before the key is proven, so it never deletes a row and
// reports duplicates as a manual migration instead.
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
	if irTypeIndexCreateHook != nil {
		hook := irTypeIndexCreateHook
		spec.BeforeCreate = hook
	}
	return spec
}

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

// irTypeConflictIndexName returns the name of a usable unique index on
// TableIrTypes(program_name, type_id), or "" when none exists. "Usable" means a
// plain, valid, non-partial unique index whose key is exactly those two columns
// in that order; an index with the expected name but different properties does
// not count.
func irTypeConflictIndexName(db *gorm.DB) (string, error) {
	name, _, err := irTypeUniqueIndexSpec(db).findSatisfyingIndex(db)
	return name, err
}

func irTypeConflictTargetExists(db *gorm.DB) (bool, error) {
	name, err := irTypeConflictIndexName(db)
	return name != "", err
}
