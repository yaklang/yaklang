package yakgrpc

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func setupIsolatedProjectDeleteEnv(t *testing.T) (ypb.YakClient, *Server, *schema.Project) {
	t.Helper()
	t.Setenv("YAKIT_HOME", t.TempDir())
	t.Setenv(consts.YakitSQLiteProjectReadPoolConnsEnv, "2")

	previousBinding := consts.CaptureProjectDatabaseBinding()
	t.Cleanup(func() {
		consts.BindProjectDatabaseWithReader(previousBinding.Database, previousBinding.ReadDatabase, previousBinding.Path)
	})

	client, server, err := NewLocalClientAndServerWithTempDatabase(t)
	require.NoError(t, err)

	defaultDBPath := filepath.Join(consts.GetDefaultYakitProjectsDir(), "default-test.sqlite3.db")
	defaultDB, err := consts.CreateProjectDatabase(defaultDBPath)
	require.NoError(t, err)
	require.NoError(t, defaultDB.Close())

	defaultProj := &schema.Project{
		ProjectName:      yakit.INIT_DATABASE_RECORD_NAME,
		Description:      "test default project",
		DatabasePath:     defaultDBPath,
		Type:             yakit.TypeProject,
		IsCurrentProject: true,
	}
	require.NoError(t, server.GetProfileDatabase().Create(defaultProj).Error)

	_, err = client.SetCurrentProject(context.Background(), &ypb.SetCurrentProjectRequest{
		Id:   int64(defaultProj.ID),
		Type: yakit.TypeProject,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = consts.CloseProjectDatabaseByPath(defaultDBPath)
	})

	return client, server, defaultProj
}

func activateWALFiles(t *testing.T, dbPath string) {
	t.Helper()
	binding := consts.CaptureProjectDatabaseBinding()
	require.True(t, consts.SameLocalSQLiteDatabasePath(binding.Path, dbPath))
	require.NoError(t, binding.Database.Exec("PRAGMA journal_mode=WAL").Error)
	require.NoError(t, binding.Database.Exec("PRAGMA wal_autocheckpoint=0").Error)
	require.NoError(t, binding.Database.Exec("CREATE TABLE IF NOT EXISTS delete_marker (value TEXT)").Error)
	require.NoError(t, binding.Database.Exec("INSERT INTO delete_marker(value) VALUES (?)", "active").Error)
	require.True(t, utils.FileExists(dbPath+"-wal"), "expected -wal sidecar to exist")
	require.True(t, utils.FileExists(dbPath+"-shm"), "expected -shm sidecar to exist")
}

// prepareUncheckpointedWALSentinel writes a committed sentinel row into dbPath
// with wal_autocheckpoint=0 and snapshots the raw .db + -wal bytes before close
// can checkpoint them, guaranteeing the sentinel row lives ONLY in dbPath-wal.
func prepareUncheckpointedWALSentinel(t *testing.T, dbPath, sentinel string) {
	t.Helper()
	rawDB, err := sql.Open(consts.SQLite, dbPath+"?_busy_timeout=10000")
	require.NoError(t, err)
	rawDB.SetMaxOpenConns(1)

	_, err = rawDB.Exec("PRAGMA journal_mode=WAL")
	require.NoError(t, err)
	_, err = rawDB.Exec("PRAGMA wal_autocheckpoint=0")
	require.NoError(t, err)
	_, err = rawDB.Exec("CREATE TABLE IF NOT EXISTS wal_sentinel (value TEXT)")
	require.NoError(t, err)
	_, err = rawDB.Exec("INSERT INTO wal_sentinel(value) VALUES (?)", sentinel)
	require.NoError(t, err)

	mainBytes, err := os.ReadFile(dbPath)
	require.NoError(t, err)
	walBytes, err := os.ReadFile(dbPath + "-wal")
	require.NoError(t, err)
	require.NotEmpty(t, walBytes, "expected committed sentinel transaction to reside in -wal")
	require.NoError(t, rawDB.Close())

	// Restore raw pre-close bytes so the sentinel row exists strictly inside -wal.
	require.NoError(t, os.WriteFile(dbPath, mainBytes, 0o600))
	require.NoError(t, os.WriteFile(dbPath+"-wal", walBytes, 0o600))

	// Prove that mainBytes alone (without -wal) does NOT contain the sentinel row.
	probeNoWAL := filepath.Join(t.TempDir(), "probe-without-wal.sqlite3.db")
	require.NoError(t, os.WriteFile(probeNoWAL, mainBytes, 0o600))
	probeDB, err := sql.Open(consts.SQLite, probeNoWAL)
	require.NoError(t, err)
	var leaked string
	probeErr := probeDB.QueryRow("SELECT value FROM wal_sentinel LIMIT 1").Scan(&leaked)
	_ = probeDB.Close()
	require.Error(t, probeErr, "sentinel row must reside exclusively in -wal before recovery")
}

