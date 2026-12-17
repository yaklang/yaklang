package yakgrpc

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/utils/bufpipe"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/gmsm/sm4"
	"github.com/yaklang/yaklang/common/gmsm/sm4/padding"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/model"

	"github.com/pkg/errors"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/go-funk"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/encoding/protowire"

	_ "github.com/mattn/go-sqlite3"
)

var currentProjectMutex = new(sync.Mutex)

func (s *Server) SetCurrentProject(ctx context.Context, req *ypb.SetCurrentProjectRequest) (*ypb.Empty, error) {
	currentProjectMutex.Lock()
	defer currentProjectMutex.Unlock()
	if req.Type == "" { // empty is older front-end default,
		req.Type = yakit.TypeProject
	}

	if req.GetId() <= 0 {
		switch req.GetType() {
		case yakit.TypeProject:
			s.stopAIReActScheduler()
			if err := s.retireReActSessionRuntime(ctx); err != nil {
				return nil, utils.Errorf("stop AI ReAct runtime before closing project: %s", err)
			}
			_ = consts.CloseCurrentProjectDatabase()
		case yakit.TypeSSAProject:
			_ = consts.CloseCurrentSSAProjectDatabase()
		default:
			return nil, utils.Errorf("invalid project type: %s", req.GetType())
		}
		return &ypb.Empty{}, nil
	}

	db := s.GetProfileDatabase()
	if unscopedProj, unscopedErr := yakit.GetProjectByIDUnscoped(db, req.GetId()); unscopedErr == nil && yakit.IsProjectPendingCleanup(unscopedProj) {
		return nil, utils.Errorf("project[%d] main database has been deleted (pending sidecar cleanup) and cannot be reopened", req.GetId())
	}
	var proj *schema.Project
	err := utils.AttemptWithDelay(5, 100*time.Millisecond, func() error {
		got, getErr := model.GetProjectById(db, req.GetId())
		if getErr != nil {
			return getErr
		}
		proj = got
		return nil
	})
	if err != nil {
		initErr := yakit.InitializingProjectDatabase()
		if initErr != nil {
			log.Errorf("init db failed: %s", initErr)
		}
		return nil, utils.Errorf("cannot fetch project: %s", err)
	}
	if normalizeProjectType(proj.Type) != req.GetType() {
		return nil, utils.Errorf("type not match %s vs want[%s]", proj.Type, req.GetType())
	}

	path := proj.DatabasePath
	// 懒修复：如果数据库文件不存在，尝试按文件名在预期目录中查找（先校验文件可用再更新 is_current_project）
	isRemoteDSN := req.GetType() == yakit.TypeSSAProject && path != "" && consts.ResolveLocalSQLiteDatabasePath(path) == ""
	if !isRemoteDSN && !utils.FileExists(path) {
		if repaired, ok := yakit.RepairProjectDatabasePath(db, proj); ok {
			path = repaired
		} else {
			return nil, utils.Errorf("project database file not found: %s", path)
		}
	}

	err = yakit.SetCurrentProjectById(db, req.GetId())
	if err != nil {
		err := yakit.InitializingProjectDatabase()
		if err != nil {
			log.Errorf("init db failed: %s", err)
		}
		return &ypb.Empty{}, err
	}
	log.Infof("Set project db by grpc: %s", path)
	switch req.GetType() {
	case yakit.TypeProject:
		s.stopAIReActScheduler()
		if stopErr := s.retireReActSessionRuntime(ctx); stopErr != nil {
			return nil, utils.Errorf("stop AI ReAct runtime before switching project: %s", stopErr)
		}
		consts.SetDefaultYakitProjectDatabaseName(path)
		err = consts.SetGormProjectDatabase(path)
		if err == nil {
			if repairErr := yakit.RepairWebFuzzerLiveCache(consts.GetGormProjectDatabase()); repairErr != nil {
				log.Warnf("repair web fuzzer live cache failed: %v", repairErr)
			}
			s.resetReActSessionRuntimeAfterProjectSwitch()
			s.StartAIReActScheduler()
		}
	case yakit.TypeSSAProject:
		raw := path
		consts.SetSSADatabaseInfo(raw)
		err = consts.SetGormSSAProjectDatabaseByInfo(raw)
	}
	return &ypb.Empty{}, err
}

func (s *Server) GetCurrentProject(ctx context.Context, _ *ypb.Empty) (*ypb.ProjectDescription, error) {
	return s.GetCurrentProjectEx(ctx, &ypb.GetCurrentProjectExRequest{Type: yakit.TypeProject})
}

