package yakit

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/model"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const (
	INIT_DATABASE_RECORD_NAME = "[default]"
	FolderID                  = 0
	ChildFolderID             = 0
	TypeProject               = "project"     // yakit front
	TypeSSAProject            = "ssa_project" // sast front
	TypeFile                  = "file"        // folder
	TEMPORARY_PROJECT_NAME    = "[temporary]"
	MIGRATE_DATABASE_KEY      = "__migrate_database__"
)

func InitializingProjectDatabase() error {
	profileDB := consts.GetGormProfileDatabase()
	profileDB.Model(&schema.Project{}).RemoveIndex("uix_projects_project_name")

	defaultYakitPath := consts.GetDefaultYakitBaseDir()
	log.Debugf("Yakit base directory: %s", defaultYakitPath)
	homeYakitPath := filepath.Join(utils.GetHomeDirDefault("."), "yakit-projects")
	// 需要迁移所有yakit-projects/projects
	if defaultYakitPath != homeYakitPath && GetKey(profileDB, MIGRATE_DATABASE_KEY) == "" {
		log.Debugf("migrate project database path from %s to %s", homeYakitPath, defaultYakitPath)
		SetKey(profileDB, MIGRATE_DATABASE_KEY, true)
		projCh := YieldProject(profileDB, context.Background())
		for proj := range projCh {
			if proj.ProjectName == "[default]" || !utils.IsSubPath(proj.DatabasePath, homeYakitPath) {
				continue
			}
			filename := filepath.Base(proj.DatabasePath)
			err := UpdateProjectDatabasePath(profileDB, int64(proj.ID), filepath.Join(defaultYakitPath, "projects", filename))
			if err != nil {
				log.Errorf("migrate project %s failed: %s", proj.ProjectName, err)
			}
		}
	}

	updateProject := func(typ string, path string) {
		project, _ := GetDefaultProject(profileDB, typ)
		if project == nil || project.DatabasePath != path {
			if project != nil {
				log.Debugf("migrate default database path from %s to %s", project.DatabasePath, path)
			}
			projectData := &schema.Project{
				ProjectName:   INIT_DATABASE_RECORD_NAME,
				Description:   "默认数据库(~/yakit-projects/***.db): Default Database!",
				DatabasePath:  path,
				FolderID:      FolderID,
				ChildFolderID: ChildFolderID,
				Type:          typ,
			}
			err := CreateOrUpdateProject(profileDB, INIT_DATABASE_RECORD_NAME, FolderID, ChildFolderID, typ, projectData)
			if err != nil {
				log.Errorf("create default database file failed: %s", err)
			}
		}

	}

	// 迁移默认数据库
	// yakit frontend
	defaultProjectPath := consts.GetDefaultYakitProjectDatabase(defaultYakitPath)
	updateProject(TypeProject, defaultProjectPath)
	// sast frontend
	dialect, defaultSSAProjectPath := consts.GetSSADataBaseInfo()
	_ = dialect
	updateProject(TypeSSAProject, defaultSSAProjectPath)

	// 修复因数据库文件被移动而失效的 DatabasePath
	repairProjectDatabasePaths(profileDB)

	return nil
}

func init() {
	// 一开始应该创建一个最基础的数据库
	RegisterPostInitDatabaseFunction(func() error {
		return InitializingProjectDatabase()
	}, "init-project-db")
}

func filterType(db *gorm.DB, typ string) *gorm.DB {
	switch typ {
	case TypeProject: // yakit front
		db = db.Where("type IS NULL or type = ?", TypeProject)
	case TypeSSAProject: // sast front
		db = db.Where("type = ?", TypeSSAProject)
	case TypeFile: // folder
		db = db.Where("type = ?", TypeFile)
	}
	return db
}

func filterFrontendType(db *gorm.DB, typ string) *gorm.DB {
	switch typ {
	case TypeProject, "": // yakit front
		db = db.Where("type != ?", TypeSSAProject)
	case TypeSSAProject: // sast front
		db = db.Where("type != ?", TypeProject)
	}
	return db
}

var projectNameRe = regexp.MustCompile(`(?i)[_a-z0-9\p{Han}][-_0-9a-z \p{Han}]*`)

