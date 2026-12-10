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

// Called under aiWorkSpaceStateMu. Configs forked before explicit creation and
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
	if current := c.Timeline.CurrentAIWorkSpaceSnapshot(); current != nil && current.ID != workspaceID {
		if c.Timeline.ClearAIWorkSpace(c.AcquireId(), current.ID) {
			c.saveAIWorkSpaceTimeline()
		}
	}
	atomic.StoreInt64(&c.AIWorkSpaceID, workspaceID)
	return nil
}

// ManageAIWorkSpace is the session-scoped natural-language action backend.
// Directories is a complete ordered replacement, with primary first. Empty
// directories keep the workspace binding and fall back to the session Artifacts directory. It edits only
// references, never creates, moves or removes the referenced disk content.
func (c *Config) ManageAIWorkSpace(operation, name string, directories []string) (*AIWorkSpaceSnapshot, error) {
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
	if operation == "get" {
		if workspaceID <= 0 {
			return nil, nil
		}
		workspace, err := yakit.GetAIWorkSpaceByID(db, workspaceID)
		if err != nil {
			return nil, err
		}
		return aiWorkSpaceSnapshot(workspace), nil
	}
	if operation != "create" && operation != "update" {
		return nil, utils.Error("workspace operation must be get, create or update")
	}
	workspace := &schema.AIWorkSpace{Name: strings.TrimSpace(name)}
	workspace.SetDirectories(directories)
	if operation == "create" {
		if err := yakit.CreateAISessionWorkSpace(c.aiWorkSpaceBindingDatabase(), db, c.PersistentSessionId, workspaceID, workspace); err != nil {
			return nil, err
		}
		// Clear any restored stale context before applying the first binding.
		if current := c.Timeline.CurrentAIWorkSpaceSnapshot(); current != nil && current.ID != int64(workspace.ID) {
			c.Timeline.ClearAIWorkSpace(c.AcquireId(), current.ID)
		}
		atomic.StoreInt64(&c.AIWorkSpaceID, int64(workspace.ID))
	} else {
		current, err := yakit.GetAIWorkSpaceByID(db, workspaceID)
		if err != nil {
			return nil, err
		}
		workspace.ID = current.ID
		if workspace.Name == "" {
			workspace.Name = current.Name
		}
		if err := yakit.UpdateAIWorkSpace(db, workspace); err != nil {
			return nil, err
		}
	}
	snapshot := aiWorkSpaceSnapshot(workspace)
	if c.Timeline.ApplyAIWorkSpaceSnapshot(c.AcquireId(), snapshot) {
		c.saveAIWorkSpaceTimeline()
	}
	return snapshot, nil
}

func aiWorkSpaceSnapshot(workspace *schema.AIWorkSpace) *AIWorkSpaceSnapshot {
	return &AIWorkSpaceSnapshot{
		ID: int64(workspace.ID), Name: workspace.Name, Directories: workspace.GetDirectories(),
	}
}