func (s *Server) GetCurrentProjectEx(ctx context.Context, req *ypb.GetCurrentProjectExRequest) (*ypb.ProjectDescription, error) {
	currentProjectMutex.Lock()
	defer currentProjectMutex.Unlock()

	db := s.GetProfileDatabase()
	proj, err := yakit.GetCurrentProject(db, req.GetType())
	if err != nil {
		return nil, utils.Errorf("cannot fetch current project")
	}
	return model.ToProjectGRPCModel(proj, consts.GetGormProfileDatabase()), nil
}

func (s *Server) GetProjects(ctx context.Context, req *ypb.GetProjectsRequest) (*ypb.GetProjectsResponse, error) {
	if req.FrontendType == "" {
		req.FrontendType = yakit.TypeProject
	}
	paging, data, err := yakit.QueryProject(s.GetProfileDatabase(), req)
	if err != nil {
		return nil, err
	}
	total, _ := yakit.QueryProjectTotal(s.GetProfileDatabase(), req)
	return &ypb.GetProjectsResponse{
		Projects: funk.Map(data, func(i *schema.Project) *ypb.ProjectDescription {
			return model.ToProjectGRPCModel(i, consts.GetGormProfileDatabase())
		}).([]*ypb.ProjectDescription),
		Pagination:   req.GetPagination(),
		Total:        int64(paging.TotalRecord),
		TotalPage:    int64(paging.Page),
		ProjectToTal: int64(total.TotalRecord),
	}, nil
}

var encryptProjectMagic = []byte{0xff, 0xff, 0xff, 0xff}

func (s *Server) NewProject(ctx context.Context, req *ypb.NewProjectRequest) (*ypb.NewProjectResponse, error) {
	if req.Type == "" {
		return nil, utils.Errorf("type is empty")
	}
	name := req.GetProjectName() // maybe project or folder name
	if err := yakit.CheckInvalidProjectName(name); err != nil {
		return nil, err
	}

	// check is default project
	if CheckDefault(req.GetProjectName(), req.GetType(), req.GetFolderId(), req.GetChildFolderId()) {
		return nil, utils.Errorf("cannot use this builtin name: %s", yakit.INIT_DATABASE_RECORD_NAME)
	}

	// check this name exist
	pro, _ := yakit.GetProjectByWhere(s.GetProfileDatabase(), req.GetProjectName(), req.GetFolderId(), req.GetChildFolderId(), req.GetType(), req.GetId())
	subTaskId := req.GetOnlineSubTaskID()
	if pro != nil {
		if subTaskId == "" {
			return nil, utils.Errorf("Project or directory name can not be duplicated in the same directory")
		}
		if pro.IsCurrentProject {
			return nil, utils.Errorf("project is underway")
		}
		err := consts.DeleteDatabaseFile(pro.DatabasePath)
		if err != nil {
			log.Errorf("delete local database error: %v", err)
		}
		err = yakit.DeleteProjectById(s.GetProfileDatabase(), int64(pro.ID))
		if err != nil {
			log.Errorf("delete project error: %v", err)
		}
	}

	// create project database
	databasePath := req.GetDatabase()
	createdDatabaseFile := false
	if databasePath == "" {
		var err error
		databasePath, err = yakit.CreateProjectFile(name, req.GetType())
		if err != nil {
			return nil, utils.Errorf("create project file failed: %v", err)
		}
		createdDatabaseFile = true
	}
	// create project in profile database
	projectData := &schema.Project{
		ProjectName:     req.GetProjectName(),
		Description:     req.GetDescription(),
		DatabasePath:    databasePath,
		Type:            req.Type,
		FolderID:        req.FolderId,
		ChildFolderID:   req.ChildFolderId,
		OnlineSubTaskId: subTaskId,
	}
	if req.ExternalProjectCode != "" {
		projectData.ExternalProjectCode = req.ExternalProjectCode
	}
	if req.ExternalModule != "" {
		projectData.ExternalModule = req.ExternalModule
	}

	// create
	// insert database row
	db := s.GetProfileDatabase()
	if db = db.Create(&projectData); db.Error != nil {
		if createdDatabaseFile && databasePath != "" {
			if cleanupErr := consts.DeleteDatabaseFile(databasePath); cleanupErr != nil {
				log.Errorf("delete local database error: %v", cleanupErr)
			}
		}
		if yakit.IsUniqueConstraintError(db.Error) {
			return nil, utils.Error("Project or directory name can not be duplicated in the same directory")
		}
		return nil, db.Error
	}

	return &ypb.NewProjectResponse{Id: int64(projectData.ID), ProjectName: req.GetProjectName()}, nil
}