func projectNameToFileName(s string) string {
	s = strings.ReplaceAll(s, "-", "_")
	return strings.Join(projectNameRe.FindAllString(s, -1), "_")
}

func CheckInvalidProjectName(name string) error {
	if !projectNameRe.MatchString(name) {
		return utils.Errorf("name invalid, should match pattern: %v", projectNameRe.String())
	}
	return nil
}

func GetExportFile(projectName, suffix string) string {
	outputFile := filepath.Join(consts.GetDefaultYakitProjectsDir(),
		"project-"+projectNameToFileName(projectName)+".yakitproject"+suffix)
	return outputFile
}

func closeCreatedProjectDB(db *gorm.DB) {
	if db == nil {
		return
	}
	_ = db.Exec("PRAGMA wal_checkpoint(TRUNCATE);").Error
	if sqlDB := db.DB(); sqlDB != nil {
		_ = sqlDB.Close()
		return
	}
	_ = db.Close()
}

// projectDatabasePath 生成项目数据库文件路径，但不会创建文件。
func projectDatabasePath(name, Type string) (string, error) {
	var dir, prefix string
	switch Type {
	case TypeProject:
		dir, prefix = consts.GetDefaultYakitProjectsDir(), "yakit-project"
	case TypeSSAProject:
		dir, prefix = consts.GetDefaultSSAProjectDir(), "ssa-project"
	case TypeFile:
		return "", nil
	default:
		return "", utils.Errorf("BUG: unknown project type: %v", Type)
	}

	ts := time.Now().Unix()
	base := fmt.Sprintf("%s-%v-%v", prefix, projectNameToFileName(name), ts)
	path := filepath.Join(dir, base+".sqlite3.db")
	// 同一秒内同名创建时避免堆叠/复用已有文件。
	for i := 1; utils.FileExists(path); i++ {
		path = filepath.Join(dir, fmt.Sprintf("%s-%d.sqlite3.db", base, i))
	}
	return path, nil
}

func CreateProjectFile(name, Type string) (string, error) {
	pathName, err := projectDatabasePath(name, Type)
	if err != nil {
		return "", err
	}

	switch Type {
	case TypeProject:
		projectDatabase, err := consts.CreateProjectDatabase(pathName)
		if err != nil {
			return "", utils.Errorf("create project database failed: %s", err)
		}
		closeCreatedProjectDB(projectDatabase)

		return pathName, nil
	case TypeSSAProject:
		ssaProjectDatabase, err := consts.CreateSSAProjectDatabase(consts.SSA_PROJECT_DB_DIALECT, pathName)
		if err != nil {
			return "", utils.Errorf("create ssa project database failed: %s", err)
		}
		closeCreatedProjectDB(ssaProjectDatabase)
		return pathName, nil
	case TypeFile:
		return "", nil
	}
	return "", utils.Errorf("BUG: unknown project type: %v", Type)
}

func CreateOrUpdateProject(db *gorm.DB, name string, folderID, childFolderID int64, Type string, i interface{}) error {
	db = db.Model(&schema.Project{})

	db = db.Where("project_name = ? and (folder_id = ? or folder_id IS NULL) and (child_folder_id = ? or child_folder_id IS NULL )", name, folderID, childFolderID)
	db = filterType(db, Type)
	db = db.Assign(i).FirstOrCreate(&schema.Project{})
	if db.Error != nil {
		return utils.Errorf("create/update Project failed: %s", db.Error)
	}

	return nil
}

func GetProjectByID(db *gorm.DB, id int64) (*schema.Project, error) {
	var req schema.Project
	if db := db.Model(&schema.Project{}).Where("id = ?", id).First(&req); db.Error != nil {
		return nil, utils.Errorf("get Project failed: %s", db.Error)
	}

	return &req, nil
}

func GetProjectByName(db *gorm.DB, name string) (*schema.Project, error) {
	var req schema.Project
	if db := db.Model(&schema.Project{}).Where("project_name = ?", name).First(&req); db.Error != nil {
		return nil, utils.Errorf("get Project failed: %s", db.Error)
	}

	return &req, nil
}

func DeleteProjectByProjectName(db *gorm.DB, name string) error {
	if db := db.Model(&schema.Project{}).Where(
		"project_name = ?", name,
	).Unscoped().Delete(&schema.Project{}); db.Error != nil {
		return db.Error
	}
	return nil
}

