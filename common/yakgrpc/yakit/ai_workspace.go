package yakit

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/consts"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// normalizeAIWorkSpaceInput trims user input and normalizes every directory to
// an absolute path. Directories are only agent hints, so they do not need to
// exist yet, but at least one non-empty path is required and duplicates are
// removed while preserving the caller's order.
func normalizeAIWorkSpaceInput(workspace *schema.AIWorkSpace) error {
	if workspace == nil {
		return utils.Error("AI workspace is nil")
	}

	name := strings.TrimSpace(workspace.Name)
	if name == "" {
		return utils.Error("AI workspace name is required")
	}
	workspace.Name = name

	rawDirectories := workspace.GetDirectories()
	directories := make([]string, 0, len(rawDirectories))
	seen := make(map[string]struct{}, len(rawDirectories))
	for _, directory := range rawDirectories {
		directory = strings.TrimSpace(directory)
		if directory == "" {
			continue
		}
		absDir, err := filepath.Abs(directory)
		if err != nil {
			return utils.Errorf("resolve AI workspace directory %q failed: %s", directory, err)
		}
		directory = filepath.Clean(absDir)
		if _, ok := seen[directory]; ok {
			continue
		}
		seen[directory] = struct{}{}
		directories = append(directories, directory)
	}
	if len(directories) == 0 {
		return utils.Error("at least one AI workspace directory is required")
	}
	workspace.SetDirectories(directories)
	return nil
}

func aiWorkSpaceNameExists(db *gorm.DB, name string, excludeID uint) (bool, error) {
	query := db.Model(&schema.AIWorkSpace{}).Where("name = ?", name)
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return false, utils.Errorf("check AI workspace name failed: %s", err)
	}
	return count > 0, nil
}

func CreateAIWorkSpace(db *gorm.DB, workspace *schema.AIWorkSpace) error {
	if err := normalizeAIWorkSpaceInput(workspace); err != nil {
		return err
	}

	exists, err := aiWorkSpaceNameExists(db, workspace.Name, 0)
	if err != nil {
		return err
	}
	if exists {
		return utils.Errorf("AI workspace name %q already exists", workspace.Name)
	}

	// A create request must never update an existing row by primary key.
	workspace.ID = 0
	if err := db.Create(workspace).Error; err != nil {
		return utils.Errorf("create AI workspace failed: %s", err)
	}
	return nil
}

func UpdateAIWorkSpace(db *gorm.DB, workspace *schema.AIWorkSpace) error {
	if workspace == nil {
		return utils.Error("AI workspace is nil")
	}
	if workspace.ID == 0 {
		return utils.Error("AI workspace id is required")
	}
	if err := normalizeAIWorkSpaceInput(workspace); err != nil {
		return err
	}

	var existing schema.AIWorkSpace
	if err := db.Where("id = ?", workspace.ID).First(&existing).Error; err != nil {
		return utils.Errorf("get AI workspace failed: %s", err)
	}

	if existing.Name != workspace.Name {
		exists, err := aiWorkSpaceNameExists(db, workspace.Name, workspace.ID)
		if err != nil {
			return err
		}
		if exists {
			return utils.Errorf("AI workspace name %q already exists", workspace.Name)
		}
	}

	updates := map[string]interface{}{
		"name":        workspace.Name,
		"directories": workspace.Directories,
	}
	if err := db.Model(&schema.AIWorkSpace{}).Where("id = ?", workspace.ID).Updates(updates).Error; err != nil {
		return utils.Errorf("update AI workspace failed: %s", err)
	}
	return nil
}

func FilterAIWorkSpace(db *gorm.DB, filter *ypb.AIWorkSpaceFilter) *gorm.DB {
	db = db.Model(&schema.AIWorkSpace{})
	db = bizhelper.ExactQueryInt64ArrayOr(db, "id", filter.GetId())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "name", filter.GetName())
	db = bizhelper.FuzzSearchEx(db, []string{"name", "directories"}, strings.TrimSpace(filter.GetKeyword()), false)
	return db
}

// QueryAIWorkSpaceIDsForDelete resolves a delete filter to workspace ids and
// rejects filters that match the reserved default workspace.
func QueryAIWorkSpaceIDsForDelete(db *gorm.DB, filter *ypb.AIWorkSpaceFilter) ([]int64, error) {
	if db == nil {
		return nil, utils.Error("database is nil")
	}

	var workspaces []schema.AIWorkSpace
	if err := FilterAIWorkSpace(db, filter).Find(&workspaces).Error; err != nil {
		return nil, utils.Errorf("query AI workspace for delete failed: %s", err)
	}

	ids := make([]int64, 0, len(workspaces))
	for _, workspace := range workspaces {
		if workspace.Name == DefaultAIWorkSpaceName {
			return nil, utils.Errorf("AI workspace %q is the default workspace and cannot be deleted", workspace.Name)
		}
		ids = append(ids, int64(workspace.ID))
	}
	return ids, nil
}