func (s *Server) UpdateProject(ctx context.Context, req *ypb.NewProjectRequest) (*ypb.NewProjectResponse, error) {
	if req.Type == "" {
		return nil, utils.Errorf("type is empty")
	}
	name := req.GetProjectName() // maybe project or folder name
	if err := yakit.CheckInvalidProjectName(name); err != nil {
		return nil, err
	}

	// create file
	pathName, err := yakit.CreateProjectFile(name, req.GetType())
	if err != nil {
		return nil, utils.Errorf("create project file failed: %v", err)
	}

	if CheckDefault(req.GetProjectName(), req.GetType(), req.GetFolderId(), req.GetChildFolderId()) {
		return nil, utils.Errorf("cannot use this builtin name: %s", yakit.INIT_DATABASE_RECORD_NAME)
	}

	// check this name exist (exclude current project)
	pro, _ := yakit.GetProjectByWhere(s.GetProfileDatabase(), req.GetProjectName(), req.GetFolderId(), req.GetChildFolderId(), req.GetType(), req.GetId())
	if pro != nil {
		return nil, utils.Error("Project or directory name can not be duplicated in the same directory")
	}

	oldPro, err := yakit.GetProjectByID(s.GetProfileDatabase(), req.GetId())
	if err != nil {
		return nil, utils.Errorf("update row not exist: %v", err)
	}

	// if type=file old.databasePath = pathName = ""
	if oldPro.DatabasePath != pathName {
		err = os.Rename(oldPro.DatabasePath, pathName)
		if err != nil {
			return nil, errors.Errorf("rename %s to %s error: %v", oldPro.DatabasePath, pathName, err)
		}
	}

	projectData := schema.Project{
		ProjectName:         req.GetProjectName(),
		Description:         req.GetDescription(),
		DatabasePath:        pathName,
		Type:                req.Type,
		FolderID:            req.FolderId,
		ChildFolderID:       req.ChildFolderId,
		ExternalProjectCode: req.ExternalProjectCode,
		ExternalModule:      req.ExternalModule,
	}
	err = yakit.UpdateProject(s.GetProfileDatabase(), req.GetId(), projectData)
	if err != nil {
		return nil, utils.Errorf("update project failed!")
	}

	return &ypb.NewProjectResponse{Id: int64(req.GetId()), ProjectName: req.GetProjectName()}, nil
}

func (s *Server) IsProjectNameValid(ctx context.Context, req *ypb.IsProjectNameValidRequest) (*ypb.Empty, error) {
	if req.GetType() == "" {
		return nil, utils.Error("type is empty")
	}
	if CheckDefault(req.GetProjectName(), req.GetType(), req.GetFolderId(), req.GetChildFolderId()) {
		return nil, utils.Error("[default] cannot be user's db name")
	}
	proj, _ := yakit.GetProject(consts.GetGormProfileDatabase(), req)
	if proj != nil {
		return nil, utils.Errorf("project name: %s is existed", req.GetProjectName())
	}

	if err := yakit.CheckInvalidProjectName(req.GetProjectName()); err != nil {
		return nil, err
	}

	return &ypb.Empty{}, nil
}

