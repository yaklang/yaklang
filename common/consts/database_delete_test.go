package consts

import (
	"errors"
	"os"
	"path/filepath"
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
	hashFile := filepath.Join(dir, "sample#1.sqlite3.db")
	require.Equal(t, hashFile, ResolveLocalSQLiteDatabasePath("file:"+filepath.ToSlash(hashFile)+"?mode=rw"))

	require.True(t, IsRemoteDatabaseDSN("mysql://user:pass@tcp(127.0.0.1:3306)/db"))
	require.False(t, IsRemoteDatabaseDSN(":memory:"))
	require.False(t, IsRemoteDatabaseDSN("sqlite://"+dbFile))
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
		ssaDBHandles.resetForTest()
		SSA_PROJECT_DB_DIALECT = oldDialect
		SSA_PROJECT_DB_RAW = oldRaw
		SetGormSSAProjectDatabase(oldDB)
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

func TestDeleteDatabaseFileStaged_MainFailurePreservesSidecars(t *testing.T) {
	require.NoError(t, DeleteDatabaseFile(""))
	require.NoError(t, DeleteDatabaseFile(":memory:"))
	require.NoError(t, DeleteDatabaseFile("mysql://user:pass@tcp(127.0.0.1:3306)/db"))

	dbPath := filepath.Join(t.TempDir(), "main-locked.sqlite3.db")
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		require.NoError(t, os.WriteFile(dbPath+suffix, []byte("payload"+suffix), 0o600))
	}

	var touchedTargets []string
	stage, err := DeleteDatabaseFileStagedWithRemover(dbPath, func(target string) error {
		touchedTargets = append(touchedTargets, target)
		if target == dbPath {
			return errors.New("main db file is locked")
		}
		return os.Remove(target)
	})

	require.Error(t, err)
	require.Equal(t, DatabaseDeleteStageNone, stage)
	require.Equal(t, []string{dbPath}, touchedTargets, "must stop immediately when main DB deletion fails")

	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		_, statErr := os.Stat(dbPath + suffix)
		require.NoError(t, statErr, "expected %s to remain untouched", dbPath+suffix)
	}
}

func TestDeleteDatabaseFileStaged_SidecarFailureReportsPendingCleanup(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "sidecar-locked.sqlite3.db")
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		require.NoError(t, os.WriteFile(dbPath+suffix, []byte("payload"+suffix), 0o600))
	}

	walPath := dbPath + "-wal"
	stage, err := DeleteDatabaseFileStagedWithRemover(dbPath, func(target string) error {
		if target == walPath {
			return errors.New("wal file is locked")
		}
		return os.Remove(target)
	})

	require.Error(t, err)
	require.Equal(t, DatabaseDeleteStageMainDeletedSidecarPending, stage)

	_, mainStatErr := os.Stat(dbPath)
	require.True(t, os.IsNotExist(mainStatErr), "main DB file should already be removed")
	_, shmStatErr := os.Stat(dbPath + "-shm")
	require.True(t, os.IsNotExist(shmStatErr), "unlocked -shm sidecar should be removed")
	_, journalStatErr := os.Stat(dbPath + "-journal")
	require.True(t, os.IsNotExist(journalStatErr), "unlocked -journal sidecar should be removed")
	_, walStatErr := os.Stat(walPath)
	require.NoError(t, walStatErr, "locked -wal sidecar still exists")

	// Retry once sidecar lock clears: cleanup finishes completely.
	stage, err = DeleteDatabaseFileStaged(dbPath)
	require.NoError(t, err)
	require.Equal(t, DatabaseDeleteStageComplete, stage)
	_, walStatErr = os.Stat(walPath)
	require.True(t, os.IsNotExist(walStatErr))
}
