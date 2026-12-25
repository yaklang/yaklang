package ssadb

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	_ "github.com/yaklang/gorm/dialects/sqlite"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
)

// A fresh SSA database must hold every table this build registers.
//
// The const pool and the ir_codes const lookup are what the compile writes and
// what a delete removes per program. When the migration silently lost a table,
// the first symptom was a "no such table" deep inside an unrelated query, and
// the delete path paid a retry backoff for it on every program. This test pins
// the invariant to the schema registry instead of to one table name.
func TestFreshSSADatabaseHasEveryRegisteredTable(t *testing.T) {
	dir := t.TempDir()
	db, err := consts.CreateSSAProjectDatabaseRaw(filepath.Join(dir, "schema.db"))
	require.NoError(t, err, "creating a fresh SSA database must not report success after a failed migration")
	t.Cleanup(func() { _ = db.Close() })

	// The tables this build reads and writes; a missing one breaks a code path
	// that has no schema check of its own.
	for _, table := range []string{
		TableIrCodes,
		TableIrConstPool,
		TableIrIndices,
		TableIrNamePool,
		TableIrSources,
		TableIrTypes,
		TableIrOffsets,
		TableIrPrograms,
		TableIrMemObjects,
		TableIrMemOps,
		TableIrAliasEdges,
	} {
		require.True(t, db.HasTable(table), "fresh SSA database is missing table %q", table)
	}
}

