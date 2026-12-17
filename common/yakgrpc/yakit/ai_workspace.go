package yakit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/bizhelper"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// normalizeAIWorkSpaceInput trims user input and normalizes every directory to
// an absolute path. Directories are only agent hints, so they do not need to
// exist yet. Empty lists are valid; duplicates are removed without reordering.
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
	if len(directories) > 0 {
		if info, err := os.Stat(directories[0]); err == nil && !info.IsDir() {
			return utils.Error("the first AI workspace path must be a directory, not a file")
		}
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
	if err := createAIWorkSpace(db, workspace); err != nil {
		return err
	}
	schema.NotifyAIWorkSpaceChanged()
	return nil
}

// The caller notifies observers after committing the profile transaction.
func createAIWorkSpace(db *gorm.DB, workspace *schema.AIWorkSpace) error {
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

	if existing.Name == workspace.Name && existing.Directories == workspace.Directories {
		return nil
	}
	updates := map[string]interface{}{
		"name":        workspace.Name,
		"directories": workspace.Directories,
	}
	if err := db.Model(&schema.AIWorkSpace{}).Where("id = ?", workspace.ID).Updates(updates).Error; err != nil {
		return utils.Errorf("update AI workspace failed: %s", err)
	}
	schema.NotifyAIWorkSpaceChanged()
	return nil
}

func FilterAIWorkSpace(db *gorm.DB, filter *ypb.AIWorkSpaceFilter) *gorm.DB {
	db = db.Model(&schema.AIWorkSpace{})
	db = bizhelper.ExactQueryInt64ArrayOr(db, "id", filter.GetId())
	db = bizhelper.ExactOrQueryStringArrayOr(db, "name", filter.GetName())
	db = bizhelper.FuzzSearchEx(db, []string{"name", "directories"}, strings.TrimSpace(filter.GetKeyword()), false)
	return db
}

// QueryAIWorkSpaceIDsForDelete resolves a delete filter to workspace ids.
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
		ids = append(ids, int64(workspace.ID))
	}
	return ids, nil
}

// DeleteAIWorkSpaceByIDs hard-deletes the given workspace rows, never disk files.
func DeleteAIWorkSpaceByIDs(db *gorm.DB, ids []int64) (int64, error) {
	return DeleteAIWorkSpacesWithCleanup(context.Background(), db, ids, nil)
}