func (s *Server) ExportProject(req *ypb.ExportProjectRequest, stream ypb.Yak_ExportProjectServer) error {
	var outputFile string
	feedProgress := func(verbose string, progress float64) {
		stream.Send(&ypb.ProjectIOProgress{
			TargetPath: outputFile,
			Percent:    progress,
			Verbose:    verbose,
		})
	}
	feedProgress("开始导出", 0.1)

	/*path := consts.GetDefaultYakitProjectDatabase(consts.GetDefaultYakitBaseDir())
	if !utils.IsFile(path) {
		feedProgress("导出失败-"+"数据库不存在："+path, 0.9)
		return utils.Errorf("cannot found database file in: %s", path)
	}*/
	if unscopedProj, unscopedErr := yakit.GetProjectByIDUnscoped(s.GetProfileDatabase(), req.GetId()); unscopedErr == nil && yakit.IsProjectPendingCleanup(unscopedProj) {
		feedProgress("导出失败-主数据库已删除（附件待清理）", 0.9)
		return utils.Errorf("project[%d] main database has been deleted (pending sidecar cleanup) and cannot be exported", req.GetId())
	}
	proj, err := model.GetProjectById(s.GetProfileDatabase(), req.GetId())
	if err != nil {
		feedProgress("导出失败-"+"数据库不存在：", 0.9)
		return utils.Errorf("cannot found database file in: %s", err.Error())
	}
	feedProgress("寻找数据文件", 0.3)
	// 懒修复：如果数据库文件不存在，尝试按文件名在预期目录中查找
	dbPath := proj.DatabasePath
	if !utils.FileExists(dbPath) {
		if repaired, ok := yakit.RepairProjectDatabasePath(s.GetProfileDatabase(), proj); ok {
			dbPath = repaired
		} else {
			feedProgress("找不到数据库文件: "+dbPath, 0.4)
			return utils.Errorf("open database failed: file not found: %s", dbPath)
		}
	}
	fp, err := os.Open(dbPath)
	if err != nil {
		feedProgress("找不到数据库文件"+err.Error(), 0.4)
		return utils.Errorf("open database failed: %s", err)
	}
	defer fp.Close()

	/*db := s.GetProfileDatabase()
	proj, err := yakit.GetCurrentProject(db)
	if err != nil {
		feedProgress("无法找到当前数据库："+err.Error(), 0.5)
		return err
	}*/

	suffix := ""
	if req.GetPassword() != "" {
		suffix = ".enc"
	}
	outputFile = yakit.GetExportFile(proj.ProjectName, suffix)
	outFp, err := os.OpenFile(outputFile, os.O_CREATE|os.O_RDWR, 0o666)
	if err != nil {
		feedProgress("打开输出文件失败！", 0.5)
		return err
	}
	defer outFp.Close()

	feedProgress("开始导出项目基本数据", 0.6)

	var ret []byte
	ret = protowire.AppendString(ret, proj.ProjectName)
	ret = protowire.AppendString(ret, proj.Description)
	params := map[string]interface{}{
		"allowPassword": req.GetPassword() != "",
	}
	raw, _ := json.Marshal(params)
	ret = protowire.AppendBytes(ret, raw)
	feedProgress("导出项目基本数据成功，开始导出项目数据库", 0.65)

	ctx, cancel := context.WithCancel(context.Background())
	finished := false
	go func() {
		defer func() {
			finished = true
		}()
		var percent float64 = 0.65
		count := 0
		for {
			count++
			select {
			case <-ctx.Done():
				return
			default:
				nowPercent := percent + float64(count)*0.01
				if nowPercent > 0.93 {
					return
				}
				feedProgress("", nowPercent)
				time.Sleep(time.Second)
			}
		}
	}()

	projectReader := io.MultiReader(bytes.NewBuffer(ret), bufio.NewReader(fp))
	fileWriter := gzip.NewWriter(outFp)
	if req.GetPassword() != "" {
		outFp.Write(encryptProjectMagic)
		feedProgress("开始加密数据库... SM4-GCM", 0)
		key := codec.PKCS7Padding([]byte(req.GetPassword()))
		iv := key[:sm4.BlockSize]
		_, err = sm4.Sm4GCMEncryptStream(key, iv, nil, projectReader, fileWriter, padding.NewPKCSPaddingReader)
		if err != nil {
			feedProgress("加密数据库失败/压缩写入项目文件失败:"+err.Error(), 0.97)
			cancel()
			return err
		}
	} else {
		_, err = io.Copy(fileWriter, projectReader)
		if err != nil {
			feedProgress("压缩写入项目文件失败:"+err.Error(), 0.97)
			cancel()
			return err
		}
	}
	fileWriter.Flush()
	fileWriter.Close()

	cancel()
	for !finished {
		time.Sleep(300 * time.Millisecond)
	}
	feedProgress("导出成功", 1.0)
	return nil
}

func (s *Server) MigrateLegacyDatabase(ctx context.Context, req *ypb.Empty) (*ypb.Empty, error) {
	err := yakit.MigrateLegacyDatabase()
	if err != nil {
		return nil, err
	}
	return &ypb.Empty{}, nil
}