// The legacy const table is not part of a new database: this build writes the
// const text to the pool, and only a database produced by an intermediate
// build carries ir_consts_v1. Pin that so a delete keeps treating it as
// optional, and so nobody "fixes" the absence by creating an empty table.
func TestFreshSSADatabaseHasNoLegacyConstTable(t *testing.T) {
	dir := t.TempDir()
	db, err := consts.CreateSSAProjectDatabaseRaw(filepath.Join(dir, "legacy.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	require.False(t, db.HasTable(TableIrConsts),
		"%q is the legacy const table; a new database must not create it", TableIrConsts)
}

// A program delete must not spend the retry backoff on a table that this
// schema does not have. The backoff is 50ms + 100ms per optional table, which
// one syntaxflow package run paid once per test through the test helper.
func TestDeleteProgramDoesNotPayBackoffForMissingTables(t *testing.T) {
	db := setupA3ConstDB(t)

	// A program name that has no rows anywhere: the delete only touches absent
	// rows, so all of the measured time would be backoff.
	started := time.Now()
	require.NoError(t, DeleteProgramIrCode(db, "no-such-program-name"))
	elapsed := time.Since(started)

	require.Less(t, elapsed, 50*time.Millisecond,
		"deleting an absent program took %v; a missing optional table must not be retried", elapsed)
}

// A store already at the current schema version must open without running a
// single DDL statement. Every AutoMigrate call, index check and column-type
// probe is a catalog round trip, and a remote database pays all of them on
// every open. The gate is one version read; this test proves the rest of the
// migration is gone by breaking the store in ways a migrating open would
// notice, and then removing the version row to prove the migration still
// fails fast when it does run.
func TestOpenAtCurrentSchemaVersionSkipsEveryDDL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quiet.db")

	db, err := consts.CreateSSAProjectDatabaseRaw(path)
	require.NoError(t, err)
	var version schema.ProjectGeneralStorage
	require.NoError(t, db.Where(schema.ProjectGeneralStorage{Key: irSchemaVersionKey}).First(&version).Error)
	require.Equal(t, strconv.Itoa(currentIRSchemaVersion), version.Value,
		"the first open must record the schema version")
	require.NoError(t, db.Close())

	// Break the store the way a partial migration would: a missing
	// non-required index and a required key blocked by duplicate rows.
	broken, err := consts.CreateSSAProjectDatabaseRaw(path)
	require.NoError(t, err)
	require.NoError(t, nativeExec(broken, "DROP INDEX IF EXISTS "+QuoteIdent(broken, irCodesProgramOpcodeIndex)))
	require.NoError(t, nativeExec(broken, "DROP INDEX IF EXISTS "+QuoteIdent(broken, irTypeUniqueIndex)))
	for i := 0; i < 2; i++ {
		require.NoError(t, broken.Create(&IrType{ProgramName: "gate", TypeId: 1, String: "dup"}).Error)
	}
	require.NoError(t, broken.Close())

	// At the current version the open repairs nothing and refuses nothing: the
	// indexes stay missing, which is the observable difference between the gate
	// and a migrating open.
	quiet, err := consts.CreateSSAProjectDatabaseRaw(path)
	require.NoError(t, err)
	require.False(t, hasNamedIndex(quiet, TableIrCodes, irCodesProgramOpcodeIndex),
		"a store at the current version must not rebuild a missing index")
	require.False(t, hasNamedIndex(quiet, TableIrTypes, irTypeUniqueIndex))
	require.NoError(t, quiet.Delete(&schema.ProjectGeneralStorage{}, "key = ?", irSchemaVersionKey).Error)
	require.NoError(t, quiet.Close())

	// Without the version row the next open migrates. The blocked key must fail
	// the open with the table and the key named, instead of deleting the rows.
	_, err = consts.CreateSSAProjectDatabaseRaw(path)
	require.Error(t, err)
	require.ErrorIs(t, err, schema.ErrRequiredSchemaPatch)
	require.Contains(t, err.Error(), irTypeUniqueIndex)

	raw, err := gorm.Open("sqlite3", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	var count int64
	require.NoError(t, raw.Model(&IrType{}).Where("program_name = ?", "gate").Count(&count).Error)
	require.EqualValues(t, 2, count, "a blocked key must not delete the duplicate rows")
}

// A store written by a newer build must be refused before AutoMigrate or any
// patch runs. Migrating it with an older build would downgrade its recorded
// version and replay migrations the newer schema may no longer support.
func TestOpenRefusesFutureSchemaVersionWithoutRunningPatches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "future.db")
	db, err := consts.CreateSSAProjectDatabaseRaw(path)
	require.NoError(t, err)
	future := currentIRSchemaVersion + 10
	require.NoError(t, db.Exec(
		`UPDATE project_general_storages SET value = ? WHERE key = ?`,
		strconv.Itoa(future), irSchemaVersionKey,
	).Error)
	require.NoError(t, nativeExec(db, "DROP TABLE "+QuoteIdent(db, TableIrNamePool)))
	require.NoError(t, nativeExec(db, "DROP INDEX IF EXISTS "+QuoteIdent(db, irTypeUniqueIndex)))
	for i := 0; i < 2; i++ {
		require.NoError(t, db.Create(&IrType{ProgramName: "future", TypeId: 1, String: "dup"}).Error)
	}
	require.NoError(t, db.Close())

	_, err = consts.CreateSSAProjectDatabaseRaw(path)
	require.Error(t, err)
	require.ErrorIs(t, err, schema.ErrSchemaVersionTooNew)
	require.ErrorContains(t, err, "store version "+strconv.Itoa(future))
	require.ErrorContains(t, err, "build version "+strconv.Itoa(currentIRSchemaVersion))

	raw, err := gorm.Open("sqlite3", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	require.False(t, raw.HasTable(TableIrNamePool),
		"refusing a newer store must not run AutoMigrate")
	require.False(t, hasNamedIndex(raw, TableIrTypes, irTypeUniqueIndex),
		"refusing a newer store must not run index patches")
	var count int64
	require.NoError(t, raw.Model(&IrType{}).Where("program_name = ?", "future").Count(&count).Error)
	require.EqualValues(t, 2, count, "refusing a newer store must not modify rows")
	stored, err := readIRSchemaVersion(raw)
	require.NoError(t, err)
	require.Equal(t, future, stored, "refusing a newer store must not downgrade its version")
}
