package yakgrpc

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/davecgh/go-spew/spew"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestServer_UpdateProject_DuplicateName(t *testing.T) {
	client, err := NewLocalClient()
	require.NoError(t, err)

	nameA := uuid.NewString()
	nameB := uuid.NewString()
	pjcA, err := client.NewProject(context.Background(), &ypb.NewProjectRequest{
		ProjectName:   nameA,
		Description:   "project-a",
		Type:          yakit.TypeProject,
		ChildFolderId: 0,
		FolderId:      0,
	})
	require.NoError(t, err)
	pjcB, err := client.NewProject(context.Background(), &ypb.NewProjectRequest{
		ProjectName:   nameB,
		Description:   "project-b",
		Type:          yakit.TypeProject,
		ChildFolderId: 0,
		FolderId:      0,
	})
	require.NoError(t, err)
	defer func() {
		_, _ = client.DeleteProject(context.Background(), &ypb.DeleteProjectRequest{Id: pjcA.Id, IsDeleteLocal: true})
		_, _ = client.DeleteProject(context.Background(), &ypb.DeleteProjectRequest{Id: pjcB.Id, IsDeleteLocal: true})
	}()

	_, err = client.UpdateProject(context.Background(), &ypb.NewProjectRequest{
		Id:            pjcB.Id,
		ProjectName:   nameA,
		Description:   "rename-to-duplicate",
		Type:          yakit.TypeProject,
		ChildFolderId: 0,
		FolderId:      0,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicated")
}

func TestServer_UpdateProject(t *testing.T) {
	client, err := NewLocalClient()
	require.NoError(t, err)
	u := uuid.New()
	pjc, err := client.NewProject(context.Background(), &ypb.NewProjectRequest{
		ProjectName:   u.String(),
		Description:   "hello",
		Type:          yakit.TypeProject,
		ChildFolderId: 0,
		FolderId:      0,
	})
	require.NoError(t, err)

	want := uuid.NewString()
	_, err = client.UpdateProject(context.Background(), &ypb.NewProjectRequest{
		Id:            pjc.Id,
		ProjectName:   u.String(),
		Description:   want,
		Type:          yakit.TypeProject,
		ChildFolderId: 0,
		FolderId:      0,
	})
	require.NoError(t, err)
	detail, err := client.QueryProjectDetail(context.Background(), &ypb.QueryProjectDetailRequest{Id: pjc.Id})
	require.NoError(t, err)
	assert.Equal(t, want, detail.Description)
	_, err = client.DeleteProject(context.Background(), &ypb.DeleteProjectRequest{Id: pjc.Id, IsDeleteLocal: true})
	require.NoError(t, err)
}

func TestServer_TestSSAProject(t *testing.T) {
	client, err := NewLocalClient()
	require.NoError(t, err)

	// create project
	projectName := uuid.NewString()
	project, err := client.NewProject(context.Background(), &ypb.NewProjectRequest{
		ProjectName: projectName,
		Description: "Test SSA Project",
		Type:        yakit.TypeSSAProject,
	})
	require.NoError(t, err)
	require.NotNil(t, project)

	// get current project
	currentProject, err := client.GetCurrentProjectEx(context.Background(), &ypb.GetCurrentProjectExRequest{Type: yakit.TypeSSAProject})
	require.NoError(t, err)
	require.NotNil(t, currentProject)
	require.Greater(t, currentProject.Id, int64(0))
	t.Cleanup(func() {
		_, err := client.SetCurrentProject(context.Background(), &ypb.SetCurrentProjectRequest{
			Id: currentProject.Id, Type: yakit.TypeSSAProject,
		})
		require.NoError(t, err)
	})

	// get default project
	defaultProject, err := client.GetDefaultProjectEx(context.Background(), &ypb.GetDefaultProjectExRequest{Type: yakit.TypeSSAProject})
	require.NoError(t, err)
	require.NotNil(t, defaultProject)
	require.Greater(t, defaultProject.Id, int64(0))
	require.Equal(t, defaultProject.Type, yakit.TypeSSAProject)

	// get project by id
	projectDetail, err := client.QueryProjectDetail(context.Background(), &ypb.QueryProjectDetailRequest{Id: project.Id})
	require.NoError(t, err)
	require.Equal(t, projectName, projectDetail.ProjectName)

	// set current project

	// test set ssa-project for current yak-project // should fail
	_, err = client.SetCurrentProject(context.Background(), &ypb.SetCurrentProjectRequest{
		Id: project.Id,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "type not match")
	// set current project
	_, err = client.SetCurrentProject(context.Background(), &ypb.SetCurrentProjectRequest{
		Id:   project.Id,
		Type: yakit.TypeSSAProject,
	})
	require.NoError(t, err)

	// check current project
	newCurrentProject, err := client.GetCurrentProjectEx(context.Background(), &ypb.GetCurrentProjectExRequest{Type: yakit.TypeSSAProject})
	require.NoError(t, err)
	require.Equal(t, project.Id, newCurrentProject.Id)

	// delete project
	_, err = client.DeleteProject(context.Background(), &ypb.DeleteProjectRequest{
		Id:            project.Id,
		Type:          yakit.TypeSSAProject,
		IsDeleteLocal: true,
	})
	require.NoError(t, err)

	// check current project is default
	afterDeleteCurrent, err := client.GetCurrentProjectEx(context.Background(), &ypb.GetCurrentProjectExRequest{Type: yakit.TypeSSAProject})
	require.NoError(t, err)
	require.Equal(t, defaultProject.Id, afterDeleteCurrent.Id)
	// The metadata and live database must both switch before deleting the file.
	require.Equal(t, defaultProject.DatabasePath, consts.SSA_PROJECT_DB_RAW)

	// check file is deleted
	// check projectDetail.DatabasePath  file exist
	info, err := os.Stat(projectDetail.DatabasePath)
	require.Error(t, err)
	require.True(t, os.IsNotExist(err))
	_ = info
}

func TestServer_Project_ExportAndImportProject(t *testing.T) {
	client, err := NewLocalClient()
	require.NoError(t, err)
	ctx := utils.TimeoutContext(20 * time.Second) // set timeout
	token := utils.RandStringBytes(10)
	newProjectResp, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName:   token,
		Description:   "hello",
		Type:          yakit.TypeProject,
		ChildFolderId: 0,
		FolderId:      0,
	})
	require.NoError(t, err)
	defer func() {
		yakit.DeleteProjectByProjectName(consts.GetGormProfileDatabase(), token)
	}()

	t.Run("export project and import project (encrypt type)", func(t *testing.T) {
		passwd := utils.RandStringBytes(10)
		exportStream, err := client.ExportProject(ctx, &ypb.ExportProjectRequest{
			ProjectName: token,
			Password:    passwd,
			Id:          newProjectResp.Id,
		})
		require.NoError(t, err)

		exportPath := ""
		for {
			rsp, err := exportStream.Recv()
			if err != nil {
				if !errors.Is(err, io.EOF) {
					t.Fatal(err)
				}
				break
			}
			if rsp.TargetPath != "" {
				exportPath = rsp.TargetPath
			}
			spew.Dump(rsp)
		}

		newProjectName := utils.RandStringBytes(10)
		importStream, err := client.ImportProject(ctx, &ypb.ImportProjectRequest{
			ProjectFilePath:  exportPath,
			Password:         passwd,
			LocalProjectName: newProjectName,
		})
		require.NoError(t, err)

		for {
			rsp, err := importStream.Recv()
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				t.Fatal(err)
			}
			spew.Dump(rsp)
		}

		newProject, err := yakit.GetProjectByName(consts.GetGormProfileDatabase(), newProjectName)
		require.NoError(t, err)
		require.Equal(t, newProject.ProjectName, newProjectName)
		defer func() {
			yakit.DeleteProjectByProjectName(consts.GetGormProfileDatabase(), newProjectName)
		}()

		_, err = gorm.Open(consts.SQLite, newProject.DatabasePath) // check db whether it is damaged
		require.NoError(t, err)
	})

	t.Run("import project (unencrypt type)", func(t *testing.T) {
		exportStream, err := client.ExportProject(ctx, &ypb.ExportProjectRequest{
			ProjectName: token,
			Id:          newProjectResp.Id,
		})
		require.NoError(t, err)

		exportPath := ""
		for {
			rsp, err := exportStream.Recv()
			if err != nil {
				if !errors.Is(err, io.EOF) {
					t.Fatal(err)
				}
				break
			}
			if rsp.TargetPath != "" {
				exportPath = rsp.TargetPath
			}
			spew.Dump(rsp)
		}

		newProjectName := utils.RandStringBytes(10)
		importStream, err := client.ImportProject(ctx, &ypb.ImportProjectRequest{
			ProjectFilePath:  exportPath,
			LocalProjectName: newProjectName,
		})
		require.NoError(t, err)

		for {
			rsp, err := importStream.Recv()
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				t.Fatal(err)
			}
			spew.Dump(rsp)
		}

		newProject, err := yakit.GetProjectByName(consts.GetGormProfileDatabase(), newProjectName)
		require.NoError(t, err)
		require.Equal(t, newProject.ProjectName, newProjectName)
		defer func() {
			yakit.DeleteProjectByProjectName(consts.GetGormProfileDatabase(), newProjectName)
		}()

		_, err = gorm.Open(consts.SQLite, newProject.DatabasePath) // check db whether it is damaged
		require.NoError(t, err)
	})

	t.Run("import project DB file", func(t *testing.T) {
		projectInfo, err := yakit.GetProjectByID(consts.GetGormProfileDatabase(), newProjectResp.Id)
		require.NoError(t, err)

		newProjectName := utils.RandStringBytes(10)
		importStream, err := client.ImportProject(ctx, &ypb.ImportProjectRequest{
			ProjectFilePath:  projectInfo.DatabasePath,
			LocalProjectName: newProjectName,
		})
		require.NoError(t, err)

		for {
			rsp, err := importStream.Recv()
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				t.Fatal(err)
			}
			spew.Dump(rsp)
		}

		newProject, err := yakit.GetProjectByName(consts.GetGormProfileDatabase(), newProjectName)
		require.NoError(t, err)
		require.Equal(t, newProject.ProjectName, newProjectName)
		defer func() {
			yakit.DeleteProjectByProjectName(consts.GetGormProfileDatabase(), newProjectName)
		}()

		_, err = gorm.Open(consts.SQLite, newProject.DatabasePath) // check db whether it is damaged
		require.NoError(t, err)
	})

}

