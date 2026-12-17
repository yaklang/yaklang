package yakit

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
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

	schema.RegisterDatabasePatch(schema.KEY_SCHEMA_PROFILE_DATABASE, ensureProjectNameUniqueIndex)
}

// ensureProjectNameUniqueIndex 保证同目录、同 type 下项目名唯一。
//
// RPC 层的提前查重存在并发窗口，真正的互斥交给数据库唯一索引。
// 历史 profile 库若已经存在重名记录，则跳过索引创建并告警，
// 避免阻塞启动，也不擅自删除用户数据。
func ensureProjectNameUniqueIndex(db *gorm.DB) {
	if db == nil || !schema.IsSQLite(db) {
		return
	}
	if !db.HasTable(&schema.Project{}) {
		return
	}

	var duplicates int
	if err := db.Raw(`
SELECT COUNT(*) FROM (
	SELECT 1 FROM projects
	WHERE deleted_at IS NULL OR deleted_at = ''
	GROUP BY project_name, COALESCE(folder_id, 0), COALESCE(child_folder_id, 0), COALESCE(NULLIF(type, ''), 'project')
	HAVING COUNT(*) > 1
) duplicated_projects`).Row().Scan(&duplicates); err != nil {
		log.Warnf("check duplicated project names failed: %v", err)
		return
	}
	if duplicates > 0 {
		log.Warnf("skip project name unique index: %d duplicated project name group(s) found", duplicates)
		return
	}

	if err := db.Exec(`
CREATE UNIQUE INDEX IF NOT EXISTS uix_projects_name_folder_type
ON projects (project_name, COALESCE(folder_id, 0), COALESCE(child_folder_id, 0), COALESCE(NULLIF(type, ''), 'project'))
WHERE deleted_at IS NULL OR deleted_at = ''
`).Error; err != nil {
		log.Warnf("create project name unique index failed: %v", err)
	}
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

// projectDatabaseBasePath 生成项目数据库的基础文件路径（不含并发去重后缀）。
func projectDatabaseBasePath(name, Type string) (string, error) {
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
	return filepath.Join(dir, fmt.Sprintf("%s-%v-%v.sqlite3.db", prefix, projectNameToFileName(name), ts)), nil
}

func hasSQLiteSidecarFile(path string) bool {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(path + suffix); err == nil || !os.IsNotExist(err) {
			return true
		}
	}
	return false
}

// reserveProjectDatabasePath 以 O_EXCL 独占预留一个项目数据库文件路径。
//
// 调用方拥有返回的文件，任何失败都只允许清理自己预留的文件，
// 不能删除并发请求创建的文件。快照写完后会原子 rename 覆盖这个空占位文件。
// 若候选路径仍残留 -wal/-shm/-journal 附件（例如同秒删除主库后附件待清理），
// 必须跳过该候选名，防止新空库挂载旧残留 WAL 或与待清理记录冲突。
func reserveProjectDatabasePath(name, Type string) (string, error) {
	base, err := projectDatabaseBasePath(name, Type)
	if err != nil {
		return "", err
	}
	if base == "" {
		return "", nil
	}

	stem := strings.TrimSuffix(base, ".sqlite3.db")
	for i := 0; i < 100; i++ {
		candidate := base
		if i > 0 {
			candidate = fmt.Sprintf("%s-%d.sqlite3.db", stem, i)
		}
		if hasSQLiteSidecarFile(candidate) {
			continue
		}
		fp, createErr := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if createErr == nil {
			_ = fp.Close()
			if hasSQLiteSidecarFile(candidate) {
				_ = os.Remove(candidate)
				continue
			}
			return candidate, nil
		}
		if !os.IsExist(createErr) {
			return "", utils.Errorf("reserve project database file failed: %s", createErr)
		}
	}
	return "", utils.Errorf("cannot allocate project database path for %s", name)
}