func (s *Server) ImportProject(req *ypb.ImportProjectRequest, stream ypb.Yak_ImportProjectServer) error {
	feedProgress := func(verbose string, progress float64) {
		stream.Send(&ypb.ProjectIOProgress{
			TargetPath: req.GetProjectFilePath(),
			Percent:    progress,
			Verbose:    utils.EscapeInvalidUTF8Byte([]byte(verbose)), // avoid invalid utf8 byte for grpc
		})
	}
	if req.GetType() == "" {
		req.Type = yakit.TypeProject // default project
	}

	feedProgress("开始导入项目: "+req.GetLocalProjectName(), 0.1)
	path := req.GetProjectFilePath()
	if !utils.IsFile(path) {
		return utils.Errorf("cannot find local project path: %s", path)
	}

	// build reader -------
	feedProgress("打开项目本地文件:"+req.GetProjectFilePath(), 0.2)
	fp, err := os.Open(req.GetProjectFilePath())
	if err != nil {
		feedProgress("打开项目本地文件失败:"+err.Error(), 0.9)
		return err
	}
	defer fp.Close()
	projectReader := bufio.NewReader(fp)
	feedProgress("正在读取项目文件", 0.3)

	if magicNumber, err := projectReader.Peek(len(encryptProjectMagic)); err != nil {
		feedProgress("读取项目文件失败："+err.Error(), 0.9)
		return err
	} else if bytes.Equal(magicNumber, encryptProjectMagic) {
		if req.GetPassword() != "" {
			_, err = projectReader.Discard(len(encryptProjectMagic))
			if err != nil {
				feedProgress("去除加密幻数失败", 0.99)
				return err
			}
		} else {
			feedProgress("需要密码解密项目数据", 0.99)
			return utils.Error("需要密码解密")
		}
	}

	header, err := projectReader.Peek(3)
	if err != nil {
		return utils.Wrapf(err, "peek header failed")
	}

	var DataReader io.Reader
	var isProjectFile bool
	DataReader = projectReader
	if utils.IsGzip(header) { // if gzip , file is project file
		isProjectFile = true
		DataReader, err = gzip.NewReader(projectReader)
		if err != nil {
			return utils.Wrapf(err, "gzip.NewReader fail")
		}
	}

	// build writer -----
	projectName := utils.TrimFileNameExt(filepath.Base(req.GetProjectFilePath()))
	description := ""
	paramsBytes := make([]byte, 0)
	tempFp, err := os.OpenFile(filepath.Join(consts.GetDefaultYakitProjectsDir(), uuid.NewString()), os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		feedProgress("创建临时文件失败："+err.Error(), 0.99)
		return err
	}

	tempFileWriter := bufio.NewWriter(tempFp) // use bufio to improve performance, need separate var to flush before close
	var importProjectWriter io.Writer
	importProjectWriter = tempFileWriter
	if isProjectFile { // Project file should read Proto data
		tryGetProtoData := func(rawBytes []byte) ([]byte, int, bool) {
			data, n := protowire.ConsumeBytes(rawBytes)
			if data != nil && n > 0 {
				return data, n, true
			}
			return nil, 0, false
		}
		importProjectWriter = bufpipe.NewPerHandlerWriter(importProjectWriter, func(i []byte) ([]byte, bool) {
			var n = 0
			var data []byte
			var ok bool
			if data, n, ok = tryGetProtoData(i); !ok {
				return nil, false
			}
			i = i[n:]
			projectName = string(data)
			if data, n, ok = tryGetProtoData(i); !ok {
				return nil, false
			}
			i = i[n:]
			description = string(data)
			if data, n, ok = tryGetProtoData(i); !ok {
				return nil, false
			}
			paramsBytes = data
			return i[n:], true
		})
	}

	feedProgress("正在解压数据库", 0.4)
	if req.GetPassword() != "" {
		feedProgress("解压完成，正在解密数据库", 0.43)
		key := codec.PKCS7Padding([]byte(req.GetPassword()))
		iv := key[:sm4.BlockSize]
		_, err = sm4.Sm4GCMDecryptStream(key, iv, nil, DataReader, importProjectWriter, padding.NewPKCSPaddingWriter)
		if err != nil {
			feedProgress("写入(解密)数据库失败:"+err.Error(), 0.97)
			return err
		}
	} else {
		_, err = io.Copy(importProjectWriter, DataReader)
		if err != nil {
			feedProgress("写入数据库失败:"+err.Error(), 0.97)
			return err
		}
	}
	tempFileWriter.Flush()
	tempFp.Close()

	params := make(map[string]interface{})
	json.Unmarshal(paramsBytes, &params)
	if params != nil && len(params) > 0 {
		// handle params
	}

	feedProgress(fmt.Sprintf(
		"读取项目基本信息，原始项目名「%v」，描述信息：%v",
		projectName, description,
	), 0.5)

	if req.GetLocalProjectName() != "" {
		projectName = req.GetLocalProjectName()
	}

	if projectName == "[default]" {
		projectName = "_default_"
	}

	_, err = s.IsProjectNameValid(stream.Context(), &ypb.IsProjectNameValidRequest{ProjectName: projectName, Type: req.GetType()})
	if err != nil {
		projectName = projectName + fmt.Sprintf("_%v", utils.RandStringBytes(6))
		_, err := s.IsProjectNameValid(stream.Context(), &ypb.IsProjectNameValidRequest{ProjectName: projectName, Type: req.GetType()})
		if err != nil {
			feedProgress("创建新的项目失败："+projectName+"："+err.Error(), 0.9)
			return utils.Errorf("cannot valid project name: %s", err)
		}
	}
	feedProgress("创建新的项目："+projectName, 0.6)

	fileName, err := yakit.CreateProjectFile(projectName, req.GetType())
	if err != nil {
		feedProgress("创建新数据库失败："+err.Error(), 0.9)
		return err
	}
	err = os.Rename(tempFp.Name(), fileName)
	if err != nil {
		feedProgress("创建新数据库失败："+err.Error(), 0.9)
		return err
	}

	feedProgress("创建项目："+projectName, 0.7)
	proj := &schema.Project{
		ProjectName:   projectName,
		Description:   description,
		DatabasePath:  fileName,
		FolderID:      req.FolderId,
		ChildFolderID: req.GetChildFolderId(),
		Type:          req.GetType(),
	}
	err = yakit.CreateOrUpdateProject(s.GetProfileDatabase(), projectName, req.FolderId, req.ChildFolderId, req.GetType(), proj)
	if err != nil {
		feedProgress("创建项目数据失败："+err.Error(), 0.9)
		return err
	}
	feedProgress("导入项目成功", 1.0)
	return nil
}