func TestServer_Project_DefaultProject(t *testing.T) {
	client, err := NewLocalClient(true)
	require.NoError(t, err)
	token := utils.RandStringBytes(10)
	newProjectResp, err := client.NewProject(context.Background(), &ypb.NewProjectRequest{
		ProjectName: token,
		Description: "hello",
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)
	defer func() {
		yakit.DeleteProjectByProjectName(consts.GetGormProfileDatabase(), token)
	}()

	getDefaultPath := func() *ypb.ProjectDescription {
		projects, err := client.GetProjects(context.Background(), &ypb.GetProjectsRequest{
			Type: yakit.TypeProject,
		})
		require.NoError(t, err)
		log.Info("projects: ", projects)
		for _, project := range projects.Projects {
			if project.GetProjectName() == "[default]" {
				return project
			}
		}
		return nil
	}

	defaultProgram := getDefaultPath()
	require.NotEqual(t, defaultProgram, nil)

	t.Run("set default project", func(t *testing.T) {
		_, err = client.SetCurrentProject(context.Background(), &ypb.SetCurrentProjectRequest{
			Id:   newProjectResp.Id,
			Type: yakit.TypeProject,
		})
		require.NoError(t, err)
		_, err := client.SetCurrentProject(context.Background(), &ypb.SetCurrentProjectRequest{
			Id:   0,
			Type: yakit.TypeProject,
		})
		gotDefault := getDefaultPath()
		gotDefaultPath := gotDefault.DatabasePath
		require.NoError(t, err)

		// set default project for other test
		_, err = client.SetCurrentProject(context.Background(), &ypb.SetCurrentProjectRequest{
			Id:   defaultProgram.Id,
			Type: yakit.TypeProject,
		})
		require.NoError(t, err)
		require.Equal(t, gotDefaultPath, defaultProgram.DatabasePath)
	})

}

func writeSaveAsMarker(dbPath, value string) error {
	db, err := consts.CreateProjectDatabase(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Exec("CREATE TABLE IF NOT EXISTS save_as_marker (value TEXT)").Error; err != nil {
		return err
	}
	return db.Exec("INSERT INTO save_as_marker(value) VALUES (?)", value).Error
}

func readSaveAsMarker(dbPath string) (string, error) {
	db, err := consts.CreateProjectDatabase(dbPath)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var value string
	err = db.Raw("SELECT value FROM save_as_marker LIMIT 1").Row().Scan(&value)
	return value, err
}

func TestServer_SaveTemporaryProjectAsProject(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	client, err := NewLocalClientWithTempDatabase(t)
	require.NoError(t, err)
	ctx := context.Background()

	_, err = client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: yakit.TEMPORARY_PROJECT_NAME,
		Description: "temporary project",
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)

	temp, err := client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)
	require.Equal(t, yakit.TEMPORARY_PROJECT_NAME, temp.GetProjectName())

	// 往临时项目库写一条标记数据，验证另存为确实复制了数据库内容
	require.NoError(t, writeSaveAsMarker(temp.GetDatabasePath(), "copied"))

	// 保留名与 Id 校验
	for _, reserved := range []string{yakit.TEMPORARY_PROJECT_NAME, yakit.INIT_DATABASE_RECORD_NAME} {
		_, err = client.SaveTemporaryProjectAsProject(ctx, &ypb.SaveTemporaryProjectAsProjectRequest{
			Type:        yakit.TypeProject,
			ProjectName: reserved,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "builtin name")
	}
	_, err = client.SaveTemporaryProjectAsProject(ctx, &ypb.SaveTemporaryProjectAsProjectRequest{
		Type:        yakit.TypeProject,
		Id:          temp.GetId() + 1,
		ProjectName: "saved-" + uuid.NewString(),
	})
	require.Error(t, err)
	_, err = client.SaveTemporaryProjectAsProject(ctx, &ypb.SaveTemporaryProjectAsProjectRequest{
		Type:        yakit.TypeProject,
		Id:          -1,
		ProjectName: "saved-" + uuid.NewString(),
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "temporary project")

	newName := "saved-" + uuid.NewString()
	saved, err := client.SaveTemporaryProjectAsProject(ctx, &ypb.SaveTemporaryProjectAsProjectRequest{
		Type:        yakit.TypeProject,
		Id:          temp.GetId(),
		ProjectName: newName,
		Description: "saved from temporary",
	})
	require.NoError(t, err)
	defer func() {
		_, _ = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
			Id:            saved.GetId(),
			IsDeleteLocal: true,
			Type:          yakit.TypeProject,
		})
	}()

	// 新项目是独立的记录和数据库文件
	require.NotEqual(t, temp.GetId(), saved.GetId())
	require.NotEqual(t, temp.GetDatabasePath(), saved.GetDatabasePath())
	require.Equal(t, newName, saved.GetProjectName())
	require.Equal(t, "saved from temporary", saved.GetDescription())
	require.True(t, utils.FileExists(saved.GetDatabasePath()))

	// 临时项目本身保持不变
	stillTemporary, err := client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)
	require.Equal(t, temp.GetId(), stillTemporary.GetId())
	require.Equal(t, temp.GetDatabasePath(), stillTemporary.GetDatabasePath())

	// 数据库内容已被复制
	marker, err := readSaveAsMarker(saved.GetDatabasePath())
	require.NoError(t, err)
	require.Equal(t, "copied", marker)

	// 另存到子目录时，FolderID / ChildFolderID 必须落到新记录上
	folder, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: "folder-" + uuid.NewString(),
		Type:        yakit.TypeFile,
	})
	require.NoError(t, err)
	childFolder, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName:   "child-folder-" + uuid.NewString(),
		Type:          yakit.TypeFile,
		FolderId:      folder.GetId(),
		ChildFolderId: 0,
	})
	require.NoError(t, err)

	subName := "saved-sub-" + uuid.NewString()
	subSaved, err := client.SaveTemporaryProjectAsProject(ctx, &ypb.SaveTemporaryProjectAsProjectRequest{
		Type:          yakit.TypeProject,
		Id:            temp.GetId(),
		ProjectName:   subName,
		Description:   "saved in sub folder",
		FolderId:      folder.GetId(),
		ChildFolderId: childFolder.GetId(),
	})
	require.NoError(t, err)
	defer func() {
		_, _ = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
			Id:            subSaved.GetId(),
			IsDeleteLocal: true,
			Type:          yakit.TypeProject,
		})
	}()
	require.Equal(t, folder.GetId(), subSaved.GetFolderId())
	require.Equal(t, childFolder.GetId(), subSaved.GetChildFolderId())
	subDetail, err := client.QueryProjectDetail(ctx, &ypb.QueryProjectDetailRequest{Id: subSaved.GetId()})
	require.NoError(t, err)
	require.Equal(t, subName, subDetail.GetProjectName())
	require.Equal(t, folder.GetId(), subDetail.GetFolderId())
	require.Equal(t, childFolder.GetId(), subDetail.GetChildFolderId())
	require.Equal(t, folder.GetProjectName(), subDetail.GetFolderName())
	require.Equal(t, childFolder.GetProjectName(), subDetail.GetChildFolderName())
	subMarker, err := readSaveAsMarker(subSaved.GetDatabasePath())
	require.NoError(t, err)
	require.Equal(t, "copied", subMarker)

	// 模拟旧版桌面退出时的临时项目清理：按缓存的临时项目 ID 调通用删除。
	// 它只能删除临时项目，不能误删刚另存出来的正式项目。
	_, err = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
		Id:            temp.GetId(),
		IsDeleteLocal: true,
		Type:          yakit.TypeProject,
	})
	require.NoError(t, err)

	_, err = client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.Error(t, err)

	detail, err := client.QueryProjectDetail(ctx, &ypb.QueryProjectDetailRequest{Id: saved.GetId()})
	require.NoError(t, err)
	require.Equal(t, newName, detail.GetProjectName())
	require.True(t, utils.FileExists(saved.GetDatabasePath()))
}

