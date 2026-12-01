package aicommon

import (
	"errors"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// WithAIWorkSpaceID binds a session config to an AI workspace. The identity is
// immutable for the life of the session; only the workspace directory set may
// change through Timeline deltas.
func WithAIWorkSpaceID(id int64) ConfigOption {
	return func(c *Config) error {
		if c == nil {
			return nil
		}
		if id < 0 {
			id = 0
		}
		c.AIWorkSpaceID = id
		return nil
	}
}

// WithAIWorkSpaceSnapshot supplies an already-resolved workspace snapshot.
// gRPC entry points use this to avoid depending on the process-global profile
// database when the Server owns an isolated profile database.
func WithAIWorkSpaceSnapshot(snapshot *AIWorkSpaceSnapshot) ConfigOption {
	return func(c *Config) error {
		if c == nil {
			return nil
		}
		c.aiWorkSpaceSnapshot = cloneAIWorkSpaceSnapshot(NormalizeAIWorkSpaceSnapshot(snapshot))
		if c.aiWorkSpaceSnapshot != nil {
			c.AIWorkSpaceID = c.aiWorkSpaceSnapshot.ID
		}
		return nil
	}
}

func (c *Config) GetAIWorkSpaceID() int64 {
	if c == nil {
		return 0
	}
	return c.AIWorkSpaceID
}

// InitializeAIWorkSpaceContext loads the configured workspace from the profile
// database and appends its initial Timeline snapshot. It is idempotent: a
// restored Timeline with the same state produces no new item.
func (c *Config) InitializeAIWorkSpaceContext() bool {
	if c == nil || c.AIWorkSpaceID <= 0 || c.Timeline == nil {
		return false
	}
	snapshot := cloneAIWorkSpaceSnapshot(c.aiWorkSpaceSnapshot)
	if snapshot == nil {
		db := consts.GetGormProfileDatabase()
		if db == nil {
			return false
		}
		workspace, err := yakit.GetAIWorkSpaceByID(db, c.AIWorkSpaceID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// The workspace was deleted while the session was stopped. Keep the
				// session unbound instead of restoring a stale directory list.
				c.Timeline.ClearAIWorkSpace(c.AcquireId(), c.AIWorkSpaceID)
			}
			log.Warnf("load AI workspace %d for session failed: %v", c.AIWorkSpaceID, err)
			return false
		}
		snapshot = &AIWorkSpaceSnapshot{
			ID:          int64(workspace.ID),
			Name:        workspace.Name,
			Directories: workspace.GetDirectories(),
			Revision:    workspace.UpdatedAt.UnixMilli(),
		}
	}
	return c.Timeline.ApplyAIWorkSpaceSnapshot(c.AcquireId(), snapshot)
}
