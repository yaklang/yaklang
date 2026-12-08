package aicommon

import (
	"os"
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
// restored timelines also follow the session column, never a stale default ID.
func (c *Config) syncAIWorkSpaceBinding() {
	db := c.aiWorkSpaceBindingDatabase()
	if db == nil || strings.TrimSpace(c.PersistentSessionId) == "" {
		return
	}
	meta, err := yakit.GetAISessionMetaBySessionID(db, c.PersistentSessionId)
	if err != nil || meta.WorkSpaceID <= 0 {
		return
	}
	if current := c.Timeline.CurrentAIWorkSpaceSnapshot(); current != nil && current.ID != meta.WorkSpaceID {
		c.Timeline.ClearAIWorkSpace(c.AcquireId(), current.ID)
	}
	if c.GetAIWorkSpaceID() != meta.WorkSpaceID {
		atomic.StoreInt64(&c.AIWorkSpaceID, meta.WorkSpaceID)
	}
}

// ManageAIWorkSpace is the session-scoped natural-language action backend.
// Directories is a complete replacement, with primary first. It edits only
// references, never creates, moves or removes the referenced disk content.
func (c *Config) ManageAIWorkSpace(operation, name, primary string, directories []string) (*AIWorkSpaceSnapshot, error) {
	if c == nil || c.Timeline == nil || strings.TrimSpace(c.PersistentSessionId) == "" {
		return nil, utils.Error("workspace management requires a persistent session")
	}
	c.aiWorkSpaceStateMu.Lock()
	defer c.aiWorkSpaceStateMu.Unlock()
	db := c.aiWorkSpaceDatabase()
	if db == nil {
		return nil, utils.Error("workspace database is unavailable")
	}
	c.syncAIWorkSpaceBinding()
	workspaceID := c.GetAIWorkSpaceID()
	if operation == "get" {
		workspace, err := yakit.GetAIWorkSpaceByID(db, workspaceID)
		if err != nil {
			return nil, err
		}
		return aiWorkSpaceSnapshot(workspace), nil
	}
	if operation != "create" && operation != "update" {
		return nil, utils.Error("workspace operation must be get, create or update")
	}
	primary = strings.TrimSpace(primary)
	if primary == "" {
		return nil, utils.Error("primary_directory is required; removing the primary directory requires a replacement")
	}
	// As with CRUD, a directory reference need not exist yet. An existing file
	// cannot be the base for relative paths, however.
	if info, err := os.Stat(primary); err == nil && !info.IsDir() {
		return nil, utils.Error("primary_directory must be a directory, not a file")
	}
	workspace := &schema.AIWorkSpace{Name: strings.TrimSpace(name)}
	workspace.SetDirectories(append([]string{primary}, directories...))
	if operation == "create" {
		if err := yakit.CreateAISessionWorkSpace(c.aiWorkSpaceBindingDatabase(), db, c.PersistentSessionId, workspaceID, workspace); err != nil {
			return nil, err
		}
		// Only explicit creation replaces a default binding. Clear its Timeline
		// state before applying the new workspace's initial snapshot.
		if current := c.Timeline.CurrentAIWorkSpaceSnapshot(); current != nil && current.ID != int64(workspace.ID) {
			c.Timeline.ClearAIWorkSpace(c.AcquireId(), current.ID)
		}
		atomic.StoreInt64(&c.AIWorkSpaceID, int64(workspace.ID))
	} else {
		current, err := yakit.GetAIWorkSpaceByID(db, workspaceID)
		if err != nil {
			return nil, err
		}
		if current.Name == yakit.DefaultAIWorkSpaceName {
			return nil, utils.Error("create a dedicated workspace before editing directories; the default workspace is shared")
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
