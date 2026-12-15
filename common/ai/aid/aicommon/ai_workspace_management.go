package aicommon

import (
	"strings"
	"sync/atomic"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func (c *Config) aiWorkSpaceDatabase() *gorm.DB {
	if c.aiWorkSpaceMonitorDB != nil {
		return c.aiWorkSpaceMonitorDB()
	}
	return consts.GetGormProfileDatabase()
}

func (c *Config) aiWorkSpaceBindingDatabase() *gorm.DB {
	if c.aiWorkSpaceSessionDB != nil {
		return c.aiWorkSpaceSessionDB()
	}
	if c.BaseCheckpointableStorage == nil {
		return nil
	}
	return c.GetDB()
}

// Called under aiWorkSpaceStateMu. Configs forked before a binding change and
// restored timelines also follow the session column, including an explicit unbind.
func (c *Config) syncAIWorkSpaceBinding() error {
	db := c.aiWorkSpaceBindingDatabase()
	workspaceID := c.GetAIWorkSpaceID()
	if db != nil && strings.TrimSpace(c.PersistentSessionId) != "" {
		meta, err := yakit.GetAISessionMetaBySessionID(db, c.PersistentSessionId)
		if err == nil {
			workspaceID = meta.WorkSpaceID
		} else if !gorm.IsRecordNotFoundError(err) {
			return err
		}
	}
	workspaceID, err := yakit.ClearMissingAIWorkSpaceBinding(db, c.aiWorkSpaceDatabase(), c.PersistentSessionId, workspaceID)
	if err != nil {
		return err
	}
	if c.setAIWorkSpaceBinding(workspaceID) {
		c.saveAIWorkSpaceTimeline()
	}
	return nil
}

// Only a committed binding change can retire the old Timeline identity.
// The caller holds aiWorkSpaceStateMu and saves after applying the new snapshot.
func (c *Config) setAIWorkSpaceBinding(id int64) bool {
	atomic.StoreInt64(&c.AIWorkSpaceID, id)
	current := c.Timeline.CurrentAIWorkSpaceSnapshot()
	return current != nil && current.ID != id && c.Timeline.ClearAIWorkSpace(c.AcquireId(), current.ID)
}

func (c *Config) ListAIWorkSpaces() ([]yakit.AIWorkSpaceChoice, error) {
	if c == nil || strings.TrimSpace(c.PersistentSessionId) == "" {
		return nil, utils.Error("workspace management requires a persistent session")
	}
	return yakit.ListAIWorkSpaceChoices(c.aiWorkSpaceDatabase())
}

type AIWorkSpaceRequest struct {
	Operation   string   `json:"operation"`
	Name        string   `json:"name"`
	WorkspaceID int64    `json:"workspace_id"`
	Directories []string `json:"directories"`
}

func (c *Config) ManageAIWorkSpace(operation, name string, directories []string) (*AIWorkSpaceSnapshot, error) {
	return c.ApplyAIWorkSpaceRequest(AIWorkSpaceRequest{Operation: operation, Name: name, Directories: directories})
}

// ApplyAIWorkSpaceRequest edits only references. Create/update replace the
// complete ordered directory list. Join/move change only this session's binding.
func (c *Config) ApplyAIWorkSpaceRequest(request AIWorkSpaceRequest) (*AIWorkSpaceSnapshot, error) {
	if c == nil || c.Timeline == nil || strings.TrimSpace(c.PersistentSessionId) == "" {
		return nil, utils.Error("workspace management requires a persistent session")
	}
	c.aiWorkSpaceStateMu.Lock()
	defer c.aiWorkSpaceStateMu.Unlock()
	db := c.aiWorkSpaceDatabase()
	if db == nil {
		return nil, utils.Error("workspace database is unavailable")
	}
	if err := c.syncAIWorkSpaceBinding(); err != nil {
		return nil, err
	}
	workspaceID := c.GetAIWorkSpaceID()
	var workspace *schema.AIWorkSpace
	switch request.Operation {
	case "get", "update":
		if request.Operation == "get" && workspaceID <= 0 {
			return nil, nil
		}
		current, err := yakit.GetAIWorkSpaceByID(db, workspaceID)
		if err != nil {
			return nil, err
		}
		if request.Operation == "get" {
			return aiWorkSpaceSnapshot(current), nil
		}
		workspace = current
		if name := strings.TrimSpace(request.Name); name != "" {
			workspace.Name = name
		}
		workspace.SetDirectories(request.Directories)
		if err := yakit.UpdateAIWorkSpace(db, workspace); err != nil {
			return nil, err
		}
	case "join", "move":
		if request.Directories != nil {
			return nil, utils.Error("join/move do not accept directories")
		}
		if request.Operation == "join" && workspaceID > 0 {
			return nil, utils.Error("session already has a workspace; use move to switch workspaces")
		}
		target, err := yakit.MoveAISessionWorkSpace(c.aiWorkSpaceBindingDatabase(), db, c.PersistentSessionId, workspaceID, request.WorkspaceID, request.Name)
		if err != nil {
			return nil, err
		}
		workspace = target
	case "create":
		workspace = &schema.AIWorkSpace{Name: strings.TrimSpace(request.Name)}
		workspace.SetDirectories(request.Directories)
		if err := yakit.CreateAISessionWorkSpace(c.aiWorkSpaceBindingDatabase(), db, c.PersistentSessionId, workspaceID, workspace); err != nil {
			return nil, err
		}
	default:
		return nil, utils.Error("workspace operation must be get, create, update, join or move")
	}
	snapshot := aiWorkSpaceSnapshot(workspace)
	cleared := snapshot.ID != workspaceID && c.setAIWorkSpaceBinding(snapshot.ID)
	if c.Timeline.ApplyAIWorkSpaceSnapshot(c.AcquireId(), snapshot) || cleared {
		c.saveAIWorkSpaceTimeline()
	}
	return snapshot, nil
}

func aiWorkSpaceSnapshot(workspace *schema.AIWorkSpace) *AIWorkSpaceSnapshot {
	return &AIWorkSpaceSnapshot{
		ID: int64(workspace.ID), Name: workspace.Name, Directories: workspace.GetDirectories(),
	}
}
