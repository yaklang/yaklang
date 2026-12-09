package aicommon

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func TestManageAIWorkSpaceCreateUpdateAndRestore(t *testing.T) {
	for _, withMonitor := range []bool{false, true} {
		t.Run(map[bool]string{false: "unbound", true: "monitored-unbound"}[withMonitor], func(t *testing.T) {
			db := newAIWorkSpaceMonitorTestDB(t)
			require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
			fallback := &schema.AIWorkSpace{Name: "other-workspace"}
			fallback.SetDirectories([]string{filepath.Join(t.TempDir(), "other-workspace")})
			require.NoError(t, yakit.CreateAIWorkSpace(db, fallback))
			var id int64
			session := &schema.AISession{SessionID: "manage-workspace", WorkSpaceID: id}
			require.NoError(t, db.Create(session).Error)
			other := &schema.AISession{SessionID: "other-session", WorkSpaceID: int64(fallback.ID)}
			require.NoError(t, db.Create(other).Error)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cfg := NewTestConfig(ctx, WithPersistentSessionId(session.SessionID), WithAIWorkSpaceID(id),
				WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }), WithAIWorkSpaceSessionDB(func() *gorm.DB { return db }))
			var fork *Config
			if withMonitor {
				require.True(t, cfg.StartAIWorkSpaceMonitor())
				t.Cleanup(cfg.StopAIWorkSpaceMonitor)
				cfg.Timeline.FreezeAll()
				fork = NewTestConfig(ctx, ConvertConfigToOptions(cfg)...)
				require.True(t, fork.StartAIWorkSpaceMonitor())
				t.Cleanup(fork.StopAIWorkSpaceMonitor)
			}
			primary := filepath.Join(t.TempDir(), "z-primary")
			secondary := filepath.Join(t.TempDir(), "a-secondary")
			require.NoError(t, os.MkdirAll(primary, 0700))
			file := filepath.Join(primary, "keep.txt")
			require.NoError(t, os.WriteFile(file, []byte("keep"), 0600))
			current, err := cfg.ManageAIWorkSpace("get", "", nil)
			require.NoError(t, err)
			require.Nil(t, current)
			created, err := cfg.ManageAIWorkSpace("create", "dedicated", []string{primary, secondary, primary})
			require.NoError(t, err)
			require.Equal(t, []string{primary, secondary}, created.Directories)
			require.Equal(t, created.ID, cfg.GetAIWorkSpaceID())
			if fork != nil {
				waitForAIWorkSpaceTimeline(t, 2*time.Second, func() bool {
					snapshot := fork.Timeline.CurrentAIWorkSpaceSnapshot()
					return snapshot != nil && snapshot.ID == created.ID && fork.GetAIWorkSpaceID() == created.ID
				})
			}
			meta, err := yakit.GetAISessionMetaBySessionID(db, session.SessionID)
			require.NoError(t, err)
			require.Equal(t, created.ID, meta.WorkSpaceID)
			meta, err = yakit.GetAISessionMetaBySessionID(db, other.SessionID)
			require.NoError(t, err)
			require.EqualValues(t, fallback.ID, meta.WorkSpaceID)
			unchanged, err := yakit.GetAIWorkSpaceByID(db, int64(fallback.ID))
			require.NoError(t, err)
			require.Equal(t, fallback.GetDirectories(), unchanged.GetDirectories())
			cfg.Timeline.FreezeAll()
			prompt := RenderTimelineFrozenOpen(cfg.Timeline).AIWorkSpaceContext
			require.Contains(t, prompt, "primary directory: "+primary)
			require.NotContains(t, prompt, fallback.GetDirectories()[0])
			_, err = cfg.ManageAIWorkSpace("create", "second", []string{secondary})
			require.ErrorContains(t, err, "already has a workspace")
			stored, err := yakit.GetAIWorkSpaceByID(db, created.ID)
			require.NoError(t, err)
			require.Equal(t, created.Directories, stored.GetDirectories())

			// Other sessions bound to this workspace receive directory edits too.
			observer := NewTestConfig(ctx, WithAIWorkSpaceID(created.ID), WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }))
			require.True(t, observer.StartAIWorkSpaceMonitor())
			t.Cleanup(observer.StopAIWorkSpaceMonitor)
			updated, err := cfg.ManageAIWorkSpace("update", "", []string{secondary})
			require.NoError(t, err)
			require.Equal(t, "dedicated", updated.Name)
			require.Equal(t, []string{secondary}, updated.Directories)
			content, err := os.ReadFile(file)
			require.NoError(t, err)
			require.Equal(t, "keep", string(content), "removing a workspace directory must never remove disk files")
			waitForAIWorkSpaceTimeline(t, 2*time.Second, func() bool {
				return len(observer.Timeline.CurrentAIWorkSpaceSnapshot().Directories) == 1
			})
			require.Equal(t, []string{secondary}, observer.Timeline.CurrentAIWorkSpaceSnapshot().Directories)
			require.Equal(t, created.ID, yakit.ResolveAISessionWorkSpaceID(db, session.SessionID, int64(fallback.ID)))
			require.NoError(t, yakit.BindAISessionWorkSpace(db, session.SessionID, int64(fallback.ID)))
			meta, err = yakit.GetAISessionMetaBySessionID(db, session.SessionID)
			require.NoError(t, err)
			require.Equal(t, created.ID, meta.WorkSpaceID)
			raw, err := MarshalTimeline(cfg.Timeline)
			require.NoError(t, err)
			restored, err := UnmarshalTimeline(raw)
			require.NoError(t, err)
			require.Equal(t, updated, restored.CurrentAIWorkSpaceSnapshot())

			cleared, err := cfg.ManageAIWorkSpace("update", "", []string{})
			require.NoError(t, err)
			require.Equal(t, created.ID, cleared.ID)
			require.Empty(t, cleared.Directories)
			require.Equal(t, created.ID, cfg.GetAIWorkSpaceID())
			waitForAIWorkSpaceTimeline(t, 2*time.Second, func() bool {
				current := observer.Timeline.CurrentAIWorkSpaceSnapshot()
				return current != nil && len(current.Directories) == 0
			})
			meta, err = yakit.GetAISessionMetaBySessionID(db, session.SessionID)
			require.NoError(t, err)
			require.Equal(t, created.ID, meta.WorkSpaceID)
			cfg.Timeline.FreezeAll()
			require.NotContains(t, RenderTimelineFrozenOpen(cfg.Timeline).AIWorkSpaceContext, secondary)
			require.FileExists(t, file)
		})
	}
}

