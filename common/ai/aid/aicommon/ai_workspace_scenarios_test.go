package aicommon

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// Exercise the complete replacements produced by manage_workspace. Model
// instructions choose append/remove/promote; the backend preserves that order.
func TestManageAIWorkSpaceDirectoryLifecycle(t *testing.T) {
	db := newAIWorkSpaceMonitorTestDB(t)
	require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
	require.NoError(t, db.Create(&schema.AISession{SessionID: "directory-lifecycle"}).Error)
	provider := func() *gorm.DB { return db }
	cfg := NewTestConfig(context.Background(), WithPersistentSessionId("directory-lifecycle"),
		WithAIWorkSpaceMonitorDB(provider), WithAIWorkSpaceSessionDB(provider))
	require.NoError(t, cfg.EnsureImplicitWorkDir())
	implicit := cfg.GetImplicitWorkDir()
	t.Cleanup(func() { _ = os.RemoveAll(implicit) })
	require.True(t, cfg.StartAIWorkSpaceMonitor())
	t.Cleanup(cfg.StopAIWorkSpaceMonitor)
	artifacts := t.TempDir()
	cfg.SetWorkDir(artifacts)
	cwd, err := os.Getwd()
	require.NoError(t, err)
	current, err := cfg.ManageAIWorkSpace("get", "", nil)
	require.NoError(t, err)
	require.Nil(t, current)
	require.Nil(t, cfg.Timeline.CurrentAIWorkSpaceSnapshot())

	root := t.TempDir()
	app, docs, extra := filepath.Join(root, "z-app"), filepath.Join(root, "a-docs"), filepath.Join(root, "m-extra")
	for _, dir := range []string{app, docs, extra, artifacts} {
		require.NoError(t, os.MkdirAll(dir, 0700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("keep"), 0600))
	}
	created, err := cfg.ManageAIWorkSpace("create", "project", []string{app, docs})
	require.NoError(t, err)
	require.Equal(t, []string{app, docs}, created.Directories)
	observer := NewTestConfig(context.Background(), WithAIWorkSpaceID(created.ID), WithAIWorkSpaceMonitorDB(provider))
	require.True(t, observer.StartAIWorkSpaceMonitor())
	t.Cleanup(observer.StopAIWorkSpaceMonitor)

	cases := []struct {
		name      string
		input     []string
		want      []string
		unchanged bool
	}{
		{"append", []string{app, docs, extra}, []string{app, docs, extra}, false},
		{"duplicate append", []string{app, docs, extra, docs}, []string{app, docs, extra}, true},
		{"reorder secondary directories", []string{app, extra, docs}, []string{app, extra, docs}, false},
		{"set primary", []string{docs, app, extra}, []string{docs, app, extra}, false},
		{"remove primary", []string{app, extra}, []string{app, extra}, false},
		{"remove secondary", []string{app}, []string{app}, false},
		{"remove all", []string{}, []string{}, false},
		{"clear again", []string{}, []string{}, true},
		{"append to empty", []string{extra}, []string{extra}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg.Timeline.FreezeAll()
			base := RenderTimelineFrozenOpen(cfg.Timeline).AIWorkSpaceContext
			before := countActiveAIWorkSpaceItems(cfg.Timeline)
			updated, err := cfg.ManageAIWorkSpace("update", "", tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.want, updated.Directories)
			require.Equal(t, created.ID, updated.ID)
			stored, err := yakit.GetAIWorkSpaceByID(db, created.ID)
			require.NoError(t, err)
			require.Equal(t, tc.want, stored.GetDirectories())
			waitForAIWorkSpaceTimeline(t, 2*time.Second, func() bool {
				return reflect.DeepEqual(tc.want, observer.Timeline.CurrentAIWorkSpaceSnapshot().Directories)
			})
			blocks := RenderTimelineFrozenOpen(cfg.Timeline)
			require.Equal(t, base, blocks.AIWorkSpaceContext, "live updates must not rewrite the frozen prompt prefix")
			if tc.unchanged {
				require.Empty(t, blocks.Open)
				require.Equal(t, before, countActiveAIWorkSpaceItems(cfg.Timeline))
			} else {
				require.Contains(t, blocks.Open, "replaces earlier workspace directory state")
				if len(tc.want) == 0 {
					require.Empty(t, stored.GetPrimaryDirectory())
					require.Contains(t, blocks.Open, "primary directory: none\ndirectories: []")
					require.Contains(t, blocks.Open, "Use the Session working dir from Environment")
				} else {
					require.Equal(t, tc.want[0], stored.GetPrimaryDirectory())
					require.Contains(t, blocks.Open, "primary directory: "+tc.want[0])
					require.Contains(t, blocks.Open, "directories:\n- "+strings.Join(tc.want, "\n- "))
				}
			}
			// Listing is read-only. Even clearing all references retains identity.
			listed, err := cfg.ManageAIWorkSpace("get", "", nil)
			require.NoError(t, err)
			require.Equal(t, updated, listed)
			require.Equal(t, blocks.Open, RenderTimelineFrozenOpen(cfg.Timeline).Open)
			meta, err := yakit.GetAISessionMetaBySessionID(db, cfg.PersistentSessionId)
			require.NoError(t, err)
			require.Equal(t, created.ID, meta.WorkSpaceID)
			require.Equal(t, updated, cfg.Timeline.CurrentAIWorkSpaceSnapshot())
			raw, err := MarshalTimeline(cfg.Timeline)
			require.NoError(t, err)
			restored, err := UnmarshalTimeline(raw)
			require.NoError(t, err)
			require.Equal(t, updated, restored.CurrentAIWorkSpaceSnapshot())
			// Workspace references are prompt state, not process cwd or artifacts.
			require.Equal(t, artifacts, cfg.GetOrCreateWorkDir())
			require.Equal(t, implicit, cfg.GetImplicitWorkDir())
			require.NotEqual(t, artifacts, implicit)
			now, err := os.Getwd()
			require.NoError(t, err)
			require.Equal(t, cwd, now)
			for _, dir := range []string{app, docs, extra, artifacts} {
				content, err := os.ReadFile(filepath.Join(dir, "keep.txt"))
				require.NoError(t, err)
				require.Equal(t, "keep", string(content))
			}
		})
	}
}

