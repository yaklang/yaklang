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
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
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

func TestManageAIWorkSpacePreservesDefaultAndClearsMissingBinding(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary-default", true: "missing-workspace"}[missing], func(t *testing.T) {
			db := newAIWorkSpaceMonitorTestDB(t)
			require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
			legacy := &schema.AIWorkSpace{Name: "default"}
			legacy.SetDirectories([]string{t.TempDir()})
			require.NoError(t, yakit.CreateAIWorkSpace(db, legacy))
			session := &schema.AISession{SessionID: "legacy-session", WorkSpaceID: int64(legacy.ID)}
			require.NoError(t, db.Create(session).Error)
			cfg := NewTestConfig(context.Background(), WithPersistentSessionId(session.SessionID),
				WithAIWorkSpaceID(int64(legacy.ID)), WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
				WithAIWorkSpaceSessionDB(func() *gorm.DB { return db }))
			require.True(t, cfg.Timeline.ApplyAIWorkSpaceSnapshot(cfg.AcquireId(), aiWorkSpaceSnapshot(legacy)))
			cfg.Timeline.FreezeAll()
			if missing {
				require.NoError(t, db.Unscoped().Delete(legacy).Error)
			}
			require.True(t, cfg.StartAIWorkSpaceMonitor())
			t.Cleanup(cfg.StopAIWorkSpaceMonitor)
			stored, err := yakit.GetAISessionMetaBySessionID(db, session.SessionID)
			require.NoError(t, err)
			if !missing {
				require.Equal(t, int64(legacy.ID), stored.WorkSpaceID)
				require.Equal(t, aiWorkSpaceSnapshot(legacy), cfg.Timeline.CurrentAIWorkSpaceSnapshot())
				_, err := cfg.ManageAIWorkSpace("create", "unexpected", []string{})
				require.ErrorContains(t, err, "already has a workspace")
				updated, err := cfg.ManageAIWorkSpace("update", "default", []string{"/docs", "/app"})
				require.NoError(t, err)
				require.Equal(t, []string{"/docs", "/app"}, updated.Directories)
				return
			}
			require.Zero(t, stored.WorkSpaceID)
			require.Zero(t, cfg.GetAIWorkSpaceID())
			require.Nil(t, cfg.Timeline.CurrentAIWorkSpaceSnapshot())
			cfg.Timeline.FreezeAll()
			require.Empty(t, RenderTimelineFrozenOpen(cfg.Timeline).AIWorkSpaceContext)
			created, err := cfg.ManageAIWorkSpace("create", "default", []string{t.TempDir()})
			require.NoError(t, err)
			require.Greater(t, created.ID, int64(legacy.ID))
		})
	}
}

func TestManageAIWorkSpaceJoinMoveAndRestore(t *testing.T) {
	db := newAIWorkSpaceMonitorTestDB(t)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
	require.NoError(t, db.Create(&schema.AISession{SessionID: "SessionA"}).Error)
	source := &schema.AIWorkSpace{Name: "WorkspaceA"}
	source.SetDirectories([]string{"/previous"})
	target := &schema.AIWorkSpace{Name: "WorkspaceB"}
	target.SetDirectories([]string{"/new-primary", "/new-secondary"})
	require.NoError(t, yakit.CreateAIWorkSpace(db, source))
	require.NoError(t, yakit.CreateAIWorkSpace(db, target))
	provider := func() *gorm.DB { return db }
	newConfig := func() *Config {
		return NewTestConfig(context.Background(), WithPersistentSessionId("SessionA"),
			WithAIWorkSpaceMonitorDB(provider), WithAIWorkSpaceSessionDB(provider))
	}
	cfg, observer := newConfig(), newConfig()
	require.True(t, observer.StartAIWorkSpaceMonitor())
	t.Cleanup(observer.StopAIWorkSpaceMonitor)
	artifacts := t.TempDir()
	cfg.SetWorkDir(artifacts)
	joined, err := cfg.ManageAIWorkSpace("join", source.Name, nil)
	require.NoError(t, err)
	require.Equal(t, aiWorkSpaceSnapshot(source), joined)
	require.Equal(t, joined, cfg.Timeline.CurrentAIWorkSpaceSnapshot())
	waitForAIWorkSpaceTimeline(t, 2*time.Second, func() bool {
		return aiWorkSpaceSnapshotEqual(joined, observer.Timeline.CurrentAIWorkSpaceSnapshot())
	})
	cfg.Timeline.FreezeAll()
	_, err = cfg.ManageAIWorkSpace("move", "unknown", nil)
	require.ErrorIs(t, err, yakit.ErrAIWorkSpaceTargetNotFound)
	require.Equal(t, joined, cfg.Timeline.CurrentAIWorkSpaceSnapshot())
	require.Empty(t, RenderTimelineFrozenOpen(cfg.Timeline).Open)

	moved, err := cfg.ManageAIWorkSpace("move", target.Name, nil)
	require.NoError(t, err)
	require.Equal(t, aiWorkSpaceSnapshot(target), moved)
	require.Equal(t, moved.ID, cfg.GetAIWorkSpaceID())
	require.Equal(t, moved, cfg.Timeline.CurrentAIWorkSpaceSnapshot())
	require.Equal(t, artifacts, cfg.GetOrCreateWorkDir())
	waitForAIWorkSpaceTimeline(t, 2*time.Second, func() bool {
		return observer.GetAIWorkSpaceID() == moved.ID && aiWorkSpaceSnapshotEqual(moved, observer.Timeline.CurrentAIWorkSpaceSnapshot())
	})
	blocks := RenderTimelineFrozenOpen(cfg.Timeline)
	require.Contains(t, blocks.AIWorkSpaceContext, "/previous")
	require.Contains(t, blocks.Open, "TOMBSTONE")
	require.Contains(t, blocks.Open, "primary directory: /new-primary")
	_, err = cfg.ManageAIWorkSpace("move", target.Name, nil)
	require.NoError(t, err)
	require.Equal(t, blocks.Open, RenderTimelineFrozenOpen(cfg.Timeline).Open)

	cfg.Timeline.FreezeAll()
	raw, err := MarshalTimeline(cfg.Timeline)
	require.NoError(t, err)
	restored, err := UnmarshalTimeline(raw)
	require.NoError(t, err)
	require.Equal(t, moved, restored.CurrentAIWorkSpaceSnapshot())
	clean := RenderTimelineFrozenOpen(restored).AIWorkSpaceContext
	require.NotContains(t, clean, "/previous")
	require.Contains(t, clean, "directories:\n- /new-primary\n- /new-secondary")
}

func TestCodingWorkspaceIgnoresLiveWorkspaceChanges(t *testing.T) {
	db := newAIWorkSpaceMonitorTestDB(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	cfg := NewTestConfig(context.Background(), WithPersistentSessionId("coding-session"),
		WithAIWorkSpaceID(1), WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
		WithAgentMode(ypb.AgentModeCoding), WithCodingConfig(CodingConfig{WorkspaceID: "1", PrimaryProjectDir: dir}))
	require.False(t, cfg.StartAIWorkSpaceMonitor())
	for _, operation := range []string{"create", "join", "move", "update"} {
		_, err = cfg.ManageAIWorkSpace(operation, "redirect", []string{t.TempDir()})
		require.ErrorContains(t, err, "fixed workspace snapshot", operation)
	}
	require.Equal(t, []string{dir}, cfg.Coding.ProjectDirs())
}