func DeleteProjectByUid(db *gorm.DB, id string) error {
	if db := db.Model(&schema.Project{}).Where(
		"uid = ?", id,
	).Unscoped().Delete(&schema.Project{}); db.Error != nil {
		return db.Error
	}
	return nil
}

func QueryProject(db *gorm.DB, params *ypb.GetProjectsRequest) (*bizhelper.Paginator, []*schema.Project, error) {
	db = db.Model(&schema.Project{})
	db = db.Where("deleted_at = '' or deleted_at IS NULL ")
	if params.Pagination == nil {
		params.Pagination = &ypb.Paging{
			Page:    1,
			Limit:   30,
			OrderBy: "updated_at",
			Order:   "desc",
		}
	}
	p := params.Pagination
	if p.GetOrder() == "" {
		p.Order = "desc"
	}
	if p.GetOrderBy() == "" {
		p.OrderBy = "updated_at"
	}
	if params.GetProjectName() != "" {
		db = bizhelper.FuzzQueryStringArrayOrLike(db, "project_name", utils.PrettifyListFromStringSplited(params.GetProjectName(), ","))
	} else {
		if params.FolderId > 0 {
			db = db.Where("folder_id = ? ", params.FolderId)
		} else {
			db = db.Where("folder_id IS NULL or folder_id = false")
		}
		if params.ChildFolderId > 0 {
			db = db.Where("child_folder_id = ?", params.ChildFolderId)
		} else {
			db = db.Where("child_folder_id IS NULL or child_folder_id = false")
		}
	}
	if params.GetAfterUpdatedAt() > 0 {
		db = bizhelper.QueryByTimeRangeWithTimestamp(db, "updated_at", params.GetAfterUpdatedAt(), time.Now().Add(10*time.Minute).Unix())
	}
	db = filterType(db, params.Type)
	db = filterFrontendType(db, params.FrontendType)
	db = db.Where(" NOT (project_name = ? AND folder_id = false AND child_folder_id = false AND type = 'project' )", TEMPORARY_PROJECT_NAME)
	db = bizhelper.QueryOrder(db, p.OrderBy, p.Order)
	db = db.Unscoped()
	var ret []*schema.Project
	paging, db := bizhelper.Paging(db, int(p.Page), int(p.Limit), &ret)
	if db.Error != nil {
		return nil, nil, utils.Errorf("paging failed: %s", db.Error)
	}

	return paging, ret, nil
}

func GetCurrentProject(db *gorm.DB, Type string) (*schema.Project, error) {
	var proj schema.Project
	db = db.Model(&schema.Project{})
	db = filterType(db, Type)
	if db1 := db.Where("is_current_project = true").First(&proj); db1.Error != nil {
		var defaultProj schema.Project
		if db2 := db.Where("project_name = ?", INIT_DATABASE_RECORD_NAME).First(&defaultProj); db2.Error != nil {
			return nil, utils.Errorf("cannot found current project or default database: %s", db2.Error)
		}

		db.Where("true").Update(map[string]interface{}{"is_current_project": false})
		db.Where("project_name = ?", INIT_DATABASE_RECORD_NAME).Update(map[string]interface{}{
			"is_current_project": true,
		})

		return &defaultProj, nil
	}
	return &proj, nil
}

func SetCurrentProject(db *gorm.DB, name string) error {
	if db1 := db.Model(&schema.Project{}).Where("true").Update(map[string]interface{}{
		"is_current_project": false,
	}); db1.Error != nil {
		log.Errorf("unset all projects current status: %s", db1.Error)
	}

	if db := db.Model(&schema.Project{}).Where("project_name = ?", name).Update(map[string]interface{}{
		"is_current_project": true,
	}); db.Error != nil {
		db.Model(&schema.Project{}).Where("project_name = ?", name).Update(map[string]interface{}{
			"is_current_project": false,
		})
		return utils.Errorf("cannot set current project: %s", db.Error)
	}
	return nil
}