func CreateProjectFile(name, Type string) (string, error) {
	pathName, err := reserveProjectDatabasePath(name, Type)
	if err != nil {
		return "", err
	}
	if Type == TypeFile {
		return "", nil
	}

	cleanup := func() { _ = consts.DeleteDatabaseFile(pathName) }
	switch Type {
	case TypeProject:
		projectDatabase, err := consts.CreateProjectDatabase(pathName)
		if err != nil {
			cleanup()
			return "", utils.Errorf("create project database failed: %s", err)
		}
		closeCreatedProjectDB(projectDatabase)

		return pathName, nil
	case TypeSSAProject:
		ssaProjectDatabase, err := consts.CreateSSAProjectDatabase(consts.SSA_PROJECT_DB_DIALECT, pathName)
		if err != nil {
			cleanup()
			return "", utils.Errorf("create ssa project database failed: %s", err)
		}
		closeCreatedProjectDB(ssaProjectDatabase)
		return pathName, nil
	}
	cleanup()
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

func GetProjectByIDUnscoped(db *gorm.DB, id int64) (*schema.Project, error) {
	var req schema.Project
	if db := db.Unscoped().Model(&schema.Project{}).Where("id = ?", id).First(&req); db.Error != nil {
		return nil, utils.Errorf("get Project failed: %s", db.Error)
	}

	return &req, nil
}

// IsProjectPendingCleanup 判断项目是否处于“主库已删、残留 sidecar 待清理”的软删除态。
// 该状态下项目已不可重开，不出现在正常项目列表中，仅保留记录供 DeleteProject 重试清理附件。
func IsProjectPendingCleanup(p *schema.Project) bool {
	return p != nil && p.DeletedAt != nil && !p.DeletedAt.IsZero()
}

// MarkProjectPendingCleanup 将主库已删但 sidecar 删除失败的项目标记为“待清理”（软删除态）。
func MarkProjectPendingCleanup(db *gorm.DB, id int64) error {
	existing, err := GetProjectByIDUnscoped(db, id)
	if err != nil {
		return err
	}
	updates := map[string]interface{}{
		"is_current_project": false,
	}
	if !IsProjectPendingCleanup(existing) {
		now := time.Now()
		updates["deleted_at"] = now
	}
	res := db.Unscoped().Model(&schema.Project{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return utils.Errorf("mark project[%d] pending cleanup failed: %s", id, res.Error)
	}
	return nil
}

// HasActiveProjectUsingDatabasePath 检查是否存在不在 excludeIDs 中的活跃项目引用同一本地 SQLite 路径。
func HasActiveProjectUsingDatabasePath(db *gorm.DB, localPath string, excludeIDs map[uint]bool) bool {
	if db == nil || localPath == "" {
		return false
	}
	var active []*schema.Project
	if err := db.Model(&schema.Project{}).
		Where("database_path IS NOT NULL AND database_path != ''").
		Find(&active).Error; err != nil {
		return false
	}
	for _, p := range active {
		if p == nil || excludeIDs[p.ID] {
			continue
		}
		if consts.SameLocalSQLiteDatabasePath(p.DatabasePath, localPath) {
			return true
		}
	}
	return false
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
	db = db.Where("projects.id = ? and (projects.type != ?) and (projects.deleted_at IS NULL or projects.deleted_at = '')", id, TypeFile)
	db = db.Joins("left join projects F on projects.folder_id = F.id ")
	db = db.Joins("left join projects C on projects.child_folder_id = C.id ")
	db = db.Scan(&req)
	if db.Error != nil {
		return nil, utils.Errorf("get Project failed: %s", db.Error)
	}
	if req.ID == 0 {
		return nil, utils.Errorf("get Project failed: %s", gorm.ErrRecordNotFound)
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
func SaveTemporaryProjectAsProject(ctx context.Context, profileDB *gorm.DB, tempID int64, projectName, description string, folderID, childFolderID int64, typ string) (*schema.Project, error) {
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
	tempType := temp.Type
	if tempType == "" {
		tempType = TypeProject
	}
	if tempType != typ {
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

	dstPath, err := reserveProjectDatabasePath(projectName, typ)
	if err != nil {
		return nil, err
	}
	if dstPath == "" {
		return nil, utils.Errorf("cannot save project with type: %s", typ)
	}
	cleanup := func() {
		_ = consts.DeleteDatabaseFile(dstPath)
		_ = os.Remove(dstPath + "-journal")
	}

	if err := writeSQLiteSnapshot(ctx, srcPath, dstPath); err != nil {
		cleanup()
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
		cleanup()
		if IsUniqueConstraintError(db.Error) {
			return nil, utils.Error("Project or directory name can not be duplicated in the same directory")
		}
		return nil, utils.Errorf("create project failed: %s", db.Error)
	}
	return proj, nil
}

// writeSQLiteSnapshot 先把快照写入独占的临时文件，再原子替换目标占位文件。
// 失败时只清理本次调用创建的文件，不会影响其它并发请求的快照。
func writeSQLiteSnapshot(ctx context.Context, srcPath, dstPath string) error {
	stagingPath := dstPath + ".tmp-" + utils.RandStringBytes(6)
	defer func() {
		_ = consts.DeleteDatabaseFile(stagingPath)
		_ = os.Remove(stagingPath + "-journal")
	}()

	if err := copySQLiteDatabase(ctx, srcPath, stagingPath); err != nil {
		return err
	}
	return os.Rename(stagingPath, dstPath)
}

// IsUniqueConstraintError 判断错误是否由数据库唯一约束冲突导致。
func IsUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") || strings.Contains(msg, "duplicate entry")
}

// copySQLiteDatabase 用 VACUUM INTO 生成 SQLite 一致性快照。
// VACUUM INTO 只读取源库，会把 WAL 中已提交的数据一并写入新库，
// 因此无需关闭源库连接，也不会中断正在使用临时项目的任务。
func copySQLiteDatabase(ctx context.Context, srcPath, dstPath string) error {
	srcDB, err := sql.Open("sqlite3", sqliteSourceDSN(srcPath))
	if err != nil {
		return err
	}
	defer srcDB.Close()

	if _, err := srcDB.ExecContext(ctx, "VACUUM INTO ?", dstPath); err != nil {
		return err
	}
	return nil
}

// sqliteSourceDSN 使用 file URI 打开源库。mattn/go-sqlite3 只有在 file URI
// 下才解析 mode 参数，否则会默认带上 SQLITE_OPEN_CREATE。
// mode=rw 防止源库在 FileExists 与 sql.Open 之间被删除时，
// SQLite 静默新建空库并复制出空快照。
func sqliteSourceDSN(srcPath string) string {
	if strings.HasPrefix(srcPath, "file:") {
		if u, err := url.Parse(srcPath); err == nil {
			query := u.Query()
			query.Set("mode", "rw")
			query.Set("_busy_timeout", "10000")
			u.RawQuery = query.Encode()
			return u.String()
		}
		sep := "?"
		if strings.Contains(srcPath, "?") {
			sep = "&"
		}
		return srcPath + sep + "mode=rw&_busy_timeout=10000"
	}

	absPath, err := filepath.Abs(srcPath)
	if err != nil {
		absPath = srcPath
	}
	uriPath := filepath.ToSlash(absPath)
	// Windows drive letters need a leading slash in a file URI (file:///C:/...).
	if len(uriPath) >= 2 && uriPath[1] == ':' && uriPath[0] != '/' {
		uriPath = "/" + uriPath
	}
	u := &url.URL{Scheme: "file", Path: uriPath}
	query := u.Query()
	query.Set("mode", "rw")
	query.Set("_busy_timeout", "10000")
	u.RawQuery = query.Encode()
	return u.String()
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