func normalizeProjectType(typ string) string {
	if typ == "" {
		return yakit.TypeProject
	}
	return typ
}

func CheckDefault(ProjectName, Type string, FolderId, ChildFolderId int64) bool {
	typ := normalizeProjectType(Type)
	if ProjectName == yakit.INIT_DATABASE_RECORD_NAME && //  default name
		(typ == yakit.TypeProject || typ == yakit.TypeSSAProject) && // yakit/sast project
		FolderId == 0 && ChildFolderId == 0 { // no parent/child folder
		return true
	}
	return false
}

func CheckTemporary(ProjectName, Type string, FolderId, ChildFolderId int64) bool {
	typ := normalizeProjectType(Type)
	if ProjectName == yakit.TEMPORARY_PROJECT_NAME &&
		(typ == yakit.TypeProject || typ == yakit.TypeSSAProject) &&
		FolderId == 0 && ChildFolderId == 0 {
		return true
	}
	return false
}

func (s *Server) DeleteProject(ctx context.Context, req *ypb.DeleteProjectRequest) (*ypb.Empty, error) {
	if req.GetId() <= 0 {
		return &ypb.Empty{}, utils.Error("invalid id")
	}

	//  get delete target programs (include pending-cleanup soft-deleted records so retries finish sidecar removal)
	profileDB := s.GetProfileDatabase()
	db := profileDB.Unscoped().Where(" id = ? or folder_id = ? or child_folder_id = ? ", req.GetId(), req.GetId(), req.GetId())
	projectCh := yakit.YieldProject(db, ctx)
	if projectCh == nil {
		return nil, utils.Error("project is not exist")
	}
	var projects []*schema.Project
	for proj := range projectCh {
		if proj != nil {
			projects = append(projects, proj)
		}
	}
	if len(projects) == 0 {
		return nil, utils.Error("project is not exist")
	}

	var deletable []*schema.Project
	deletableIDs := make(map[uint]bool)
	presentTypes := make(map[string]bool)
	for _, proj := range projects {
		if CheckDefault(proj.ProjectName, proj.Type, proj.FolderID, proj.ChildFolderID) {
			log.Info("[default] cannot be deleted")
			continue
		}
		deletable = append(deletable, proj)
		deletableIDs[proj.ID] = true
		typ := normalizeProjectType(proj.Type)
		if typ == yakit.TypeProject || typ == yakit.TypeSSAProject {
			presentTypes[typ] = true
		}
	}
	if len(deletable) == 0 {
		return &ypb.Empty{}, nil
	}

	defaultDBPathByType := make(map[string]string)
	for _, typ := range []string{yakit.TypeProject, yakit.TypeSSAProject} {
		if !presentTypes[typ] {
			continue
		}
		deletingCurrent := false
		if current, err := yakit.GetCurrentProject(profileDB, typ); err == nil && current != nil {
			for _, proj := range deletable {
				if int64(proj.ID) == int64(current.ID) {
					deletingCurrent = true
					break
				}
			}
		}
		if !deletingCurrent {
			for _, proj := range deletable {
				if normalizeProjectType(proj.Type) != typ {
					continue
				}
				switch typ {
				case yakit.TypeProject:
					if consts.IsCurrentProjectDatabasePath(proj.DatabasePath) {
						deletingCurrent = true
					}
				case yakit.TypeSSAProject:
					if consts.IsCurrentSSAProjectDatabasePath(proj.DatabasePath) {
						deletingCurrent = true
					}
				}
				if deletingCurrent {
					break
				}
			}
		}

		// Switch to [default] BEFORE closing handles so schedulers/runtime retire
		// cleanly and global handles rebind away from the project being deleted.
		if deletingCurrent {
			defaultProg, err := s.GetDefaultProjectEx(ctx, &ypb.GetDefaultProjectExRequest{Type: typ})
			if err != nil {
				return nil, utils.Errorf("get default project err: %v", err)
			}
			defaultDBPathByType[typ] = defaultProg.GetDatabasePath()
			if _, err := s.SetCurrentProject(ctx, &ypb.SetCurrentProjectRequest{Id: defaultProg.Id, Type: typ}); err != nil {
				return nil, utils.Errorf("switch to default project err: %v", err)
			}
		}
	}

	// Delete projects before child folders, and child folders before root folders,
	// so a failed child deletion keeps its parent folder record intact.
	deleteOrderRank := func(p *schema.Project) int {
		if normalizeProjectType(p.Type) != yakit.TypeFile {
			return 0
		}
		if p.FolderID > 0 {
			return 1
		}
		return 2
	}
	sort.SliceStable(deletable, func(i, j int) bool {
		return deleteOrderRank(deletable[i]) < deleteOrderRank(deletable[j])
	})

	failedFolders := make(map[int64]bool)
	markFailedFolders := func(p *schema.Project) {
		if p.FolderID > 0 {
			failedFolders[p.FolderID] = true
		}
		if p.ChildFolderID > 0 {
			failedFolders[p.ChildFolderID] = true
		}
	}

	var deleteErrs []error
	for _, k := range deletable {
		typ := normalizeProjectType(k.Type)
		if typ == yakit.TypeFile && failedFolders[int64(k.ID)] {
			continue
		}

		localPath := ""
		if typ != yakit.TypeFile {
			localPath = consts.ResolveLocalSQLiteDatabasePath(k.DatabasePath)
		}
		if localPath != "" {
			if _, ok := defaultDBPathByType[typ]; !ok {
				if defProj, err := yakit.GetDefaultProject(profileDB, typ); err == nil && defProj != nil {
					defaultDBPathByType[typ] = defProj.DatabasePath
				} else {
					defaultDBPathByType[typ] = ""
				}
			}
			if defPath := defaultDBPathByType[typ]; defPath != "" && consts.SameLocalSQLiteDatabasePath(localPath, defPath) {
				log.Warnf("skip closing/deleting local database for project[%d:%s]: path matches default project (%s)", k.ID, k.ProjectName, localPath)
				localPath = ""
			} else if yakit.HasActiveProjectUsingDatabasePath(profileDB, localPath, deletableIDs) {
				log.Warnf("skip closing/deleting local database for project[%d:%s]: path is owned by another active project (%s)", k.ID, k.ProjectName, localPath)
				localPath = ""
			}
		}

		// Always release all tracked SQLite handles (including previous generations
		// left open across SetCurrentProject) before removing local database files.
		if localPath != "" {
			switch typ {
			case yakit.TypeProject:
				if err := consts.CloseProjectDatabaseByPath(localPath); err != nil {
					log.Warnf("close project database[%s] error: %v", localPath, err)
				}
			case yakit.TypeSSAProject:
				if err := consts.CloseSSAProjectDatabaseByPath(localPath); err != nil {
					log.Warnf("close ssa project database[%s] error: %v", localPath, err)
				}
			}
		}

		isPendingCleanup := yakit.IsProjectPendingCleanup(k)
		shouldDeleteLocal := req.GetIsDeleteLocal() || isPendingCleanup || CheckTemporary(k.ProjectName, typ, k.FolderID, k.ChildFolderID)
		if shouldDeleteLocal && localPath != "" {
			stage, err := s.deleteProjectDatabaseFiles(localPath)
			if err != nil {
				switch stage {
				case consts.DatabaseDeleteStageMainDeletedSidecarPending:
					log.Errorf("delete local database sidecar pending cleanup[%s]: %v", localPath, err)
					if markErr := yakit.MarkProjectPendingCleanup(profileDB, int64(k.ID)); markErr != nil {
						log.Errorf("mark project[%d] pending cleanup error: %v", k.ID, markErr)
					}
					deleteErrs = append(deleteErrs, utils.Errorf(
						"project[%d] main database removed (not reopenable), sidecar files pending cleanup[%s]: %v",
						k.ID, localPath, err,
					))
				default:
					log.Errorf("delete local database error: %v", err)
					if isPendingCleanup {
						deleteErrs = append(deleteErrs, utils.Errorf(
							"project[%d] pending cleanup failed to remove[%s]: %v",
							k.ID, localPath, err,
						))
					} else {
						deleteErrs = append(deleteErrs, utils.Errorf(
							"delete local main database[%s] failed (project kept intact and reopenable): %v",
							localPath, err,
						))
					}
				}
				markFailedFolders(k)
				continue
			}
		}

		if err := yakit.DeleteProjectById(profileDB, int64(k.ID)); err != nil {
			log.Errorf("delete project error: %v", err)
			deleteErrs = append(deleteErrs, utils.Errorf("delete project[%d] failed: %v", k.ID, err))
			markFailedFolders(k)
		}
	}

	if len(deleteErrs) > 0 {
		return nil, utils.JoinErrors(deleteErrs...)
	}
	return &ypb.Empty{}, nil
}

