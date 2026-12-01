package yakit

import (
	"path/filepath"
	"strings"

	"github.com/yaklang/gorm"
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

func DeleteAIWorkSpace(db *gorm.DB, filter *ypb.AIWorkSpaceFilter) (int64, error) {
	db = FilterAIWorkSpace(db, filter)
	if db = db.Unscoped().Delete(&schema.AIWorkSpace{}); db.Error != nil {
		return 0, utils.Errorf("delete AI workspace failed: %s", db.Error)
	}
	return db.RowsAffected, nil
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
// Callers that bind workspaces to sessions use this internal helper.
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

// QueryAIWorkSpaceIDs returns the IDs matched by a filter. Update/delete
// notification needs the affected IDs before the rows are removed.
func QueryAIWorkSpaceIDs(db *gorm.DB, filter *ypb.AIWorkSpaceFilter) ([]int64, error) {
	if db == nil {
		return nil, utils.Error("database is nil")
	}
	var ids []int64
	if err := FilterAIWorkSpace(db, filter).Pluck("id", &ids).Error; err != nil {
		return nil, utils.Errorf("query AI workspace ids failed: %s", err)
	}
	return ids, nil
}
