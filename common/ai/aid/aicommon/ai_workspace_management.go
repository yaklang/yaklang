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

// AIWorkSpaceResult keeps action feedback out of the persistent workspace snapshot.
type AIWorkSpaceResult struct {
	*AIWorkSpaceSnapshot
	Message string `json:"message,omitempty"`
}

func (c *Config) ManageAIWorkSpace(operation, name string, directories []string) (*AIWorkSpaceSnapshot, error) {
	result, err := c.ApplyAIWorkSpaceRequest(AIWorkSpaceRequest{Operation: operation, Name: name, Directories: directories})
	if err != nil || result == nil {
		return nil, err
	}
	return result.AIWorkSpaceSnapshot, nil
}

// ApplyAIWorkSpaceRequest edits only references. Create/update replace the
// complete ordered directory list. Join/move change only this session's binding.
func (c *Config) ApplyAIWorkSpaceRequest(request AIWorkSpaceRequest) (*AIWorkSpaceResult, error) {
	if c == nil || c.Timeline == nil || strings.TrimSpace(c.PersistentSessionId) == "" {
		return nil, utils.Error("workspace management requires a persistent session")
	}
	if c.HasFrozenCodingWorkspace() {
		return nil, utils.Error("coding sessions use a fixed workspace snapshot")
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
	var result *AIWorkSpaceResult
	// Publish while the binding is still protected from workspace deletion.
	publish := func(workspace *schema.AIWorkSpace) {
		snapshot := aiWorkSpaceSnapshot(workspace)
		// A no-op move can still need a fresh snapshot after another client moved the session.
		cleared := snapshot.ID != workspaceID && c.setAIWorkSpaceBinding(snapshot.ID)
		if c.Timeline.ApplyAIWorkSpaceSnapshot(c.AcquireId(), snapshot) || cleared {
			c.saveAIWorkSpaceTimeline()
		}
		result = &AIWorkSpaceResult{AIWorkSpaceSnapshot: snapshot}
		if request.Operation == "move" && snapshot.ID == workspaceID {
			result.Message = "当前会话已在该工作区，无需移动，归属未变。"
		}
	}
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
			return &AIWorkSpaceResult{AIWorkSpaceSnapshot: aiWorkSpaceSnapshot(current)}, nil
		}
		if name := strings.TrimSpace(request.Name); name != "" {
			current.Name = name
		}
		current.SetDirectories(request.Directories)
		if err := yakit.UpdateAIWorkSpace(db, current); err != nil {
			return nil, err
		}
		publish(current)
	case "join", "move":
		if request.Directories != nil {
			return nil, utils.Error("join/move do not accept directories")
		}
		if request.Operation == "join" && workspaceID > 0 {
			return nil, utils.Error("session already has a workspace; use move to switch workspaces")
		}
		_, err := yakit.MoveAISessionWorkSpace(c.aiWorkSpaceBindingDatabase(), db, c.PersistentSessionId, workspaceID, request.WorkspaceID, request.Name, publish)
		if err != nil {
			return nil, err
		}
	case "create":
		workspace := &schema.AIWorkSpace{Name: strings.TrimSpace(request.Name)}
		workspace.SetDirectories(request.Directories)
		if err := yakit.CreateAISessionWorkSpace(c.aiWorkSpaceBindingDatabase(), db, c.PersistentSessionId, workspaceID, workspace, publish); err != nil {
			return nil, err
		}
	default:
		return nil, utils.Error("workspace operation must be get, create, update, join or move")
	}
	return result, nil
}

func aiWorkSpaceSnapshot(workspace *schema.AIWorkSpace) *AIWorkSpaceSnapshot {
	return &AIWorkSpaceSnapshot{
		ID: int64(workspace.ID), Name: workspace.Name, Directories: workspace.GetDirectories(),
	}
}
