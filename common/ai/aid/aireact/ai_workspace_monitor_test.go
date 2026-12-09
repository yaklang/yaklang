package aireact

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestNewReActStartsAIWorkSpaceMonitor(t *testing.T) {
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "react-workspace-monitor.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}).Error)

	workspace := &schema.AIWorkSpace{Name: "react-monitor-workspace"}
	workspace.SetDirectories([]string{"/workspace/a"})
	require.NoError(t, db.Create(workspace).Error)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	react, err := NewReAct(
		aicommon.WithContext(ctx),
		aicommon.WithAIWorkSpaceID(int64(workspace.ID)),
		aicommon.WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableMemoryTriage(true),
		aicommon.WithDisableToolUse(true),
		aicommon.WithDisallowMCPServers(true),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		if cfg, ok := react.GetConfig().(*aicommon.Config); ok {
			cfg.StopAIWorkSpaceMonitor()
		}
	})

	wait := func(condition func() bool) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if condition() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("timed out waiting for workspace Timeline state")
	}
	cfg := react.GetConfig().(*aicommon.Config)
	wait(func() bool {
		return strings.Contains(aicommon.RenderTimelineFrozenOpen(cfg.Timeline).Open, "workspace_initial")
	})

	workspace.SetDirectories([]string{"/workspace/a", "/workspace/b"})
	require.NoError(t, db.Model(&schema.AIWorkSpace{}).Where("id = ?", workspace.ID).Updates(map[string]any{
		"directories": workspace.Directories,
	}).Error)
	wait(func() bool {
		return strings.Contains(aicommon.RenderTimelineFrozenOpen(cfg.Timeline).Open, "/workspace/b")
	})
}

func TestNewReActKeepsAIWorkSpaceUnbound(t *testing.T) {
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "react-default-workspace.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}).Error)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	react, err := NewReAct(
		aicommon.WithContext(ctx),
		aicommon.WithPersistentSessionId("default-workspace-session"),
		aicommon.WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableMemoryTriage(true),
		aicommon.WithDisableToolUse(true),
		aicommon.WithDisallowMCPServers(true),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		if cfg, ok := react.GetConfig().(*aicommon.Config); ok {
			cfg.StopAIWorkSpaceMonitor()
		}
	})

	cfg := react.GetConfig().(*aicommon.Config)
	require.Zero(t, cfg.GetAIWorkSpaceID())
	require.Nil(t, cfg.Timeline.CurrentAIWorkSpaceSnapshot())
	var count int64
	require.NoError(t, db.Model(&schema.AIWorkSpace{}).Count(&count).Error)
	require.Zero(t, count, "starting a session must not create a workspace")
}