func TestServer_DeleteProject_TemporaryProjectCurrentWithEmptyType(t *testing.T) {
	client, _, defaultProj := setupIsolatedProjectDeleteEnv(t)
	ctx := context.Background()

	_, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: yakit.TEMPORARY_PROJECT_NAME,
		Description: "temp current",
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)

	temp, err := client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)

	_, err = client.SetCurrentProject(ctx, &ypb.SetCurrentProjectRequest{
		Id:   temp.GetId(),
		Type: yakit.TypeProject,
	})
	require.NoError(t, err)

	tempBinding := consts.CaptureProjectDatabaseBinding()
	require.NotNil(t, tempBinding.Database)
	require.NotNil(t, tempBinding.ReadDatabase)
	activateWALFiles(t, temp.GetDatabasePath())

	// Omit Type (Type: "") to match legacy/partial callers.
	_, err = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
		Id:            temp.GetId(),
		IsDeleteLocal: true,
	})
	require.NoError(t, err)

	// Both writer and reader handles for the deleted temporary DB must be closed.
	require.Error(t, tempBinding.Database.DB().Ping())
	require.Error(t, tempBinding.ReadDatabase.DB().Ping())

	// Current project must have switched back to [default].
	current, err := client.GetCurrentProjectEx(ctx, &ypb.GetCurrentProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)
	require.Equal(t, int64(defaultProj.ID), current.GetId())
	require.NoError(t, consts.CaptureProjectDatabaseBinding().Database.DB().Ping())

	// DB file and WAL/SHM/journal sidecars must all be gone.
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		require.False(t, utils.FileExists(temp.GetDatabasePath()+suffix), "expected %s to be deleted", temp.GetDatabasePath()+suffix)
	}
	_, err = client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.Error(t, err)
}

func TestServer_DeleteProject_TemporaryProjectAfterSwitchingAway(t *testing.T) {
	client, _, defaultProj := setupIsolatedProjectDeleteEnv(t)
	ctx := context.Background()

	_, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: yakit.TEMPORARY_PROJECT_NAME,
		Description: "temp then switch away",
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)

	temp, err := client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)

	_, err = client.SetCurrentProject(ctx, &ypb.SetCurrentProjectRequest{
		Id:   temp.GetId(),
		Type: yakit.TypeProject,
	})
	require.NoError(t, err)

	tempBinding := consts.CaptureProjectDatabaseBinding()
	require.NotNil(t, tempBinding.Database)
	require.NotNil(t, tempBinding.ReadDatabase)
	activateWALFiles(t, temp.GetDatabasePath())

	// Switch away before deleting temporary project; previously this left
	// previous-generation SQLite handles open and locked .db/-wal/-shm on Windows.
	_, err = client.SetCurrentProject(ctx, &ypb.SetCurrentProjectRequest{
		Id:   int64(defaultProj.ID),
		Type: yakit.TypeProject,
	})
	require.NoError(t, err)
	defaultBinding := consts.CaptureProjectDatabaseBinding()

	_, err = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
		Id:            temp.GetId(),
		IsDeleteLocal: true,
		Type:          yakit.TypeProject,
	})
	require.NoError(t, err)

	// Previous-generation writer and reader handles must be closed, while [default] stays alive.
	require.Error(t, tempBinding.Database.DB().Ping())
	require.Error(t, tempBinding.ReadDatabase.DB().Ping())
	require.NoError(t, defaultBinding.Database.DB().Ping())
	require.NoError(t, defaultBinding.ReadDatabase.DB().Ping())

	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		require.False(t, utils.FileExists(temp.GetDatabasePath()+suffix), "expected %s to be deleted", temp.GetDatabasePath()+suffix)
	}
	_, err = client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.Error(t, err)
}