func (s *Server) deleteProjectDatabaseFiles(localPath string) (consts.DatabaseDeleteStage, error) {
	if s != nil && s.removeDatabasePath != nil {
		return consts.DeleteDatabaseFileStagedWithRemover(localPath, s.removeDatabasePath, nil)
	}
	return consts.DeleteDatabaseFileStaged(localPath)
}

func (s *Server) GetDefaultProjectEx(ctx context.Context, req *ypb.GetDefaultProjectExRequest) (*ypb.ProjectDescription, error) {
	proj, err := yakit.GetDefaultProject(s.GetProfileDatabase(), req.GetType())
	if err != nil {
		return nil, utils.Errorf("cannot fetch default project")
	}
	return model.ToProjectGRPCModel(proj, consts.GetGormProfileDatabase()), nil
}
func (s *Server) GetDefaultProject(ctx context.Context, req *ypb.Empty) (*ypb.ProjectDescription, error) {
	return s.GetDefaultProjectEx(ctx, &ypb.GetDefaultProjectExRequest{Type: yakit.TypeProject})
}

func (s *Server) QueryProjectDetail(ctx context.Context, req *ypb.QueryProjectDetailRequest) (*ypb.ProjectDescription, error) {
	var proj *ypb.ProjectDescription
	if req.GetId() > 0 {
		if unscopedProj, unscopedErr := yakit.GetProjectByIDUnscoped(s.GetProfileDatabase(), req.GetId()); unscopedErr == nil && yakit.IsProjectPendingCleanup(unscopedProj) {
			return nil, utils.Errorf("project[%d] main database has been deleted (pending sidecar cleanup) and cannot be reopened", req.GetId())
		}
		proj, err := yakit.GetProjectDetail(s.GetProfileDatabase(), req.GetId())
		if err != nil {
			return nil, utils.Errorf("cannot fetch project")
		}
		return proj.BackGRPCModel(), nil
	}
	return proj, nil
}