func GetProject(db *gorm.DB, params *ypb.IsProjectNameValidRequest) (*schema.Project, error) {
	var req schema.Project
	db = db.Model(&schema.Project{}).Where("project_name = ? ", params.ProjectName)
	db = db.Where("folder_id = ? or folder_id IS NULL", params.FolderId)
	db = db.Where("child_folder_id = ? or child_folder_id IS NULL", params.ChildFolderId)
	db = filterType(db, params.Type)
	db = db.First(&req)
	if db.Error != nil {
		return nil, utils.Errorf("get Project failed: %s", db.Error)
	}

	return &req, nil
}

func QueryProjectTotal(db *gorm.DB, req *ypb.GetProjectsRequest) (*bizhelper.Paginator, error) {
	db = db.Model(&schema.Project{})
	db = db.Where("deleted_at = '' or deleted_at IS NULL ")
	db = db.Unscoped()
	if req.Pagination == nil {
		req.Pagination = &ypb.Paging{
			Page:    1,
			Limit:   30,
			OrderBy: "updated_at",
			Order:   "desc",
		}
	}
	params := req.Pagination
	db = filterType(db, req.FrontendType)
	db = filterFrontendType(db, req.FrontendType)
	db = db.Where(" NOT (project_name = ? AND folder_id = false AND child_folder_id = false AND type = 'project' )", TEMPORARY_PROJECT_NAME)
	db = bizhelper.FuzzQueryLike(db, "external_project_code", req.ExternalProjectCode)
	db = bizhelper.FuzzQueryLike(db, "external_module", req.ExternalModule)
	var ret []*schema.Project
	paging, db := bizhelper.Paging(db, int(params.Page), int(params.Limit), &ret)
	if db.Error != nil {
		return nil, utils.Errorf("paging failed: %s", db.Error)
	}
	return paging, nil
}

// Project.ToGRPCModel use GetProjectById, so move GetProjectById to schema package
var GetProjectById = model.GetProjectById

func YieldProject(db *gorm.DB, ctx context.Context) chan *schema.Project {
	return bizhelper.YieldModel[*schema.Project](ctx, db)
}

func SetCurrentProjectById(db *gorm.DB, id int64) error {
	if db1 := db.Model(&schema.Project{}).Where("is_current_project = true").Update(map[string]interface{}{
		"is_current_project": false,
	}); db1.Error != nil {
		log.Errorf("unset all projects current status: %s", db1.Error)
	}

	if db := db.Model(&schema.Project{}).Where("id = ?", id).Update(map[string]interface{}{
		"is_current_project": true,
	}); db.Error != nil {
		db.Model(&schema.Project{}).Where("id = ?", id).Update(map[string]interface{}{
			"is_current_project": false,
		})
		return utils.Errorf("cannot set current project: %s", db.Error)
	}
	return nil
}

func DeleteProjectById(db *gorm.DB, id int64) error {
	db = db.Model(&schema.Project{})
	db = db.Where("id = ?", id).Unscoped().Delete(&schema.Project{})
	if db.Error != nil {
		return db.Error
	}
	return nil
}

func GetDefaultProject(db *gorm.DB, typ string) (*schema.Project, error) {
	var req schema.Project
	db = db.Model(&schema.Project{})
	db = db.Where("folder_id = ? or folder_id IS NULL", 0)
	db = db.Where("child_folder_id = ? or child_folder_id IS NULL", 0)
	db = filterType(db, typ)
	db = db.Where("project_name = ?", INIT_DATABASE_RECORD_NAME)
	db = db.First(&req)
	if db.Error != nil {
		return nil, utils.Errorf("get Project failed: %s", db.Error)
	}

	return &req, nil
}

func GetProjectDetail(db *gorm.DB, id int64) (*schema.BackProject, error) {
	var req schema.BackProject
	db = db.Table("projects")
	db = db.Select("projects.*, F.project_name as folder_name, C.project_name as child_folder_name")
	db = db.Where("projects.id = ? and (projects.type != ?)", id, TypeFile)
	db = db.Joins("left join projects F on projects.folder_id = F.id ")
	db = db.Joins("left join projects C on projects.child_folder_id = C.id ")
	db = db.Scan(&req)
	if db.Error != nil {
		return nil, utils.Errorf("get Project failed: %s", db.Error)
	}

	return &req, nil
}