func TestServer_DeleteProject_TemporaryAlwaysDeletesLocalWhileRegularRespectsFlag(t *testing.T) {
	client, _, _ := setupIsolatedProjectDeleteEnv(t)
	ctx := context.Background()

	_, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: yakit.TEMPORARY_PROJECT_NAME,
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)
	temp, err := client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)
	require.True(t, utils.FileExists(temp.GetDatabasePath()))

	// Even when IsDeleteLocal is false, deleting [temporary] must remove local files.
	_, err = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
		Id:            temp.GetId(),
		IsDeleteLocal: false,
		Type:          yakit.TypeProject,
	})
	require.NoError(t, err)
	require.False(t, utils.FileExists(temp.GetDatabasePath()))

	// Regular projects must still honor IsDeleteLocal: false.
	regResp, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: "keep-local-" + uuid.NewString(),
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)
	regDetail, err := client.QueryProjectDetail(ctx, &ypb.QueryProjectDetailRequest{Id: regResp.GetId()})
	require.NoError(t, err)
	require.True(t, utils.FileExists(regDetail.GetDatabasePath()))
	t.Cleanup(func() {
		_ = consts.DeleteDatabaseFile(regDetail.GetDatabasePath())
	})

	_, err = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
		Id:            regResp.GetId(),
		IsDeleteLocal: false,
		Type:          yakit.TypeProject,
	})
	require.NoError(t, err)
	require.True(t, utils.FileExists(regDetail.GetDatabasePath()))
}

func TestServer_DeleteProject_MainFileFailurePreservesWALAndReopensSentinel(t *testing.T) {
	client, server, defaultProj := setupIsolatedProjectDeleteEnv(t)
	ctx := context.Background()

	folder, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: "folder-" + uuid.NewString(),
		Type:        yakit.TypeFile,
	})
	require.NoError(t, err)

	projName := "reopenable-" + uuid.NewString()
	projResp, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: projName,
		Type:        yakit.TypeProject,
		FolderId:    folder.GetId(),
	})
	require.NoError(t, err)

	detail, err := client.QueryProjectDetail(ctx, &ypb.QueryProjectDetailRequest{Id: projResp.GetId()})
	require.NoError(t, err)
	dbPath := detail.GetDatabasePath()

	const sentinel = "wal-committed-sentinel-must-survive"
	prepareUncheckpointedWALSentinel(t, dbPath, sentinel)

	// Fail ONLY the main .db removal; sidecars (-wal/-shm/-journal) would succeed
	// if DeleteProject mistakenly attempted to remove them after main .db failed.
	server.removeDatabasePath = func(target string) error {
		if consts.SameLocalSQLiteDatabasePath(target, dbPath) {
			return errors.New("simulated sharing violation on main db")
		}
		return os.RemoveAll(target)
	}
	t.Cleanup(func() {
		server.removeDatabasePath = nil
	})

	_, err = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
		Id:            folder.GetId(),
		IsDeleteLocal: true,
		Type:          yakit.TypeProject,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "reopenable")

	// Main .db and its -wal recovery file must both remain untouched on disk.
	require.True(t, utils.FileExists(dbPath), "main .db must still exist")
	require.True(t, utils.FileExists(dbPath+"-wal"), "-wal must NOT be deleted when main .db deletion fails")

	// Both project and parent folder remain active (not pending cleanup).
	projRecord, err := yakit.GetProjectByID(server.GetProfileDatabase(), projResp.GetId())
	require.NoError(t, err)
	require.False(t, yakit.IsProjectPendingCleanup(projRecord))
	_, err = yakit.GetProjectByID(server.GetProfileDatabase(), folder.GetId())
	require.NoError(t, err)

	gotDetail, err := client.QueryProjectDetail(ctx, &ypb.QueryProjectDetailRequest{Id: projResp.GetId()})
	require.NoError(t, err)
	require.Equal(t, projName, gotDetail.GetProjectName())

	// Reopen the preserved project and verify the committed WAL sentinel row is intact!
	_, err = client.SetCurrentProject(ctx, &ypb.SetCurrentProjectRequest{
		Id:   projResp.GetId(),
		Type: yakit.TypeProject,
	})
	require.NoError(t, err)

	var recovered string
	err = consts.GetGormProjectDatabase().Raw("SELECT value FROM wal_sentinel LIMIT 1").Row().Scan(&recovered)
	require.NoError(t, err)
	require.Equal(t, sentinel, recovered)

	// Clear fault injection and delete again: switches back to [default] and cleans everything.
	server.removeDatabasePath = nil
	_, err = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
		Id:            folder.GetId(),
		IsDeleteLocal: true,
		Type:          yakit.TypeProject,
	})
	require.NoError(t, err)

	current, err := client.GetCurrentProjectEx(ctx, &ypb.GetCurrentProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)
	require.Equal(t, int64(defaultProj.ID), current.GetId())
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		require.False(t, utils.FileExists(dbPath+suffix), "expected %s to be deleted", dbPath+suffix)
	}
	_, err = yakit.GetProjectByIDUnscoped(server.GetProfileDatabase(), projResp.GetId())
	require.Error(t, err)
	_, err = yakit.GetProjectByIDUnscoped(server.GetProfileDatabase(), folder.GetId())
	require.Error(t, err)
}

