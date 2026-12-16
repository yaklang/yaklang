package yakgrpc

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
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

func TestServer_DeleteProject_ReturnsErrorAndPreservesRecordWhenLocalDeleteFails(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("read-only directory unlink check requires non-root unix")
	}

	client, server, _ := setupIsolatedProjectDeleteEnv(t)
	ctx := context.Background()

	lockedDir := filepath.Join(t.TempDir(), "locked")
	require.NoError(t, os.MkdirAll(lockedDir, 0o700))
	lockedDBPath := filepath.Join(lockedDir, "locked-project.sqlite3.db")
	db, err := consts.CreateProjectDatabase(lockedDBPath)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	folder, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: "folder-" + uuid.NewString(),
		Type:        yakit.TypeFile,
	})
	require.NoError(t, err)

	projResp, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: "locked-" + uuid.NewString(),
		Type:        yakit.TypeProject,
		FolderId:    folder.GetId(),
		Database:    lockedDBPath,
	})
	require.NoError(t, err)

	// Make directory read-only so unlinking lockedDBPath fails.
	require.NoError(t, os.Chmod(lockedDir, 0o500))
	t.Cleanup(func() {
		_ = os.Chmod(lockedDir, 0o700)
	})

	_, err = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
		Id:            folder.GetId(),
		IsDeleteLocal: true,
		Type:          yakit.TypeProject,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "delete local database")

	// Both the failed project and its parent folder must remain in profile DB for retry.
	_, err = yakit.GetProjectByID(server.GetProfileDatabase(), projResp.GetId())
	require.NoError(t, err)
	_, err = yakit.GetProjectByID(server.GetProfileDatabase(), folder.GetId())
	require.NoError(t, err)
	require.True(t, utils.FileExists(lockedDBPath))

	// Restore directory permission and retry: deletion now succeeds cleanly.
	require.NoError(t, os.Chmod(lockedDir, 0o700))
	_, err = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
		Id:            folder.GetId(),
		IsDeleteLocal: true,
		Type:          yakit.TypeProject,
	})
	require.NoError(t, err)
	_, err = yakit.GetProjectByID(server.GetProfileDatabase(), projResp.GetId())
	require.Error(t, err)
	_, err = yakit.GetProjectByID(server.GetProfileDatabase(), folder.GetId())
	require.Error(t, err)
	require.False(t, utils.FileExists(lockedDBPath))
}
