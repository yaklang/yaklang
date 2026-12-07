package ssadb

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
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
			db := openConformanceDB(t, conformanceDSN(t, tt.backend, tt.env))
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

func dropNamedIrTypeIndexForTest(db *gorm.DB, name string) error {
	if dialectOf(db) == sqlDialectMySQL {
		return nativeExec(db, "DROP INDEX "+QuoteIdent(db, name)+" ON "+QuoteIdent(db, TableIrTypes))
	}
	return nativeExec(db, "DROP INDEX IF EXISTS "+QuoteIdent(db, name))
}