func TestServer_DeleteProject_SidecarFailureMarksPendingCleanupNotReopenable(t *testing.T) {
	client, server, defaultProj := setupIsolatedProjectDeleteEnv(t)
	ctx := context.Background()

	projName := "pending-cleanup-" + uuid.NewString()
	projResp, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: projName,
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)

	detail, err := client.QueryProjectDetail(ctx, &ypb.QueryProjectDetailRequest{Id: projResp.GetId()})
	require.NoError(t, err)
	dbPath := detail.GetDatabasePath()
	prepareUncheckpointedWALSentinel(t, dbPath, "sidecar-pending-row")
	require.NoError(t, os.WriteFile(dbPath+"-shm", []byte("shm"), 0o600))

	walPath := dbPath + "-wal"
	// Main .db and -shm succeed; ONLY -wal fails.
	server.removeDatabasePath = func(target string) error {
		if consts.SameLocalSQLiteDatabasePath(target, walPath) {
			return errors.New("simulated sharing violation on wal sidecar")
		}
		return os.RemoveAll(target)
	}
	t.Cleanup(func() {
		server.removeDatabasePath = nil
	})

	_, err = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
		Id:            projResp.GetId(),
		IsDeleteLocal: true,
		Type:          yakit.TypeProject,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "not reopenable")
	require.Contains(t, err.Error(), "pending cleanup")

	// Main .db and -shm are gone; only locked -wal remains.
	require.False(t, utils.FileExists(dbPath), "main .db should already be deleted")
	require.False(t, utils.FileExists(dbPath+"-shm"), "unlocked -shm should be deleted")
	require.True(t, utils.FileExists(walPath), "locked -wal should still remain")

	// Active lookup fails, while unscoped lookup shows pending-cleanup state.
	_, err = yakit.GetProjectByID(server.GetProfileDatabase(), projResp.GetId())
	require.Error(t, err)
	unscopedProj, err := yakit.GetProjectByIDUnscoped(server.GetProfileDatabase(), projResp.GetId())
	require.NoError(t, err)
	require.True(t, yakit.IsProjectPendingCleanup(unscopedProj))

	// Hidden from GetProjects list.
	listResp, err := client.GetProjects(ctx, &ypb.GetProjectsRequest{Type: yakit.TypeProject})
	require.NoError(t, err)
	for _, item := range listResp.GetProjects() {
		require.NotEqual(t, projResp.GetId(), item.GetId(), "pending-cleanup project must not appear in project list")
	}

	// QueryProjectDetail and SetCurrentProject must explicitly reject reopening,
	// without mutating current project or recreating an empty .db file next to stale -wal.
	_, err = client.QueryProjectDetail(ctx, &ypb.QueryProjectDetailRequest{Id: projResp.GetId()})
	require.Error(t, err)
	require.Contains(t, err.Error(), "pending sidecar cleanup")

	_, err = client.SetCurrentProject(ctx, &ypb.SetCurrentProjectRequest{
		Id:   projResp.GetId(),
		Type: yakit.TypeProject,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "cannot be reopened")
	require.False(t, utils.FileExists(dbPath), "failed reopen must NOT recreate an empty main .db")

	current, err := client.GetCurrentProjectEx(ctx, &ypb.GetCurrentProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)
	require.Equal(t, int64(defaultProj.ID), current.GetId())

	// Pending-cleanup record must not block creating a new project with the same name.
	recreated, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: projName,
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
			Id:            recreated.GetId(),
			IsDeleteLocal: true,
			Type:          yakit.TypeProject,
		})
	})

	// Clear sidecar fault and retry DeleteProject (even with IsDeleteLocal: false):
	// remaining -wal is removed and the pending-cleanup row is permanently purged.
	server.removeDatabasePath = nil
	_, err = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
		Id:            projResp.GetId(),
		IsDeleteLocal: false,
		Type:          yakit.TypeProject,
	})
	require.NoError(t, err)
	require.False(t, utils.FileExists(walPath), "retry must remove remaining -wal sidecar")
	_, err = yakit.GetProjectByIDUnscoped(server.GetProfileDatabase(), projResp.GetId())
	require.Error(t, err, "pending-cleanup row must be physically deleted after sidecar cleanup succeeds")

	// Newly created project with the same name remains intact and never collided onto old sidecar path.
	recreatedDetail, err := client.QueryProjectDetail(ctx, &ypb.QueryProjectDetailRequest{Id: recreated.GetId()})
	require.NoError(t, err)
	require.Equal(t, projName, recreatedDetail.GetProjectName())
	require.False(t, consts.SameLocalSQLiteDatabasePath(dbPath, recreatedDetail.GetDatabasePath()))
	require.True(t, utils.FileExists(recreatedDetail.GetDatabasePath()))
}