// DeleteAIWorkSpaceByIDs hard-deletes the given workspace rows. The default
// workspace is always protected, even if the caller resolved ids earlier.
func DeleteAIWorkSpaceByIDs(db *gorm.DB, ids []int64) (int64, error) {
	if db == nil {
		return 0, utils.Error("database is nil")
	}
	if len(ids) == 0 {
		return 0, nil
	}

	var defaultCount int64
	if err := db.Model(&schema.AIWorkSpace{}).
		Where("id IN (?) AND name = ?", ids, DefaultAIWorkSpaceName).
		Count(&defaultCount).Error; err != nil {
		return 0, utils.Errorf("validate AI workspace delete failed: %s", err)
	}
	if defaultCount > 0 {
		return 0, utils.Errorf("AI workspace %q is the default workspace and cannot be deleted", DefaultAIWorkSpaceName)
	}

	result := db.Unscoped().Where("id IN (?)", ids).Delete(&schema.AIWorkSpace{})
	if result.Error != nil {
		return 0, utils.Errorf("delete AI workspace failed: %s", result.Error)
	}
	return result.RowsAffected, nil
}

// DeleteAIWorkSpace removes workspace rows by filter without touching AI
// sessions. It is the entry point for callers that only manage the workspace
// table; session-aware callers resolve the ids and cascade explicitly.
func DeleteAIWorkSpace(db *gorm.DB, filter *ypb.AIWorkSpaceFilter) (int64, error) {
	ids, err := QueryAIWorkSpaceIDsForDelete(db, filter)
	if err != nil {
		return 0, err
	}
	return DeleteAIWorkSpaceByIDs(db, ids)
}

func QueryAIWorkSpace(db *gorm.DB, filter *ypb.AIWorkSpaceFilter, paging *ypb.Paging) (*bizhelper.Paginator, []*schema.AIWorkSpace, error) {
	if paging == nil {
		paging = &ypb.Paging{
			Page:    1,
			Limit:   10,
			OrderBy: "created_at",
			Order:   "desc",
		}
	}

	db = FilterAIWorkSpace(db, filter)
	db = bizhelper.OrderByPaging(db, paging)
	var workspaces []*schema.AIWorkSpace
	pag, db := bizhelper.PagingByPagination(db, paging, &workspaces)
	if db.Error != nil {
		return nil, nil, utils.Errorf("query AI workspace failed: %s", db.Error)
	}
	return pag, workspaces, nil
}

// GetAIWorkSpaceByID returns one workspace without exposing a gRPC lookup RPC.
// The session workspace monitor uses this internal helper.
func GetAIWorkSpaceByID(db *gorm.DB, id int64) (*schema.AIWorkSpace, error) {
	if db == nil {
		return nil, utils.Error("database is nil")
	}
	if id <= 0 {
		return nil, utils.Error("AI workspace id is required")
	}
	var workspace schema.AIWorkSpace
	if err := db.Where("id = ?", id).First(&workspace).Error; err != nil {
		return nil, utils.Errorf("get AI workspace failed: %w", err)
	}
	return &workspace, nil
}

// CreateAISessionWorkSpace creates a dedicated workspace for an unbound/default
// session. Ordinary start/attach requests still cannot replace an existing
// binding. The compare-and-swap prevents concurrent requests from moving the
// same session twice. Profile and project data live in separate databases, so
// a failed bind compensates by deleting only the newly created workspace row.
func CreateAISessionWorkSpace(projectDB, profileDB *gorm.DB, sessionID string, expectedID int64, workspace *schema.AIWorkSpace) error {
	if projectDB == nil || profileDB == nil {
		return utils.Error("session and workspace databases are required")
	}
	if workspace != nil && strings.TrimSpace(workspace.Name) == DefaultAIWorkSpaceName {
		return utils.Error("the default workspace name is reserved; choose a dedicated workspace name")
	}
	meta, err := GetAISessionMetaBySessionID(projectDB, sessionID)
	if err != nil {
		return err
	}
	if meta.WorkSpaceID != expectedID {
		return utils.Error("session workspace binding changed; reload before creating a workspace")
	}
	if expectedID > 0 {
		current, err := GetAIWorkSpaceByID(profileDB, expectedID)
		if err != nil {
			return err
		}
		if current.Name != DefaultAIWorkSpaceName {
			return utils.Error("session already has a dedicated workspace; update it instead")
		}
	}
	if err := CreateAIWorkSpace(profileDB, workspace); err != nil {
		return err
	}
	result := projectDB.Model(&schema.AISession{}).
		Where("session_id = ? AND COALESCE(work_space_id, 0) = ?", strings.TrimSpace(sessionID), expectedID).
		UpdateColumn("work_space_id", int64(workspace.ID))
	if result.Error == nil && result.RowsAffected == 1 {
		schema.NotifyAIWorkSpaceBindingChanged()
		return nil
	}
	bindErr := result.Error
	if bindErr == nil {
		bindErr = utils.Error("session workspace binding changed while creating workspace")
	}
	if err := profileDB.Unscoped().Delete(workspace).Error; err != nil {
		return utils.Errorf("bind workspace failed: %v; cleanup workspace %d failed: %v", bindErr, workspace.ID, err)
	}
	return utils.Errorf("bind workspace failed: %w", bindErr)
}

