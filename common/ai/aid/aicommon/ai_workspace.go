package aicommon

import (
	"context"
	"errors"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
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

// WithAIWorkSpaceMonitorDB injects the profile database used by the workspace
// monitor. Production sessions use the process-global profile database; tests
// and embedded servers can provide their own handle.
func WithAIWorkSpaceMonitorDB(db func() *gorm.DB) ConfigOption {
	return func(c *Config) error {
		if c == nil {
			return nil
		}
		c.aiWorkSpaceMonitorDB = db
		return nil
	}
}

func (c *Config) GetAIWorkSpaceID() int64 {
	if c == nil {
		return 0
	}
	return c.AIWorkSpaceID
}

// StartAIWorkSpaceMonitor attaches a GORM-hook-backed monitor to this config.
// It loads the current workspace once, then reloads it when the profile DB
// reports a committed AI workspace write. Starting twice is a no-op. All
// Timeline mutations still flow through the same structured workspace delta
// path as the initial bind.
func (c *Config) StartAIWorkSpaceMonitor() bool {
	if c == nil || c.Timeline == nil {
		return false
	}
	dbProvider := c.aiWorkSpaceMonitorDB
	if dbProvider == nil {
		dbProvider = consts.GetGormProfileDatabase
	}
	if c.AIWorkSpaceID <= 0 {
		// Sessions with a durable identity or an explicitly injected profile DB
		// receive the default workspace. Pure ephemeral helper runtimes without
		// either do not create profile-DB rows.
		if strings.TrimSpace(c.PersistentSessionId) == "" && c.aiWorkSpaceMonitorDB == nil {
			return false
		}
		c.AIWorkSpaceID = yakit.ResolveAISessionWorkSpaceID(c.GetDB(), dbProvider(), c.PersistentSessionId, 0)
		if c.AIWorkSpaceID <= 0 {
			return false
		}
		if db, sessionID := c.GetDB(), strings.TrimSpace(c.PersistentSessionId); db != nil && sessionID != "" {
			if err := yakit.BindAISessionWorkSpace(db, sessionID, c.AIWorkSpaceID); err != nil {
				log.Warnf("persist AI session workspace binding failed: %v", err)
			}
		}
	}
	c.aiWorkSpaceMonitorMu.Lock()
	if c.aiWorkSpaceMonitorCancel != nil {
		c.aiWorkSpaceMonitorMu.Unlock()
		return false
	}
	changes, unsubscribe := schema.SubscribeAIWorkSpaceChanges()
	ctx, cancel := context.WithCancel(c.GetContext())
	done := make(chan struct{})
	c.aiWorkSpaceMonitorCancel = cancel
	c.aiWorkSpaceMonitorDone = done
	c.aiWorkSpaceMonitorUnsubscribe = unsubscribe
	c.aiWorkSpaceMonitorMu.Unlock()

	// Apply the initial state synchronously so the first prompt already sees it.
	// The subscription is installed first, so a write racing this load still
	// schedules another refresh.
	c.refreshAIWorkSpaceFromDB(dbProvider)

	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-changes:
				c.refreshAIWorkSpaceFromDB(dbProvider)
			}
		}
	}()
	return true
}

// StopAIWorkSpaceMonitor cancels the watcher and waits for it to exit. Safe to
// call multiple times.
func (c *Config) StopAIWorkSpaceMonitor() {
	if c == nil {
		return
	}
	c.aiWorkSpaceMonitorMu.Lock()
	cancel := c.aiWorkSpaceMonitorCancel
	done := c.aiWorkSpaceMonitorDone
	unsubscribe := c.aiWorkSpaceMonitorUnsubscribe
	c.aiWorkSpaceMonitorCancel = nil
	c.aiWorkSpaceMonitorDone = nil
	c.aiWorkSpaceMonitorUnsubscribe = nil
	c.aiWorkSpaceMonitorMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	if unsubscribe != nil {
		unsubscribe()
	}
}

func (c *Config) refreshAIWorkSpaceFromDB(dbProvider func() *gorm.DB) {
	if c == nil || c.Timeline == nil || c.AIWorkSpaceID <= 0 || dbProvider == nil {
		return
	}
	db := dbProvider()
	if db == nil {
		return
	}
	workspace, err := yakit.GetAIWorkSpaceByID(db, c.AIWorkSpaceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if c.Timeline.ClearAIWorkSpace(c.AcquireId(), c.AIWorkSpaceID) {
				c.saveAIWorkSpaceTimeline()
			}
			return
		}
		log.Debugf("AI workspace monitor load %d failed: %v", c.AIWorkSpaceID, err)
		return
	}
	snapshot := &AIWorkSpaceSnapshot{
		ID:          int64(workspace.ID),
		Name:        workspace.Name,
		Directories: workspace.GetDirectories(),
		Revision:    workspace.UpdatedAt.UnixMilli(),
	}
	if c.Timeline.ApplyAIWorkSpaceSnapshot(c.AcquireId(), snapshot) {
		c.saveAIWorkSpaceTimeline()
	}
}

// saveAIWorkSpaceTimeline persists the updated workspace mutation when the
// session already has a durable runtime row. Before that row exists, normal
// session initialization persists the current Timeline including the mutation.
func (c *Config) saveAIWorkSpaceTimeline() {
	if c == nil || c.Timeline == nil || c.PersistentSessionId == "" || c.DatabaseRecordID == 0 {
		return
	}
	db := c.GetDB()
	if db == nil {
		return
	}
	c.Timeline.Save(db, c.PersistentSessionId)
}
