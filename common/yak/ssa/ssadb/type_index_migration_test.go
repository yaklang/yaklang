package ssadb

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
)

// openLegacyIrTypeDB builds the pre-v2 layout: the UNIQUE key exists on the
// legacy ir_types table and therefore occupies its name in the database-wide
// SQLite index namespace, while ir_types_v2 has no index at all.
func openLegacyIrTypeDB(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "legacy-ir-types.db")
	db, err := gorm.Open("sqlite3", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&IrType{}).Error)
	require.NoError(t, db.Exec(`CREATE TABLE ir_types (
		id integer primary key autoincrement,
		created_at datetime, updated_at datetime, deleted_at datetime,
		type_id integer not null, kind integer,
		program_name text not null, string text, extra_information text
	)`).Error)
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX `+irTypeLegacyUniqueIndex+` ON ir_types(program_name, type_id)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO ir_types (program_name, type_id, kind, string) VALUES ('legacy', 1, 0, 'L1'), ('legacy', 2, 0, 'L2')`).Error)
	return db, path
}

func TestIrTypeIndexMigrationHandlesLegacyIndexNameCollision(t *testing.T) {
	db, _ := openLegacyIrTypeDB(t)
	// Rows written while ir_types_v2 had no usable constraint: repeated flushes
	// appended a new body instead of updating in place.
	require.NoError(t, db.Exec(`INSERT INTO ir_types_v2 (program_name, type_id, kind, string) VALUES
		('p', 1, 0, 'old'), ('p', 1, 0, 'new'), ('p', 2, 0, 'other')`).Error)

	merged, err := ensureIrTypeIndexesMerged(db)
	require.NoError(t, err)
	require.EqualValues(t, 1, merged)

	found, err := irTypeConflictTargetExists(db)
	require.NoError(t, err)
	require.True(t, found, "ir_types_v2 must own a usable key, not inherit the legacy table's name")

	var got IrType
	require.NoError(t, db.Where("program_name = ? AND type_id = ?", "p", 1).First(&got).Error)
	require.Equal(t, "new", got.String, "the newest body of a duplicate group must survive")
	require.Equal(t, 2, countIrTypes(t, db, "p"))

	// The legacy table, its rows, and its index are untouched.
	require.True(t, hasNamedIndex(db, "ir_types", irTypeLegacyUniqueIndex))
	var legacyCount int
	require.NoError(t, db.Table("ir_types").Count(&legacyCount).Error)
	require.Equal(t, 2, legacyCount)

	// Writes now upsert in place instead of appending.
	require.NoError(t, SaveIrTypeBatch(db, []*IrType{{ProgramName: "p", TypeId: 1, String: "updated"}}))
	require.Equal(t, 2, countIrTypes(t, db, "p"))
	require.Equal(t, "updated", loadIrType(t, db, "p", 1).String)

	// Opening the same database again must be a no-op.
	again, err := ensureIrTypeIndexesMerged(db)
	require.NoError(t, err)
	require.Zero(t, again)
}

func TestSSAOpenRepairsLegacyIrTypeIndex(t *testing.T) {
	db, path := openLegacyIrTypeDB(t)
	require.NoError(t, db.Exec(`INSERT INTO ir_types_v2 (program_name, type_id, kind, string) VALUES
		('open', 1, 0, 'a'), ('open', 1, 0, 'b')`).Error)
	require.NoError(t, db.Close())

	reopened, err := consts.CreateSSAProjectDatabaseRaw("sqlite://" + filepath.ToSlash(path))
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopened.Close() })

	found, err := irTypeConflictTargetExists(reopened)
	require.NoError(t, err)
	require.True(t, found, "opening the database must install the missing key")
	require.NoError(t, SaveIrTypeBatch(reopened, []*IrType{{ProgramName: "open", TypeId: 1, String: "c"}}))
	require.Equal(t, "c", loadIrType(t, reopened, "open", 1).String)
}

func TestIrTypeIndexMigrationRollsBackMergedRowsWhenIndexCreationFails(t *testing.T) {
	db, _ := openLegacyIrTypeDB(t)
	require.NoError(t, db.Exec(`INSERT INTO ir_types_v2 (program_name, type_id, kind, string) VALUES
		('p', 1, 0, 'a'), ('p', 1, 0, 'b')`).Error)

	irTypeIndexCreateHook = func() error { return errors.New("injected index creation failure") }
	t.Cleanup(func() { irTypeIndexCreateHook = nil })

	_, err := ensureIrTypeIndexesMerged(db)
	require.Error(t, err)
	require.Contains(t, err.Error(), TableIrTypes)
	require.Contains(t, err.Error(), "(program_name, type_id)")

	var count int
	require.NoError(t, db.Table(TableIrTypes).Where("program_name = ? AND type_id = ?", "p", 1).Count(&count).Error)
	require.Equal(t, 2, count, "merging must roll back when the index cannot be created")
	found, err := irTypeConflictTargetExists(db)
	require.NoError(t, err)
	require.False(t, found)
}

func TestIrTypeIndexMigrationReplacesUnqualifiedSameNameIndex(t *testing.T) {
	db := setupIrTypeTestDB(t)
	require.NoError(t, db.Exec("DROP INDEX "+irTypeUniqueIndex).Error)
	require.NoError(t, db.Exec("CREATE INDEX "+irTypeUniqueIndex+" ON "+TableIrTypes+" (program_name, type_id)").Error)

	require.NoError(t, ensureIrTypeIndexes(db))
	found, err := irTypeConflictTargetExists(db)
	require.NoError(t, err)
	require.True(t, found, "a non-unique index with the expected name must be replaced")
}

func TestSaveIrTypeBatchErrorNamesTableAndConflictTarget(t *testing.T) {
	db := setupIrTypeTestDB(t)
	require.NoError(t, db.Exec("ALTER TABLE "+TableIrTypes+" RENAME TO ir_types_v2_moved").Error)

	err := SaveIrTypeBatch(db, []*IrType{{ProgramName: "p", TypeId: 1}})
	require.Error(t, err)
	require.Contains(t, err.Error(), TableIrTypes)
	require.Contains(t, err.Error(), "(program_name, type_id)")
}

// TestIrTypeUniqueKeyMigrationAcrossDialects proves the merge + index creation
// path on every backend the conformance suite covers. PostgreSQL and MySQL run
// when their DSN is set, as in TestSSADialectConformance.
func TestIrTypeUniqueKeyMigrationAcrossDialects(t *testing.T) {
	for _, tt := range []struct {
		backend string
		env     string
	}{
		{backend: "sqlite"},
		{backend: "postgres", env: "YAK_SSA_CONFORMANCE_PG_DSN"},
		{backend: "mysql", env: "YAK_SSA_CONFORMANCE_MYSQL_DSN"},
	} {
		t.Run(tt.backend, func(t *testing.T) {
			dsn := conformanceDSN(t, tt.backend, tt.env)
			db := openConformanceDB(t, dsn)
			program := "ir-type-migration-" + uuid.NewString()
			t.Cleanup(func() { _ = DeleteProgramChecked(db, program) })

			require.NoError(t, patchIrTypeIndexes(db))
			name, err := irTypeConflictIndexName(db)
			require.NoError(t, err)
			require.NotEmpty(t, name, "%s: the schema patch did not install the key", tt.backend)
			require.NoError(t, dropNamedIrTypeIndexForTest(db, name))
			found, err := irTypeConflictTargetExists(db)
			require.NoError(t, err)
			require.False(t, found, "the test must start without a usable key")

			for _, body := range []string{"a", "b"} {
				require.NoError(t, db.Create(&IrType{ProgramName: program, TypeId: 1, String: body}).Error)
			}
			require.NoError(t, db.Create(&IrType{ProgramName: program, TypeId: 2, String: "c"}).Error)

			if tt.backend == "mysql" {
				t.Run("build_failure_preserves_legacy", func(t *testing.T) {
					exerciseMySQLIrTypeBuildFailure(t, db, program, dsn)
				})
				return
			}
			merged, err := ensureIrTypeIndexesMerged(db)
			require.NoError(t, err)
			require.EqualValues(t, 1, merged)
			require.Equal(t, 2, countIrTypes(t, db, program))
			require.Equal(t, "b", loadIrType(t, db, program, 1).String)

			require.NoError(t, SaveIrTypeBatch(db, []*IrType{{ProgramName: program, TypeId: 1, String: "d"}}))
			require.Equal(t, 2, countIrTypes(t, db, program))
			require.Equal(t, "d", loadIrType(t, db, program, 1).String)
		})
	}
}

// The fixture has two different bodies for (program, 1), a third row for
// (program, 2), and a non-unique index that still owns the canonical name.
// Every failure must keep all 3 rows and that index readable.
func exerciseMySQLIrTypeBuildFailure(t *testing.T, db *gorm.DB, program, dsn string) {
	t.Helper()
	legacy := irTypeUniqueIndex
	require.NoError(t, nativeExec(db, "CREATE INDEX "+QuoteIdent(db, legacy)+" ON ir_types_v2 (program_name,type_id)"))
	t.Cleanup(func() {
		require.NoError(t, nativeExec(db, "DELETE FROM ir_types_v2 WHERE program_name=?", program))
		// Drop every index this fixture can create, including the suffixed name
		// a previous interrupted run left behind. Leaving one in place makes the
		// next run start with a usable key and fail its precondition.
		probes, err := probeTableIndexes(db, TableIrTypes)
		require.NoError(t, err)
		for _, probe := range probes {
			if probe.Name == legacy || strings.HasPrefix(probe.Name, irTypeUniqueIndex) {
				require.NoError(t, dropNamedIrTypeIndexForTest(db, probe.Name))
			}
		}
		require.NoError(t, ensureIrTypeIndexes(db))
	})
	readRows := func() []IrType {
		var rows []IrType
		require.NoError(t, db.Unscoped().Where("program_name=?", program).Order("id").Find(&rows).Error)
		return rows
	}
	readThroughLegacy := func() int {
		var count int
		require.NoError(t, nativeQueryRowContext(db, nil,
			"SELECT COUNT(*) FROM ir_types_v2 FORCE INDEX ("+QuoteIdent(db, legacy)+") WHERE program_name=?", program).Scan(&count))
		return count
	}
	before := readRows()
	require.Len(t, before, 3)
	// assertPreserved proves the additive contract: a failed build removes no
	// row and no index, and the old index still serves reads.
	assertPreserved := func(t *testing.T, err error) {
		t.Helper()
		after := readRows()
		t.Logf("before=%d after=%d legacy_index=%t legacy_rows=%d error=%v",
			len(before), len(after), hasNamedIndex(db, TableIrTypes, legacy), readThroughLegacy(), err)
		require.Equal(t, before, after, "every row ID and body must survive a failed build")
		require.True(t, hasNamedIndex(db, TableIrTypes, legacy))
		require.Equal(t, 3, readThroughLegacy(), "legacy readers must still use the old index")
		require.ErrorIs(t, err, schema.ErrRequiredSchemaPatch)
		require.ErrorIs(t, err, ErrIrTypeUniqueKeyManualMigration)
		require.ErrorContains(t, err, "no row and no index was removed")
		name, nameErr := irTypeConflictIndexName(db)
		require.NoError(t, nameErr)
		require.Empty(t, name, "a failed build must not claim a conflict target")
	}

	t.Run("injected_failure", func(t *testing.T) {
		previous := irTypeIndexCreateHook
		defer func() { irTypeIndexCreateHook = previous }()
		injected := errors.New("injected MySQL index build failure")
		irTypeIndexCreateHook = func() error { return injected }
		assertPreserved(t, patchIrTypeIndexes(db))
	})

	t.Run("duplicate_rows_fail_the_real_ddl", func(t *testing.T) {
		err := patchIrTypeIndexes(db)
		require.Error(t, err)
		require.ErrorContains(t, err, "Duplicate entry", "the real CREATE INDEX must reject the duplicated key")
		assertPreserved(t, err)
	})

	t.Run("open_fails_fast", func(t *testing.T) {
		// The customer-visible failure: opening the store must reject the
		// database before a compile starts, not 89% into it.
		_, err := consts.CreateSSAProjectDatabaseRaw(dsn)
		require.Error(t, err)
		require.ErrorContains(t, err, "cannot serve writes")
		require.ErrorContains(t, err, "manual migration required")
		require.ErrorContains(t, err, "no row and no index was removed")
	})

	t.Run("resolved_by_hand", func(t *testing.T) {
		require.NoError(t, nativeExec(db,
			"DELETE FROM ir_types_v2 WHERE program_name=? AND type_id=1 ORDER BY id DESC LIMIT 1", program))
		require.NoError(t, ensureIrTypeIndexes(db))
		name, err := irTypeConflictIndexName(db)
		require.NoError(t, err)
		require.NotEmpty(t, name)
		require.NotEqual(t, legacy, name, "the occupied canonical name must not be reused")
		require.True(t, hasNamedIndex(db, TableIrTypes, legacy), "the old index must be kept")
		require.Equal(t, 2, countIrTypes(t, db, program))
		require.Equal(t, 2, readThroughLegacy())

		require.NoError(t, SaveIrTypeBatch(db, []*IrType{{ProgramName: program, TypeId: 1, String: "upserted"}}))
		require.Equal(t, 2, countIrTypes(t, db, program))
		require.Equal(t, "upserted", loadIrType(t, db, program, 1).String)
	})
}

func dropNamedIrTypeIndexForTest(db *gorm.DB, name string) error {
	if dialectOf(db) == sqlDialectMySQL {
		return nativeExec(db, "DROP INDEX "+QuoteIdent(db, name)+" ON "+QuoteIdent(db, TableIrTypes))
	}
	return nativeExec(db, "DROP INDEX IF EXISTS "+QuoteIdent(db, name))
}