func TestManageAIWorkSpaceRejectsFilePrimary(t *testing.T) {
	db := newAIWorkSpaceMonitorTestDB(t)
	workspace := &schema.AIWorkSpace{Name: "other-workspace"}
	primary := t.TempDir()
	workspace.SetDirectories([]string{primary})
	require.NoError(t, yakit.CreateAIWorkSpace(db, workspace))
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
	require.NoError(t, db.Create(&schema.AISession{SessionID: "file-primary", WorkSpaceID: int64(workspace.ID)}).Error)
	cfg := NewTestConfig(context.Background(), WithPersistentSessionId("file-primary"), WithAIWorkSpaceID(int64(workspace.ID)),
		WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }), WithAIWorkSpaceSessionDB(func() *gorm.DB { return db }))
	file := filepath.Join(primary, "keep.txt")
	require.NoError(t, os.WriteFile(file, []byte("keep"), 0600))
	_, err := cfg.ManageAIWorkSpace("update", "", []string{file})
	require.ErrorContains(t, err, "must be a directory")
	content, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, "keep", string(content))
}

func TestManageAIWorkSpaceClearsRetiredDefaultContext(t *testing.T) {
	db := newAIWorkSpaceMonitorTestDB(t)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}, &schema.GeneralStorage{}).Error)
	legacy := &schema.AIWorkSpace{Name: "default"}
	legacy.SetDirectories([]string{t.TempDir()})
	require.NoError(t, yakit.CreateAIWorkSpace(db, legacy))
	session := &schema.AISession{SessionID: "retired-default", WorkSpaceID: int64(legacy.ID)}
	require.NoError(t, db.Create(session).Error)
	cfg := NewTestConfig(context.Background(), WithPersistentSessionId(session.SessionID),
		WithAIWorkSpaceID(int64(legacy.ID)), WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
		WithAIWorkSpaceSessionDB(func() *gorm.DB { return db }))
	require.True(t, cfg.Timeline.ApplyAIWorkSpaceSnapshot(cfg.AcquireId(), aiWorkSpaceSnapshot(legacy)))
	cfg.Timeline.FreezeAll()
	require.True(t, cfg.StartAIWorkSpaceMonitor())
	t.Cleanup(cfg.StopAIWorkSpaceMonitor)
	require.Zero(t, cfg.GetAIWorkSpaceID())
	require.Nil(t, cfg.Timeline.CurrentAIWorkSpaceSnapshot())
	cfg.Timeline.FreezeAll()
	require.Empty(t, RenderTimelineFrozenOpen(cfg.Timeline).AIWorkSpaceContext)
	// The same conversation can now be promoted, with a fresh primary path.
	created, err := cfg.ManageAIWorkSpace("create", "promoted", []string{t.TempDir()})
	require.NoError(t, err)
	require.Greater(t, created.ID, int64(legacy.ID))
	stored, err := yakit.GetAISessionMetaBySessionID(db, session.SessionID)
	require.NoError(t, err)
	require.Equal(t, created.ID, stored.WorkSpaceID)
}

func TestManageAIWorkSpaceNotifiesClientAfterCommit(t *testing.T) {
	db := newAIWorkSpaceMonitorTestDB(t)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
	require.NoError(t, db.Create(&schema.AISession{SessionID: "workspace-client"}).Error)
	events := make(chan *schema.AiOutputEvent, 8)
	cfg := NewTestConfig(context.Background(), WithPersistentSessionId("workspace-client"),
		WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
		WithAIWorkSpaceSessionDB(func() *gorm.DB { return db }),
		WithEventHandler(func(event *schema.AiOutputEvent) {
			if event.NodeId == "ai_workspace_changed" {
				events <- event
			}
		}))
	workspace, err := cfg.ManageAIWorkSpace("create", "client-workspace", []string{"/z", "/a"})
	require.NoError(t, err)
	assertEvent := func(want []string) {
		t.Helper()
		select {
		case event := <-events:
			require.JSONEq(t, `{"session_id":"workspace-client"}`, string(event.Content))
			meta, err := yakit.GetAISessionMetaBySessionID(db, "workspace-client")
			require.NoError(t, err)
			require.Equal(t, workspace.ID, meta.WorkSpaceID)
			stored, err := yakit.GetAIWorkSpaceByID(db, workspace.ID)
			require.NoError(t, err)
			require.Equal(t, want, stored.GetDirectories())
		case <-time.After(2 * time.Second):
			t.Fatal("workspace change notification missing")
		}
	}
	assertEvent([]string{"/z", "/a"})
	_, err = cfg.ManageAIWorkSpace("update", "", []string{})
	require.NoError(t, err)
	assertEvent([]string{})
	_, err = cfg.ManageAIWorkSpace("update", "", []string{})
	require.NoError(t, err)
	require.Empty(t, events, "no-op updates should not notify")
}
