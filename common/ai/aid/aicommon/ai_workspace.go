package aicommon

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// WithAIWorkSpaceID initializes the session workspace binding. Runtime changes
// must use ManageAIWorkSpace so the durable binding and Timeline stay in sync.
func WithAIWorkSpaceID(id int64) ConfigOption {
	return func(c *Config) error {
		if c == nil {
			return nil
		}
		if id < 0 {
			id = 0
		}
		atomic.StoreInt64(&c.AIWorkSpaceID, id)
		return nil
	}
}

func (c *Config) GetAIWorkSpaceID() int64 {
	if c == nil {
		return 0
	}
	return atomic.LoadInt64(&c.AIWorkSpaceID)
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

// WithAIWorkSpaceSessionDB supplies the project database owning the session's
// durable workspace binding. Embedded runtimes may use a non-global database.
func WithAIWorkSpaceSessionDB(db func() *gorm.DB) ConfigOption {
	return func(c *Config) error {
		if c != nil {
			c.aiWorkSpaceSessionDB = db
		}
		return nil
	}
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
	if c.GetAIWorkSpaceID() <= 0 {
		// Sessions with a durable identity or an explicitly injected profile DB
		// receive the default workspace. Pure ephemeral helper runtimes without
		// either do not create profile-DB rows.
		if strings.TrimSpace(c.PersistentSessionId) == "" && c.aiWorkSpaceMonitorDB == nil {
			return false
		}
		workspaceID := yakit.ResolveAISessionWorkSpaceID(c.aiWorkSpaceBindingDatabase(), dbProvider(), c.PersistentSessionId, 0)
		atomic.StoreInt64(&c.AIWorkSpaceID, workspaceID)
		if workspaceID <= 0 {
			return false
		}
		if db, sessionID := c.aiWorkSpaceBindingDatabase(), strings.TrimSpace(c.PersistentSessionId); db != nil && sessionID != "" {
			if err := yakit.BindAISessionWorkSpace(db, sessionID, workspaceID); err != nil {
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
	if c == nil || c.Timeline == nil || dbProvider == nil {
		return
	}
	c.aiWorkSpaceStateMu.Lock()
	defer c.aiWorkSpaceStateMu.Unlock()
	c.syncAIWorkSpaceBinding()
	workspaceID := c.GetAIWorkSpaceID()
	if workspaceID <= 0 {
		return
	}
	db := dbProvider()
	if db == nil {
		return
	}
	workspace, err := yakit.GetAIWorkSpaceByID(db, workspaceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if c.Timeline.ClearAIWorkSpace(c.AcquireId(), workspaceID) {
				c.saveAIWorkSpaceTimeline()
			}
			return
		}
		log.Debugf("AI workspace monitor load %d failed: %v", workspaceID, err)
		return
	}
	snapshot := &AIWorkSpaceSnapshot{
		ID:          int64(workspace.ID),
		Name:        workspace.Name,
		Directories: workspace.GetDirectories(),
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