func TestAIWorkSpaceImplicitSessionWorkDirsSurviveReconnect(t *testing.T) {
	for _, bound := range []bool{false, true} {
		t.Run(map[bool]string{false: "unbound", true: "empty-workspace"}[bound], func(t *testing.T) {
			db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "empty-workspace.db"))
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}).Error)
			workspace := &schema.AIWorkSpace{Name: "empty-workspace"}
			workspace.SetDirectories(nil)
			if bound {
				require.NoError(t, yakit.CreateAIWorkSpace(db, workspace))
			}
			project := consts.GetGormProjectDatabase()
			firstSession, secondSession := uuid.NewString(), uuid.NewString()
			for _, id := range []string{firstSession, secondSession} {
				_, err := yakit.CreateOrUpdateAISessionMetaOnStart(project, id, &ypb.AIStartParams{WorkSpaceId: int64(workspace.ID)}, time.Now())
				require.NoError(t, err)
			}
			start := func(id string) (*ReAct, func()) {
				ctx, cancel := context.WithCancel(context.Background())
				r, err := NewTestReAct(aicommon.WithContext(ctx), aicommon.WithPersistentSessionId(id),
					aicommon.WithAIWorkSpaceID(int64(workspace.ID)), aicommon.WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
					aicommon.WithAIWorkSpaceSessionDB(func() *gorm.DB { return project }), aicommon.WithNoOpMemoryTriage(),
					aicommon.WithDisableSessionTitleGeneration(true), aicommon.WithDisableAutoSkills(true), aicommon.WithDisallowMCPServers(true))
				require.NoError(t, err)
				stop := func() { cancel(); r.WaitLifecycleStopped() }
				t.Cleanup(stop)
				return r, stop
			}
			first, stop := start(firstSession)
			implicit := first.config.GetImplicitWorkDir()
			require.DirExists(t, implicit)
			require.Equal(t, filepath.Join(consts.GetDefaultYakitBaseDir(), "memfit-work-space", time.Now().Format("2006-01-02")), filepath.Dir(implicit))
			require.NoError(t, os.WriteFile(filepath.Join(implicit, "source.txt"), []byte("source"), 0600))
			first.ensureWorkDirectory("first")
			dir := first.config.GetOrCreateWorkDir()
			require.NotEqual(t, dir, implicit)
			artifact := first.EmitFileArtifactWithExt("result", ".txt", "output")
			require.Equal(t, dir, filepath.Dir(artifact), "artifact emitters must continue writing to aispace")
			require.FileExists(t, artifact)
			require.DirExists(t, dir)
			require.Equal(t, time.Now().Format("2006-01-02"), filepath.Base(filepath.Dir(dir)))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("keep"), 0600))
			first.config.GetTimeline().FreezeAll()
			first.config.GetTimeline().Save(project, firstSession)
			stop()

			second, _ := start(secondSession)
			second.ensureWorkDirectory("second")
			require.NotEqual(t, dir, second.config.GetOrCreateWorkDir(), "sessions must not share artifacts")
			require.NotEqual(t, implicit, second.config.GetImplicitWorkDir(), "sessions must not share an implicit working directory")
			resumed, _ := start(firstSession)
			require.Equal(t, implicit, resumed.config.GetImplicitWorkDir())
			require.FileExists(t, filepath.Join(implicit, "source.txt"))
			require.Equal(t, dir, resumed.config.GetConfiguredWorkDir())
			resumed.ensureWorkDirectory("resumed")
			require.Equal(t, dir, resumed.config.GetOrCreateWorkDir())
			require.FileExists(t, filepath.Join(dir, "keep.txt"))
			snapshot := resumed.config.GetTimeline().CurrentAIWorkSpaceSnapshot()
			if bound {
				require.NotNil(t, snapshot)
				require.EqualValues(t, workspace.ID, snapshot.ID)
				require.Empty(t, snapshot.Directories)
				stored, err := yakit.GetAIWorkSpaceByID(db, int64(workspace.ID))
				require.NoError(t, err)
				require.Empty(t, stored.GetDirectories(), "the session workdir must not be inserted into the shared workspace")
			} else {
				require.Zero(t, resumed.config.GetAIWorkSpaceID())
				require.Nil(t, snapshot)
				var count int64
				require.NoError(t, db.Model(&schema.AIWorkSpace{}).Count(&count).Error)
				require.Zero(t, count, "an implicit session directory is not a workspace")
			}
			resumed.config.GetTimeline().FreezeAll()
			materials, err := resumed.GetLoopPromptBaseMaterials(nil, "empty-workspace")
			require.NoError(t, err)
			require.Equal(t, dir, materials.AIArtifactsDir)
			require.Equal(t, implicit, materials.SessionWorkDir)
			if bound {
				require.Contains(t, aicommon.RenderTimelineFrozenOpen(resumed.config.GetTimeline()).AIWorkSpaceContext, "Use the Session working dir from Environment")
			} else {
				require.Empty(t, aicommon.RenderTimelineFrozenOpen(resumed.config.GetTimeline()).AIWorkSpaceContext)
			}
		})
	}
}