// DeleteAIWorkSpacesWithCleanup excludes new bindings from before session
// cleanup until after the profile rows have been deleted.
func DeleteAIWorkSpacesWithCleanup(ctx context.Context, db *gorm.DB, ids []int64, cleanup func() error) (int64, error) {
	if db == nil {
		return 0, utils.Error("database is nil")
	}
	if len(ids) == 0 {
		return 0, nil
	}
	release, err := beginAIWorkSpaceDeletion(ctx, db, ids)
	if err != nil {
		return 0, err
	}
	defer release()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if cleanup != nil {
		if err := cleanup(); err != nil {
			return 0, err
		}
	}

	result := db.Unscoped().Where("id IN (?)", ids).Delete(&schema.AIWorkSpace{})
	if result.Error != nil {
		return 0, utils.Errorf("delete AI workspace failed: %s", result.Error)
	}
	if result.RowsAffected > 0 {
		schema.NotifyAIWorkSpaceChanged()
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

// AIWorkSpaceChoice deliberately omits other workspaces' directory paths.
type AIWorkSpaceChoice struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func ListAIWorkSpaceChoices(db *gorm.DB) ([]AIWorkSpaceChoice, error) {
	if db == nil {
		return nil, utils.Error("workspace database is unavailable")
	}
	choices := make([]AIWorkSpaceChoice, 0)
	err := db.Model(&schema.AIWorkSpace{}).Select("id, name").Order("id ASC").Scan(&choices).Error
	return choices, err
}

// Only explicit workspace actions can replace a binding. A stale request must
// not overwrite a concurrent change or recreate a deleted session.
func changeAISessionWorkSpace(db *gorm.DB, sessionID string, expectedID, targetID int64) error {
	query := db.Model(&schema.AISession{}).
		Where("session_id = ? AND COALESCE(work_space_id, 0) = ?", strings.TrimSpace(sessionID), expectedID)
	if expectedID == targetID {
		// Check the precondition even for a no-op, without publishing a change.
		return query.Select("id").First(&schema.AISession{}).Error
	}
	result := query.UpdateColumn("work_space_id", targetID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return utils.Error("session workspace binding changed; reload before retrying")
	}
	schema.NotifyAIWorkSpaceChanged()
	return nil
}

var ErrAIWorkSpaceTargetNotFound = errors.New("specify an existing workspace by exact name or ID")

func bindAndPublishAIWorkSpace(projectDB *gorm.DB, sessionID string, expectedID int64, target *schema.AIWorkSpace, onBound []func(*schema.AIWorkSpace)) error {
	if err := changeAISessionWorkSpace(projectDB, sessionID, expectedID, int64(target.ID)); err != nil {
		return err
	}
	for _, publish := range onBound {
		publish(target)
	}
	return nil
}

// MoveAISessionWorkSpace resolves an existing target by exact name or ID.
// onBound runs synchronously after the CAS, before a waiting delete proceeds.
func MoveAISessionWorkSpace(projectDB, profileDB *gorm.DB, sessionID string, expectedID, targetID int64, name string, onBound ...func(*schema.AIWorkSpace)) (*schema.AIWorkSpace, error) {
	if projectDB == nil || profileDB == nil {
		return nil, utils.Error("session and workspace databases are required")
	}
	name = strings.TrimSpace(name)
	if strings.TrimSpace(sessionID) == "" || expectedID < 0 {
		return nil, utils.Error("invalid session or workspace binding")
	}
	if targetID < 0 || (targetID == 0 && name == "") {
		return nil, ErrAIWorkSpaceTargetNotFound
	}
	query := profileDB.Model(&schema.AIWorkSpace{})
	if name != "" {
		query = query.Where("name = ?", name)
	}
	// Name-only requests must pin the original ID. A delete and re-create
	// under the same name must not silently redirect a pending move.
	if targetID == 0 {
		target, err := findAIWorkSpaceTarget(query.Select("id"))
		if err != nil {
			return nil, err
		}
		targetID = int64(target.ID)
	}
	release, err := beginAIWorkSpaceBinding(profileDB, targetID, false)
	if err != nil {
		return nil, err
	}
	defer release()
	target, err := findAIWorkSpaceTarget(query.Where("id = ?", targetID))
	if err != nil {
		return nil, err
	}
	if err := bindAndPublishAIWorkSpace(projectDB, sessionID, expectedID, target, onBound); err != nil {
		return nil, err
	}
	return target, nil
}

func findAIWorkSpaceTarget(query *gorm.DB) (*schema.AIWorkSpace, error) {
	var target schema.AIWorkSpace
	if err := query.First(&target).Error; err != nil {
		if gorm.IsRecordNotFoundError(err) {
			return nil, ErrAIWorkSpaceTargetNotFound
		}
		return nil, utils.Errorf("find target workspace: %w", err)
	}
	return &target, nil
}

// UnbindAISessionWorkSpace detaches just the selected session. A missing
// target in the AI move action still means "ask for a target".
func UnbindAISessionWorkSpace(db *gorm.DB, sessionID string, expectedID int64) error {
	if db == nil || strings.TrimSpace(sessionID) == "" || expectedID < 0 {
		return utils.Error("invalid session or workspace binding")
	}
	return changeAISessionWorkSpace(db, sessionID, expectedID, 0)
}

// CreateAISessionWorkSpace only permits the AI create action on unbound sessions.
func CreateAISessionWorkSpace(projectDB, profileDB *gorm.DB, sessionID string, expectedID int64, workspace *schema.AIWorkSpace, onBound ...func(*schema.AIWorkSpace)) error {
	if expectedID > 0 {
		return utils.Error("session already has a workspace; use move to switch or update to edit it")
	}
	return MoveAISessionToNewWorkSpace(projectDB, profileDB, sessionID, expectedID, workspace, onBound...)
}

// MoveAISessionToNewWorkSpace also supports explicit moves from a bound
// session. Profile and project data live in separate databases, so a failed
// bind compensates by deleting only the newly created workspace row.
func MoveAISessionToNewWorkSpace(projectDB, profileDB *gorm.DB, sessionID string, expectedID int64, workspace *schema.AIWorkSpace, onBound ...func(*schema.AIWorkSpace)) error {
	if projectDB == nil || profileDB == nil {
		return utils.Error("session and workspace databases are required")
	}
	meta, err := GetAISessionMetaBySessionID(projectDB, sessionID)
	if err != nil {
		return err
	}
	if meta.WorkSpaceID != expectedID {
		return utils.Error("session workspace binding changed; reload before creating a workspace")
	}
	// Reserve the generated ID before the row becomes visible. No other
	// session may join a workspace that a failed bind could still roll back.
	var release func()
	err = profileDB.Transaction(func(tx *gorm.DB) error {
		if err := createAIWorkSpace(tx, workspace); err != nil {
			return err
		}
		var err error
		release, err = beginAIWorkSpaceBinding(profileDB, int64(workspace.ID), true)
		return err
	})
	if release != nil {
		defer release()
	}
	if err != nil {
		return err
	}
	bindErr := bindAndPublishAIWorkSpace(projectDB, sessionID, expectedID, workspace, onBound)
	if bindErr == nil {
		return nil
	}
	defer schema.NotifyAIWorkSpaceChanged()
	if err := profileDB.Unscoped().Delete(workspace).Error; err != nil {
		return utils.Errorf("bind workspace failed: %v; cleanup workspace %d failed: %v", bindErr, workspace.ID, err)
	}
	return utils.Errorf("bind workspace failed: %w", bindErr)
}

// ResolveAISessionWorkSpaceID preserves the durable binding, including zero.
// Only new sessions accept a workspace from start params. Zero means unbound;
// this resolver never creates workspace rows or directories.
func ResolveAISessionWorkSpaceID(projectDB *gorm.DB, sessionID string, requested int64) int64 {
	sessionID = strings.TrimSpace(sessionID)
	if projectDB != nil && sessionID != "" {
		meta, err := GetAISessionMetaBySessionID(projectDB, sessionID)
		switch {
		case err == nil:
			return max(meta.WorkSpaceID, 0)
		case !gorm.IsRecordNotFoundError(err):
			log.Warnf("load AI session workspace binding failed for %s: %v", sessionID, err)
			return 0
		}
	}
	return max(requested, 0)
}

// ClearMissingAIWorkSpaceBinding lazily detaches dangling references. Names,
// including "default", have no special meaning. A failed lookup never unbinds.
func ClearMissingAIWorkSpaceBinding(projectDB, profileDB *gorm.DB, sessionID string, workspaceID int64) (int64, error) {
	if workspaceID <= 0 {
		return 0, nil
	}
	if _, err := GetAIWorkSpaceByID(profileDB, workspaceID); err == nil {
		return workspaceID, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return workspaceID, err
	}
	if projectDB != nil && strings.TrimSpace(sessionID) != "" {
		result := projectDB.Model(&schema.AISession{}).
			Where("session_id = ? AND work_space_id = ?", sessionID, workspaceID).
			UpdateColumn("work_space_id", 0)
		if result.Error != nil {
			return workspaceID, result.Error
		}
		if result.RowsAffected == 0 {
			meta, err := GetAISessionMetaBySessionID(projectDB, sessionID)
			if err == nil {
				return meta.WorkSpaceID, nil
			}
			if !gorm.IsRecordNotFoundError(err) {
				return workspaceID, err
			}
		} else {
			schema.NotifyAIWorkSpaceChanged()
		}
	}
	return 0, nil
}
