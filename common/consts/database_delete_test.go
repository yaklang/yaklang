package consts

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveLocalSQLiteDatabasePath(t *testing.T) {
	dir := t.TempDir()
	dbFile := filepath.Join(dir, "sample.sqlite3.db")

	require.Equal(t, "", ResolveLocalSQLiteDatabasePath(""))
	require.Equal(t, "", ResolveLocalSQLiteDatabasePath(":memory:"))
	require.Equal(t, "", ResolveLocalSQLiteDatabasePath("file::memory:?cache=shared"))
	require.Equal(t, "", ResolveLocalSQLiteDatabasePath("file:test?mode=memory"))
	require.Equal(t, "", ResolveLocalSQLiteDatabasePath("mysql://user:pass@tcp(127.0.0.1:3306)/db"))
	require.Equal(t, "", ResolveLocalSQLiteDatabasePath("postgres://user:pass@127.0.0.1:5432/db"))
	require.Equal(t, "", ResolveLocalSQLiteDatabasePath("dm://user:pass@127.0.0.1:5236/db"))

	require.Equal(t, dbFile, ResolveLocalSQLiteDatabasePath(dbFile))
	require.Equal(t, dbFile, ResolveLocalSQLiteDatabasePath(dbFile+"?_busy_timeout=10000"))
	require.Equal(t, dbFile, ResolveLocalSQLiteDatabasePath("sqlite://"+dbFile))
	require.Equal(t, dbFile, ResolveLocalSQLiteDatabasePath("sqlite3://"+dbFile+"?_busy_timeout=5000"))
	require.Equal(t, dbFile, ResolveLocalSQLiteDatabasePath("file:"+filepath.ToSlash(dbFile)+"?mode=rw"))
}

func TestCloseProjectDatabaseByPathReleasesPreviousGenerationAndReader(t *testing.T) {
	dir := t.TempDir()
	resetYakitDatabaseForBindTest(t)
	t.Setenv(YakitSQLiteProjectReadPoolConnsEnv, "2")

	pathA := filepath.Join(dir, "temp-a.sqlite3.db")
	pathB := filepath.Join(dir, "project-b.sqlite3.db")

	require.NoError(t, SetGormProjectDatabase(pathA))
	bindingA := CaptureProjectDatabaseBinding()
	require.NotNil(t, bindingA.Database)
	require.NotNil(t, bindingA.ReadDatabase)
	require.NoError(t, bindingA.Database.DB().Ping())
	require.NoError(t, bindingA.ReadDatabase.DB().Ping())

	// Switching to project B preserves deferred lifecycle for A until explicit close.
	require.NoError(t, SetGormProjectDatabase(pathB))
	bindingB := CaptureProjectDatabaseBinding()
	require.NotNil(t, bindingB.Database)
	require.NotNil(t, bindingB.ReadDatabase)
	require.NoError(t, bindingA.Database.DB().Ping())
	require.NoError(t, bindingA.ReadDatabase.DB().Ping())
	t.Cleanup(func() {
		_ = CloseProjectDatabaseByPath(pathB)
	})

	// Explicit close by path must close BOTH previous-generation writer and reader for A.
	require.NoError(t, CloseProjectDatabaseByPath(pathA))
	require.Error(t, bindingA.Database.DB().Ping())
	require.Error(t, bindingA.ReadDatabase.DB().Ping())

	// Active project B must stay untouched and usable.
	require.NoError(t, bindingB.Database.DB().Ping())
	require.NoError(t, bindingB.ReadDatabase.DB().Ping())

	// Remove DB file and all sidecars cleanly.
	require.NoError(t, os.WriteFile(pathA+"-wal", []byte("wal"), 0o600))
	require.NoError(t, os.WriteFile(pathA+"-shm", []byte("shm"), 0o600))
	require.NoError(t, os.WriteFile(pathA+"-journal", []byte("journal"), 0o600))
	require.NoError(t, DeleteDatabaseFile(pathA))

	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		_, err := os.Stat(pathA + suffix)
		require.True(t, os.IsNotExist(err), "expected %s to be deleted", pathA+suffix)
	}
}

func TestCloseSSAProjectDatabaseByPathReleasesPreviousGeneration(t *testing.T) {
	dir := t.TempDir()
	oldDialect := SSA_PROJECT_DB_DIALECT
	oldRaw := SSA_PROJECT_DB_RAW
	oldDB := ssaDatabase.Load()
	t.Cleanup(func() {
		SSA_PROJECT_DB_DIALECT = oldDialect
		SSA_PROJECT_DB_RAW = oldRaw
		setGormSSAProjectDatabaseWithPath(oldDB, oldDialect, oldRaw)
	})

	pathA := filepath.Join(dir, "ssa-a.sqlite3.db")
	pathB := filepath.Join(dir, "ssa-b.sqlite3.db")

	require.NoError(t, SetGormSSAProjectDatabaseByInfo(pathA))
	dbA := ssaDatabase.Load()
	require.NotNil(t, dbA)
	require.NoError(t, dbA.DB().Ping())

	require.NoError(t, SetGormSSAProjectDatabaseByInfo(pathB))
	dbB := ssaDatabase.Load()
	require.NotNil(t, dbB)
	t.Cleanup(func() {
		_ = CloseSSAProjectDatabaseByPath(pathB)
	})

	require.NoError(t, CloseSSAProjectDatabaseByPath(pathA))
	require.Error(t, dbA.DB().Ping())
	require.NoError(t, dbB.DB().Ping())
	require.NoError(t, DeleteDatabaseFile(pathA))
	_, err := os.Stat(pathA)
	require.True(t, os.IsNotExist(err))
}

func TestDeleteDatabaseFileIgnoresNonLocalAndReportsFailure(t *testing.T) {
	require.NoError(t, DeleteDatabaseFile(""))
	require.NoError(t, DeleteDatabaseFile(":memory:"))
	require.NoError(t, DeleteDatabaseFile("mysql://user:pass@tcp(127.0.0.1:3306)/db"))

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("read-only directory unlink check requires non-root unix")
	}
	lockedDir := filepath.Join(t.TempDir(), "locked")
	require.NoError(t, os.MkdirAll(lockedDir, 0o700))
	dbPath := filepath.Join(lockedDir, "stuck.sqlite3.db")
	require.NoError(t, os.WriteFile(dbPath, []byte("db"), 0o600))
	require.NoError(t, os.Chmod(lockedDir, 0o500))
	t.Cleanup(func() {
		_ = os.Chmod(lockedDir, 0o700)
	})

	err := DeleteDatabaseFile(dbPath)
	require.Error(t, err)
	_, statErr := os.Stat(dbPath)
	require.NoError(t, statErr)
}