func TestServer_SaveTemporaryProjectAsProject_ActiveWAL(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	client, err := NewLocalClientWithTempDatabase(t)
	require.NoError(t, err)
	ctx := context.Background()

	_, err = client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: yakit.TEMPORARY_PROJECT_NAME,
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)
	temp, err := client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)

	tempPath := temp.GetDatabasePath()
	require.True(t, utils.FileExists(tempPath))
	srcDB, err := sql.Open(consts.SQLite, tempPath+"?_busy_timeout=10000")
	require.NoError(t, err)
	defer srcDB.Close()
	srcDB.SetMaxOpenConns(1)

	_, err = srcDB.Exec("PRAGMA journal_mode=WAL")
	require.NoError(t, err)
	_, err = srcDB.Exec("PRAGMA wal_autocheckpoint=0")
	require.NoError(t, err)
	_, err = srcDB.Exec("CREATE TABLE IF NOT EXISTS save_as_marker (value TEXT)")
	require.NoError(t, err)
	_, err = srcDB.Exec("INSERT INTO save_as_marker(value) VALUES (?)", "latest-wal")
	require.NoError(t, err)
	require.True(t, utils.FileExists(tempPath+"-wal"), "expected uncheckpointed WAL to exist")

	newName := "saved-wal-" + uuid.NewString()
	saved, err := client.SaveTemporaryProjectAsProject(ctx, &ypb.SaveTemporaryProjectAsProjectRequest{
		Type:        yakit.TypeProject,
		Id:          temp.GetId(),
		ProjectName: newName,
		Description: "saved while WAL is active",
	})
	require.NoError(t, err)
	defer func() {
		_, _ = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
			Id:            saved.GetId(),
			IsDeleteLocal: true,
			Type:          yakit.TypeProject,
		})
	}()

	// 未 checkpoint 的 WAL 数据也必须进入新快照。
	marker, err := readSaveAsMarker(saved.GetDatabasePath())
	require.NoError(t, err)
	require.Equal(t, "latest-wal", marker)

	// 原连接不能被关闭或破坏，仍可继续读写。
	var value string
	require.NoError(t, srcDB.QueryRow("SELECT value FROM save_as_marker LIMIT 1").Scan(&value))
	require.Equal(t, "latest-wal", value)
	_, err = srcDB.Exec("UPDATE save_as_marker SET value = ?", "still-active")
	require.NoError(t, err)
	require.NoError(t, srcDB.QueryRow("SELECT value FROM save_as_marker LIMIT 1").Scan(&value))
	require.Equal(t, "still-active", value)

	tempStillThere, err := client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)
	require.Equal(t, temp.GetId(), tempStillThere.GetId())
	require.Equal(t, tempPath, tempStillThere.GetDatabasePath())
}