func (s *Server) GetTemporaryProjectEx(ctx context.Context, req *ypb.GetTemporaryProjectExRequest) (*ypb.ProjectDescription, error) {
	proj, err := yakit.GetTemporaryProject(s.GetProfileDatabase(), req.GetType())
	if err != nil {
		return nil, utils.Errorf("cannot fetch temporary project")
	}
	return model.ToProjectGRPCModel(proj, consts.GetGormProfileDatabase()), nil
}
func (s *Server) GetTemporaryProject(ctx context.Context, req *ypb.Empty) (*ypb.ProjectDescription, error) {
	return s.GetTemporaryProjectEx(ctx, &ypb.GetTemporaryProjectExRequest{Type: yakit.TypeProject})
}

// SaveTemporaryProjectAsProject 把临时项目另存为一个新项目：复制数据库并创建新记录，
// 临时项目本身保持不变。
//
// 复制使用 VACUUM INTO 做一致性快照，即使临时项目正好是当前项目，
// 也不用关闭活跃的数据库连接。
func (s *Server) SaveTemporaryProjectAsProject(ctx context.Context, req *ypb.SaveTemporaryProjectAsProjectRequest) (*ypb.ProjectDescription, error) {
	typ := req.GetType()
	if typ == "" {
		typ = yakit.TypeProject
	}
	if typ != yakit.TypeProject && typ != yakit.TypeSSAProject {
		return nil, utils.Errorf("invalid project type: %s", typ)
	}

	name := req.GetProjectName()
	if err := yakit.CheckInvalidProjectName(name); err != nil {
		return nil, err
	}
	if name == yakit.INIT_DATABASE_RECORD_NAME || name == yakit.TEMPORARY_PROJECT_NAME {
		return nil, utils.Errorf("cannot use this builtin name: %s", name)
	}

	db := s.GetProfileDatabase()
	temp, err := yakit.GetTemporaryProject(db, typ)
	if err != nil {
		return nil, utils.Errorf("cannot fetch temporary project: %s", err)
	}
	if req.GetId() != 0 && int64(temp.ID) != req.GetId() {
		return nil, utils.Errorf("id %d is not the temporary project (expect %d)", req.GetId(), temp.ID)
	}

	// 同一目录下不允许重名，先做一次快速检查，避免无谓的数据库拷贝。
	if existed, _ := yakit.GetProjectByWhere(db, name, req.GetFolderId(), req.GetChildFolderId(), typ, 0); existed != nil {
		return nil, utils.Error("Project or directory name can not be duplicated in the same directory")
	}

	proj, err := yakit.SaveTemporaryProjectAsProject(ctx, db, int64(temp.ID), name, req.GetDescription(), req.GetFolderId(), req.GetChildFolderId(), typ)
	if err != nil {
		return nil, err
	}
	return model.ToProjectGRPCModel(proj, db), nil
}
