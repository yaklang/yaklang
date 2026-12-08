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
	for _, withDefault := range []bool{false, true} {
		t.Run(map[bool]string{false: "unbound", true: "default"}[withDefault], func(t *testing.T) {
			db := newAIWorkSpaceMonitorTestDB(t)
			require.NoError(t, db.AutoMigrate(&schema.AISession{}).Error)
			fallback := &schema.AIWorkSpace{Name: yakit.DefaultAIWorkSpaceName}
			fallback.SetDirectories([]string{filepath.Join(t.TempDir(), "default")})
			require.NoError(t, yakit.CreateAIWorkSpace(db, fallback))
			var id int64
			if withDefault {
				id = int64(fallback.ID)
			}
			session := &schema.AISession{SessionID: "manage-workspace", WorkSpaceID: id}
			require.NoError(t, db.Create(session).Error)
			other := &schema.AISession{SessionID: "other-session", WorkSpaceID: int64(fallback.ID)}
			require.NoError(t, db.Create(other).Error)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cfg := NewTestConfig(ctx, WithPersistentSessionId(session.SessionID), WithAIWorkSpaceID(id),
				WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }), WithAIWorkSpaceSessionDB(func() *gorm.DB { return db }))
			var fork *Config
			if withDefault {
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
			_, err := cfg.ManageAIWorkSpace("create", "default", primary, nil)
			require.ErrorContains(t, err, "reserved")
			created, err := cfg.ManageAIWorkSpace("create", "dedicated", primary, []string{secondary, primary})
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
			_, err = cfg.ManageAIWorkSpace("create", "second", secondary, nil)
			require.ErrorContains(t, err, "already has a dedicated workspace")
			_, err = cfg.ManageAIWorkSpace("update", "", " ", nil)
			require.ErrorContains(t, err, "primary_directory is required")
			stored, err := yakit.GetAIWorkSpaceByID(db, created.ID)
			require.NoError(t, err)
			require.Equal(t, created.Directories, stored.GetDirectories())

			// Other sessions bound to this workspace receive directory edits too.
			observer := NewTestConfig(ctx, WithAIWorkSpaceID(created.ID), WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }))
			require.True(t, observer.StartAIWorkSpaceMonitor())
			t.Cleanup(observer.StopAIWorkSpaceMonitor)
			updated, err := cfg.ManageAIWorkSpace("update", "", secondary, nil)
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
			require.Equal(t, created.ID, yakit.ResolveAISessionWorkSpaceID(db, db, session.SessionID, int64(fallback.ID)))
			require.NoError(t, yakit.BindAISessionWorkSpace(db, session.SessionID, int64(fallback.ID)))
			meta, err = yakit.GetAISessionMetaBySessionID(db, session.SessionID)
			require.NoError(t, err)
			require.Equal(t, created.ID, meta.WorkSpaceID)
			raw, err := MarshalTimeline(cfg.Timeline)
			require.NoError(t, err)
			restored, err := UnmarshalTimeline(raw)
			require.NoError(t, err)
			require.Equal(t, updated, restored.CurrentAIWorkSpaceSnapshot())
		})
	}
}

func TestManageAIWorkSpaceRejectsDefaultUpdateAndFilePrimary(t *testing.T) {
	db := newAIWorkSpaceMonitorTestDB(t)
	workspace := &schema.AIWorkSpace{Name: yakit.DefaultAIWorkSpaceName}
	primary := t.TempDir()
	workspace.SetDirectories([]string{primary})
	require.NoError(t, yakit.CreateAIWorkSpace(db, workspace))
	cfg := NewTestConfig(context.Background(), WithPersistentSessionId("test"), WithAIWorkSpaceID(int64(workspace.ID)), WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }))
	_, err := cfg.ManageAIWorkSpace("update", "", primary, nil)
	require.ErrorContains(t, err, "default workspace is shared")
	file := filepath.Join(primary, "keep.txt")
	require.NoError(t, os.WriteFile(file, []byte("keep"), 0600))
	_, err = cfg.ManageAIWorkSpace("create", "new", file, nil)
	require.ErrorContains(t, err, "must be a directory")
	content, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, "keep", string(content))
}