const (
	// DefaultAIWorkSpaceName is reserved for the session-wide fallback workspace.
	DefaultAIWorkSpaceName = "default"
	// DefaultAIWorkSpaceDirName is created below the Yak home directory.
	DefaultAIWorkSpaceDirName = "memfit-work-space"
)

// EnsureDefaultAIWorkSpace creates the process default workspace on first use.
// Existing rows are returned unchanged so user edits to the default workspace
// survive future session starts.
func EnsureDefaultAIWorkSpace(db *gorm.DB) (*schema.AIWorkSpace, error) {
	directory := filepath.Join(consts.GetDefaultYakitBaseDir(), DefaultAIWorkSpaceDirName)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		// The workspace is still a valid prompt hint even if directory creation
		// fails; tools can report the real filesystem error later.
		_ = err
	}
	return ensureAIWorkSpace(db, DefaultAIWorkSpaceName, []string{directory})
}

// ResolveAISessionWorkSpaceID returns the workspace a session must run in.
// The workspace is a session field: an existing session always resolves from
// its durable binding (or the default when the row predates the binding), and
// only a brand-new session may use the requested id. Callers persist the result
// with CreateOrUpdateAISessionMetaOnStart. A profile DB failure only logs; it
// must never block a session from running.
func ResolveAISessionWorkSpaceID(projectDB, profileDB *gorm.DB, sessionID string, requested int64) int64 {
	sessionID = strings.TrimSpace(sessionID)
	if projectDB != nil && sessionID != "" {
		meta, err := GetAISessionMetaBySessionID(projectDB, sessionID)
		switch {
		case err == nil && meta.WorkSpaceID > 0:
			return meta.WorkSpaceID
		case err == nil:
			// The session already exists, so this is not a create: start params
			// cannot pick a workspace anymore. Bind the default instead.
			return ensureDefaultAIWorkSpaceID(profileDB)
		case !gorm.IsRecordNotFoundError(err):
			log.Warnf("load AI session workspace binding failed for %s: %v", sessionID, err)
		}
	}
	if requested > 0 {
		return requested
	}
	return ensureDefaultAIWorkSpaceID(profileDB)
}

func ensureDefaultAIWorkSpaceID(profileDB *gorm.DB) int64 {
	if profileDB == nil {
		profileDB = consts.GetGormProfileDatabase()
	}
	if profileDB == nil {
		return 0
	}
	workspace, err := EnsureDefaultAIWorkSpace(profileDB)
	if err != nil {
		log.Warnf("ensure default AI workspace failed: %v", err)
		return 0
	}
	return int64(workspace.ID)
}

// ensureAIWorkSpace returns the named workspace, creating it with the supplied
// directories when absent. Name uniqueness is enforced by both the DB index and
// the retry path, so concurrent session starts converge on one row.
func ensureAIWorkSpace(db *gorm.DB, name string, directories []string) (*schema.AIWorkSpace, error) {
	if db == nil {
		return nil, utils.Error("database is nil")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, utils.Error("AI workspace name is required")
	}
	workspace := &schema.AIWorkSpace{Name: name}
	workspace.SetDirectories(directories)
	if err := normalizeAIWorkSpaceInput(workspace); err != nil {
		return nil, err
	}

	var existing schema.AIWorkSpace
	err := db.Where("name = ?", workspace.Name).First(&existing).Error
	if err == nil {
		return &existing, nil
	}
	if !gorm.IsRecordNotFoundError(err) {
		return nil, utils.Errorf("get AI workspace by name failed: %w", err)
	}
	if err := db.Create(workspace).Error; err != nil {
		// A concurrent session may have won the unique-name race.
		var raced schema.AIWorkSpace
		if retryErr := db.Where("name = ?", workspace.Name).First(&raced).Error; retryErr == nil {
			return &raced, nil
		}
		return nil, utils.Errorf("create default AI workspace failed: %w", err)
	}
	return workspace, nil
}