func TestServer_SaveTemporaryProjectAsProject_DuplicateName(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	client, err := NewLocalClientWithTempDatabase(t)
	require.NoError(t, err)
	ctx := context.Background()

	_, err = client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: yakit.TEMPORARY_PROJECT_NAME,
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)

	targetName := "dup-" + uuid.NewString()
	dup, err := client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: targetName,
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)
	defer func() {
		_, _ = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
			Id:            dup.GetId(),
			IsDeleteLocal: true,
			Type:          yakit.TypeProject,
		})
	}()

	_, err = client.SaveTemporaryProjectAsProject(ctx, &ypb.SaveTemporaryProjectAsProjectRequest{
		Type:        yakit.TypeProject,
		ProjectName: targetName,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicated")

	// 失败后临时项目仍然可用
	_, err = client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)
}

func TestServer_SaveTemporaryProjectAsProject_Concurrent(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())
	client, err := NewLocalClientWithTempDatabase(t)
	require.NoError(t, err)
	ctx := context.Background()

	_, err = client.NewProject(ctx, &ypb.NewProjectRequest{
		ProjectName: yakit.TEMPORARY_PROJECT_NAME,
		Type:        yakit.TypeProject,
	})
	require.NoError(t, err)

	temp, err := client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)
	require.NoError(t, writeSaveAsMarker(temp.GetDatabasePath(), "copied"))

	// 两个不同的项目名会被 projectNameToFileName 归一化成同一个文件名，
	// 并发另存时不能互相覆盖；同名请求则必须由数据库唯一索引保证只有一个成功。
	base := "race-" + uuid.NewString()
	names := []string{base + "-a", base + "_a"}
	perName := 2

	type result struct {
		name string
		desc *ypb.ProjectDescription
		err  error
	}
	results := make(chan result, len(names)*perName)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, name := range names {
		for i := 0; i < perName; i++ {
			wg.Add(1)
			go func(name string) {
				defer wg.Done()
				<-start
				desc, err := client.SaveTemporaryProjectAsProject(ctx, &ypb.SaveTemporaryProjectAsProjectRequest{
					Type:        yakit.TypeProject,
					Id:          temp.GetId(),
					ProjectName: name,
					Description: "concurrent save",
				})
				results <- result{name: name, desc: desc, err: err}
			}(name)
		}
	}
	close(start)
	wg.Wait()
	close(results)

	succeeded := make(map[string]*ypb.ProjectDescription)
	var failed []result
	successCount := 0
	for r := range results {
		if r.err != nil {
			failed = append(failed, r)
			continue
		}
		require.NotNil(t, r.desc)
		require.NotContains(t, succeeded, r.name, "project %s succeeded more than once", r.name)
		succeeded[r.name] = r.desc
		successCount++
	}

	// 每个项目名恰好成功一次；同名重复请求由唯一索引拒绝
	require.Equal(t, len(names), successCount)
	require.Len(t, succeeded, len(names))
	require.Len(t, failed, len(names)*(perName-1))
	for _, r := range failed {
		require.Error(t, r.err)
		require.Contains(t, r.err.Error(), "duplicated")
	}

	for name, desc := range succeeded {
		// 失败请求的清理不能删掉成功请求的快照
		require.True(t, utils.FileExists(desc.GetDatabasePath()), "project %s snapshot is missing", name)
		marker, err := readSaveAsMarker(desc.GetDatabasePath())
		require.NoError(t, err)
		require.Equal(t, "copied", marker)

		detail, err := client.QueryProjectDetail(ctx, &ypb.QueryProjectDetailRequest{Id: desc.GetId()})
		require.NoError(t, err)
		require.Equal(t, name, detail.GetProjectName())
	}

	// 临时项目本身不受并发另存影响
	tempStillThere, err := client.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
	require.NoError(t, err)
	require.Equal(t, temp.GetId(), tempStillThere.GetId())

	for _, desc := range succeeded {
		_, _ = client.DeleteProject(ctx, &ypb.DeleteProjectRequest{
			Id:            desc.GetId(),
			IsDeleteLocal: true,
			Type:          yakit.TypeProject,
		})
	}
}