func TestAIWorkSpaceMonitorCoalescesUpdatesAndReloadsAfterReconnect(t *testing.T) {
	db := newAIWorkSpaceMonitorTestDB(t)
	workspace := &schema.AIWorkSpace{Name: "shared"}
	workspace.SetDirectories([]string{"/original"})
	require.NoError(t, db.Create(workspace).Error)
	unrelated := &schema.AIWorkSpace{Name: "unrelated"}
	unrelated.SetDirectories([]string{"/unrelated"})
	require.NoError(t, db.Create(unrelated).Error)
	provider := func() *gorm.DB { return db }
	start := func(id int64, options ...ConfigOption) *Config {
		cfg := NewTestConfig(context.Background(), append([]ConfigOption{
			WithAIWorkSpaceID(id), WithAIWorkSpaceMonitorDB(provider),
		}, options...)...)
		require.True(t, cfg.StartAIWorkSpaceMonitor())
		t.Cleanup(cfg.StopAIWorkSpaceMonitor)
		return cfg
	}
	first, second, other := start(int64(workspace.ID)), start(int64(workspace.ID)), start(int64(unrelated.ID))
	first.Timeline.FreezeAll()
	offline, err := MarshalTimeline(first.Timeline)
	require.NoError(t, err)
	first.StopAIWorkSpaceMonitor()
	// Burst updates can coalesce into one wakeup; the last committed row wins.
	for _, dirs := range [][]string{{"/original", "/app"}, {"/app", "/original"}, {}, {"/docs", "/app"}} {
		workspace.SetDirectories(dirs)
		require.NoError(t, db.Model(&schema.AIWorkSpace{}).Where("id = ?", workspace.ID).Update("directories", workspace.Directories).Error)
	}
	want := []string{"/docs", "/app"}
	waitForAIWorkSpaceTimeline(t, 2*time.Second, func() bool {
		return reflect.DeepEqual(want, second.Timeline.CurrentAIWorkSpaceSnapshot().Directories)
	})
	require.Equal(t, []string{"/original"}, first.Timeline.CurrentAIWorkSpaceSnapshot().Directories)
	other.refreshAIWorkSpaceFromDB(provider)
	require.Equal(t, []string{"/unrelated"}, other.Timeline.CurrentAIWorkSpaceSnapshot().Directories)
	require.Equal(t, 1, countActiveAIWorkSpaceItems(other.Timeline))

	restored, err := UnmarshalTimeline(offline)
	require.NoError(t, err)
	// Production restore reassigns persisted IDs before starting the monitor.
	resumed := start(int64(workspace.ID), WithTimeline(restored), WithSequence(restored.GetMaxID()+1))
	require.Equal(t, want, resumed.Timeline.CurrentAIWorkSpaceSnapshot().Directories, "initial reload must supersede persisted stale state before the next prompt")
	blocks := RenderTimelineFrozenOpen(resumed.Timeline)
	require.Contains(t, blocks.AIWorkSpaceContext, "/original")
	require.Contains(t, blocks.Open, "directories:\n- /docs\n- /app")
	require.Contains(t, blocks.Open, "replaces earlier workspace directory state")
	resumed.Timeline.FreezeAll()
	clean := RenderTimelineFrozenOpen(resumed.Timeline).AIWorkSpaceContext
	require.NotContains(t, clean, "/original")
	require.Contains(t, clean, "directories:\n- /docs\n- /app")
	require.Equal(t, 1, countActiveAIWorkSpaceItems(resumed.Timeline))
}