func GetProjectByWhere(db *gorm.DB, name string, folderID, childFolderID int64, Type string, id int64) (*schema.Project, error) {
	var req schema.Project
	db = db.Model(&schema.Project{})
	db = db.Where("project_name = ? and (folder_id = ? or folder_id IS NULL) and (child_folder_id = ? or child_folder_id IS NULL )", name, folderID, childFolderID)
	db = filterType(db, Type)
	if id > 0 {
		db = db.Where("id <> ?", id)
	}
	db = db.First(&req)
	if db.Error != nil {
		return nil, utils.Errorf("get Project failed: %s", db.Error)
	}
	return &req, nil
}

func UpdateProject(db *gorm.DB, id int64, i schema.Project) error {
	db = db.Model(&schema.Project{}).Where("id = ?", id).Update(map[string]interface{}{
		"ProjectName":         i.ProjectName,
		"Description":         i.Description,
		"DatabasePath":        i.DatabasePath,
		"Type":                i.Type,
		"FolderID":            i.FolderID,
		"ChildFolderID":       i.ChildFolderID,
		"ExternalModule":      i.ExternalModule,
		"ExternalProjectCode": i.ExternalProjectCode,
	})
	if db.Error != nil || db.RowsAffected == 0 {
		return utils.Errorf("update project: %s", db.Error)
	}
	return nil
}

func UpdateProjectDatabasePath(db *gorm.DB, id int64, databasePath string) error {
	db = db.Model(&schema.Project{}).Where("id = ?", id).Update("database_path", databasePath)
	if db.Error != nil {
		return utils.Errorf("update project: %s", db.Error)
	}
	return nil
}

// RepairProjectDatabasePath 检查项目的数据库文件是否存在，
// 如果不存在则按文件名在预期目录中查找，找到则自动更新 DatabasePath。
//
// 适用场景：用户移动了 yakit-projects 目录后，projects 表中记录的绝对路径失效。
// 因为数据库文件名包含时间戳，全局唯一，所以按文件名在预期目录中查找即可命中。
//
// 参数:
//   - profileDB: profile 数据库连接
//   - proj: 要修复的项目记录
//
// 返回值:
//   - string: 修复后的路径（修复成功则为新路径，否则为原始路径）
//   - bool: 是否修复成功（文件可用即为 true）
func RepairProjectDatabasePath(profileDB *gorm.DB, proj *schema.Project) (string, bool) {
	if proj == nil || proj.DatabasePath == "" {
		return "", false
	}
	// 文件存在，无需修复
	if utils.FileExists(proj.DatabasePath) {
		return proj.DatabasePath, true
	}
	// SSA 项目可能使用 MySQL/Postgres DSN（非文件路径），跳过文件级修复
	// DSN 格式如 "mysql://..." / "postgres://..."，SQLite 文件路径不含 "://"
	if proj.Type == TypeSSAProject && strings.Contains(proj.DatabasePath, "://") {
		return proj.DatabasePath, false
	}
	// 按 type 确定预期目录
	var expectedDir string
	switch proj.Type {
	case TypeSSAProject:
		expectedDir = consts.GetDefaultSSAProjectDir()
	default:
		expectedDir = consts.GetDefaultYakitProjectsDir()
	}
	filename := filepath.Base(proj.DatabasePath)
	if filename == "." || filename == string(filepath.Separator) {
		return proj.DatabasePath, false
	}
	candidatePath := filepath.Join(expectedDir, filename)
	if !utils.FileExists(candidatePath) {
		return proj.DatabasePath, false
	}
	// 找到了，更新数据库记录
	if err := UpdateProjectDatabasePath(profileDB, int64(proj.ID), candidatePath); err != nil {
		log.Errorf("repair project database path failed: %s", err)
		return proj.DatabasePath, false
	}
	log.Infof("repaired project[%d] database path: %s -> %s", proj.ID, proj.DatabasePath, candidatePath)
	return candidatePath, true
}

// repairProjectDatabasePaths 遍历所有项目，检查并修复失效的 DatabasePath。
// 在 InitializingProjectDatabase 启动时调用，实现"移动后自愈"。
func repairProjectDatabasePaths(profileDB *gorm.DB) {
	projCh := YieldProject(profileDB, context.Background())
	for proj := range projCh {
		if proj == nil || proj.DatabasePath == "" {
			continue
		}
		// 跳过文件夹类型（type=file 的 DatabasePath 为空）
		if proj.Type == TypeFile {
			continue
		}
		// 文件存在则无需修复
		if utils.FileExists(proj.DatabasePath) {
			continue
		}
		// 尝试按文件名在预期目录中查找并修复
		RepairProjectDatabasePath(profileDB, proj)
	}
}

// SaveTemporaryProjectAsProject 把临时项目另存为一个新项目：复制其 SQLite 数据库，
// 临时项目本身保持不变（ID、名称、数据库文件都不动）。
//
// 复制使用 VACUUM INTO 生成一致性快照，即使临时项目正好是当前项目，
// 也可以在不关闭活跃连接的情况下安全执行。
func SaveTemporaryProjectAsProject(profileDB *gorm.DB, tempID int64, projectName, description string, folderID, childFolderID int64, typ string) (*schema.Project, error) {
	if tempID <= 0 {
		return nil, utils.Error("invalid temporary project id")
	}
	if typ == "" {
		typ = TypeProject
	}

	var temp schema.Project
	if db := profileDB.Model(&schema.Project{}).
		Where("id = ? AND project_name = ?", tempID, TEMPORARY_PROJECT_NAME).
		First(&temp); db.Error != nil {
		return nil, utils.Errorf("get temporary Project failed: %s", db.Error)
	}
	if temp.Type != "" && temp.Type != typ {
		return nil, utils.Errorf("temporary project type mismatch: %s vs want[%s]", temp.Type, typ)
	}

	srcPath := temp.DatabasePath
	if srcPath == "" {
		return nil, utils.Error("temporary project has no database file")
	}
	if typ == TypeSSAProject && strings.Contains(srcPath, "://") {
		return nil, utils.Errorf("cannot copy non-file ssa project database: %s", srcPath)
	}
	if !utils.FileExists(srcPath) {
		if repaired, ok := RepairProjectDatabasePath(profileDB, &temp); ok {
			srcPath = repaired
		} else {
			return nil, utils.Errorf("temporary project database file not found: %s", srcPath)
		}
	}

	dstPath, err := projectDatabasePath(projectName, typ)
	if err != nil {
		return nil, err
	}
	if dstPath == "" {
		return nil, utils.Errorf("cannot save project with type: %s", typ)
	}

	if err := copySQLiteDatabase(srcPath, dstPath); err != nil {
		_ = os.Remove(dstPath)
		return nil, utils.Errorf("copy project database failed: %s", err)
	}

	proj := &schema.Project{
		ProjectName:   projectName,
		Description:   description,
		DatabasePath:  dstPath,
		Type:          typ,
		FolderID:      folderID,
		ChildFolderID: childFolderID,
	}
	if db := profileDB.Create(proj); db.Error != nil {
		_ = os.Remove(dstPath)
		return nil, utils.Errorf("create project failed: %s", db.Error)
	}
	return proj, nil
}

// copySQLiteDatabase 用 VACUUM INTO 生成 SQLite 一致性快照。
// VACUUM INTO 只读取源库，会把 WAL 中已提交的数据一并写入新库，
// 因此无需关闭源库连接，也不会中断正在使用临时项目的任务。
func copySQLiteDatabase(srcPath, dstPath string) error {
	dsn := srcPath
	if strings.Contains(dsn, "?") {
		dsn += "&_busy_timeout=10000"
	} else {
		dsn += "?_busy_timeout=10000"
	}
	srcDB, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return err
	}
	defer srcDB.Close()

	if _, err := srcDB.Exec("VACUUM INTO ?", dstPath); err != nil {
		return err
	}
	return nil
}

func GetTemporaryProject(db *gorm.DB, Type string) (*schema.Project, error) {
	var req schema.Project
	db = db.Model(&schema.Project{})
	db = db.Where("folder_id = ? or folder_id IS NULL", 0)
	db = db.Where("child_folder_id = ? or child_folder_id IS NULL", 0)
	db = filterType(db, Type)
	db = db.Where("project_name = ?", TEMPORARY_PROJECT_NAME)
	db = db.First(&req)
	if db.Error != nil {
		return nil, utils.Errorf("get temporary Project failed: %s", db.Error)
	}

	return &req, nil
}
