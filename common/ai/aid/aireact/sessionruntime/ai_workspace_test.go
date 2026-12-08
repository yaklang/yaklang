package sessionruntime

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aimem"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestReActSessionRuntimeKeepsExistingWorkSpaceBinding(t *testing.T) {
	projectDB, err := consts.CreateProjectDatabase(filepath.Join(t.TempDir(), "workspace-binding-project.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projectDB.Close() })

	profileDB, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace-binding-profile.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = profileDB.Close() })
	require.NoError(t, profileDB.AutoMigrate(&schema.AIWorkSpace{}).Error)

	bound := &schema.AIWorkSpace{Name: "bound-workspace"}
	bound.SetDirectories([]string{"/bound"})
	require.NoError(t, profileDB.Create(bound).Error)

	sessionID := "workspace-binding-" + uuid.NewString()
	_, err = yakit.CreateOrUpdateAISessionMetaOnStart(projectDB, sessionID, &ypb.AIStartParams{
		WorkSpaceId: int64(bound.ID),
	}, time.Now())
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	runtime := New(func() *gorm.DB { return projectDB }, WithProfileDatabase(func() *gorm.DB { return profileDB })).(*reActSessionRuntime)
	options := aiWorkSpaceTestReActOptions()
	connection, err := runtime.connectWithOptions(ctx, ConnectRequest{StartParams: &ypb.AIStartParams{
		TimelineSessionID:    sessionID,
		WorkSpaceId:          999,
		DisableAISearchForge: true,
	}}, nil, false, options...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })

	cfg := connection.(*reActConnection).react.GetConfig().(*aicommon.Config)
	require.EqualValues(t, bound.ID, cfg.AIWorkSpaceID, "the durable binding must win over a reconnect request")

	meta, err := yakit.GetAISessionMetaBySessionID(projectDB, sessionID)
	require.NoError(t, err)
	require.EqualValues(t, bound.ID, meta.WorkSpaceID)
}

func TestReActSessionRuntimeProvidesProfileDBToWorkspaceMonitor(t *testing.T) {
	projectDB, err := consts.CreateProjectDatabase(filepath.Join(t.TempDir(), "workspace-runtime-project.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projectDB.Close() })

	profileDB, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace-runtime-profile.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = profileDB.Close() })
	require.NoError(t, profileDB.AutoMigrate(&schema.AIWorkSpace{}).Error)

	workspace := &schema.AIWorkSpace{Name: "runtime-monitor-workspace"}
	workspace.SetDirectories([]string{"/runtime/a"})
	require.NoError(t, profileDB.Create(workspace).Error)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	runtime := New(func() *gorm.DB { return projectDB }, WithProfileDatabase(func() *gorm.DB { return profileDB })).(*reActSessionRuntime)
	options := aiWorkSpaceTestReActOptions()
	connection, err := runtime.connectWithOptions(ctx, ConnectRequest{StartParams: &ypb.AIStartParams{
		TimelineSessionID:    "runtime-ai-workspace-monitor",
		WorkSpaceId:          int64(workspace.ID),
		DisableAISearchForge: true,
	}}, nil, false, options...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })

	cfg := connection.(*reActConnection).react.GetConfig().(*aicommon.Config)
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
	wait(func() bool {
		return strings.Contains(aicommon.RenderTimelineFrozenOpen(cfg.Timeline).Open, "workspace_initial")
	})

	workspace.SetDirectories([]string{"/runtime/a", "/runtime/b"})
	require.NoError(t, profileDB.Model(&schema.AIWorkSpace{}).Where("id = ?", workspace.ID).Updates(map[string]any{
		"directories": workspace.Directories,
	}).Error)
	wait(func() bool {
		return strings.Contains(aicommon.RenderTimelineFrozenOpen(cfg.Timeline).Open, "/runtime/b")
	})
}

// TestReActSessionRuntimeBindsDefaultWorkSpaceOnStart verifies that a session
// started without a WorkSpaceId is bound to the default workspace immediately
// and that the binding is stored in its own column.
func TestReActSessionRuntimeBindsDefaultWorkSpaceOnStart(t *testing.T) {
	projectDB, err := consts.CreateProjectDatabase(filepath.Join(t.TempDir(), "ws-default-project.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projectDB.Close() })

	profileDB, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "ws-default-profile.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = profileDB.Close() })
	require.NoError(t, profileDB.AutoMigrate(&schema.AIWorkSpace{}).Error)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	runtime := New(func() *gorm.DB { return projectDB }, WithProfileDatabase(func() *gorm.DB { return profileDB })).(*reActSessionRuntime)
	options := aiWorkSpaceTestReActOptions()

	sessionID := "runtime-default-workspace-" + uuid.NewString()
	connection, err := runtime.connectWithOptions(ctx, ConnectRequest{StartParams: &ypb.AIStartParams{
		TimelineSessionID:    sessionID,
		DisableAISearchForge: true,
	}}, nil, false, options...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })

	cfg := connection.(*reActConnection).react.GetConfig().(*aicommon.Config)
	defaultID := cfg.AIWorkSpaceID
	require.Greater(t, defaultID, int64(0), "a session without a workspace must fall back to the default workspace")

	meta, err := yakit.GetAISessionMetaBySessionID(projectDB, sessionID)
	require.NoError(t, err)
	require.EqualValues(t, defaultID, meta.WorkSpaceID,
		"the resolved default workspace must be persisted in the session column")

	params, err := yakit.GetAISessionMetaStartParamsBySessionID(projectDB, sessionID)
	require.NoError(t, err)
	require.Zero(t, params.GetWorkSpaceId(), "start_params must not duplicate the workspace binding")

	var workspace schema.AIWorkSpace
	require.NoError(t, profileDB.Where("id = ?", defaultID).First(&workspace).Error)
	require.Equal(t, yakit.DefaultAIWorkSpaceName, workspace.Name)
}

func TestReActSessionRuntimeCreatesDedicatedWorkSpaceAndReconnects(t *testing.T) {
	projectDB, err := consts.CreateProjectDatabase(filepath.Join(t.TempDir(), "workspace-create-project.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projectDB.Close() })
	profileDB, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace-create-profile.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = profileDB.Close() })
	require.NoError(t, profileDB.AutoMigrate(&schema.AIWorkSpace{}).Error)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	runtime := New(func() *gorm.DB { return projectDB }, WithProfileDatabase(func() *gorm.DB { return profileDB })).(*reActSessionRuntime)
	sessionID := "runtime-create-workspace-" + uuid.NewString()
	request := ConnectRequest{StartParams: &ypb.AIStartParams{TimelineSessionID: sessionID, DisableAISearchForge: true}}
	connection, err := runtime.connectWithOptions(ctx, request, nil, false, aiWorkSpaceTestReActOptions()...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })
	cfg := connection.(*reActConnection).react.GetConfig().(*aicommon.Config)
	defaultID := cfg.GetAIWorkSpaceID()
	primary := filepath.Join(t.TempDir(), "z-primary")
	created, err := cfg.ManageAIWorkSpace("create", "dedicated", primary, []string{filepath.Join(t.TempDir(), "a-other")})
	require.NoError(t, err)
	require.NotEqual(t, defaultID, created.ID)
	meta, err := yakit.GetAISessionMetaBySessionID(projectDB, sessionID)
	require.NoError(t, err)
	require.Equal(t, created.ID, meta.WorkSpaceID)
	require.NoError(t, connection.Close())
	// A new runtime must restore the dedicated binding even if the client still
	// sends its old default workspace ID.
	request.StartParams.WorkSpaceId = defaultID
	reconnected, err := runtime.connectWithOptions(ctx, request, nil, false, aiWorkSpaceTestReActOptions()...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reconnected.Close() })
	restored := reconnected.(*reActConnection).react.GetConfig().(*aicommon.Config)
	require.NotSame(t, cfg, restored)
	require.Equal(t, created.ID, restored.GetAIWorkSpaceID())
	require.Equal(t, created, restored.Timeline.CurrentAIWorkSpaceSnapshot())
	updated, err := restored.ManageAIWorkSpace("update", "", primary, nil)
	require.NoError(t, err)
	require.Equal(t, []string{primary}, updated.Directories)
}

// TestReActSessionRuntimeIgnoresStartParamsForExistingSession verifies the
// session field rule: an existing session row without a binding (e.g. created
// before workspace support) binds the default workspace at next start instead
// of accepting the requested id. Start params only select a workspace while
// creating a brand-new session.
func TestReActSessionRuntimeIgnoresStartParamsForExistingSession(t *testing.T) {
	projectDB, err := consts.CreateProjectDatabase(filepath.Join(t.TempDir(), "ws-existing-project.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projectDB.Close() })

	profileDB, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "ws-existing-profile.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = profileDB.Close() })
	require.NoError(t, profileDB.AutoMigrate(&schema.AIWorkSpace{}).Error)

	sessionID := "runtime-existing-workspace-" + uuid.NewString()
	_, err = yakit.CreateOrUpdateAISessionMetaOnStart(projectDB, sessionID, &ypb.AIStartParams{}, time.Now())
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	runtime := New(func() *gorm.DB { return projectDB }, WithProfileDatabase(func() *gorm.DB { return profileDB })).(*reActSessionRuntime)
	options := aiWorkSpaceTestReActOptions()
	connection, err := runtime.connectWithOptions(ctx, ConnectRequest{StartParams: &ypb.AIStartParams{
		TimelineSessionID:    sessionID,
		WorkSpaceId:          999,
		DisableAISearchForge: true,
	}}, nil, false, options...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })

	cfg := connection.(*reActConnection).react.GetConfig().(*aicommon.Config)
	defaultID := cfg.AIWorkSpaceID
	require.Greater(t, defaultID, int64(0), "an existing session must bind the default workspace")
	require.NotEqualValues(t, 999, defaultID, "start params must not bind an existing session")

	meta, err := yakit.GetAISessionMetaBySessionID(projectDB, sessionID)
	require.NoError(t, err)
	require.EqualValues(t, defaultID, meta.WorkSpaceID)

	var workspace schema.AIWorkSpace
	require.NoError(t, profileDB.Where("id = ?", defaultID).First(&workspace).Error)
	require.Equal(t, yakit.DefaultAIWorkSpaceName, workspace.Name)
}

// aiWorkSpaceTestReActOptions keeps the runtime tests on the same lightweight
// ReAct configuration so each test only expresses its workspace scenario.
func aiWorkSpaceTestReActOptions() []aicommon.ConfigOption {
	return []aicommon.ConfigOption{
		aicommon.WithMemoryTriage(aimem.NewMockMemoryTriage()),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithDisableSessionTitleGeneration(true),
		aicommon.WithDisableIntentRecognition(true),
		aicommon.WithDisablePerception(true),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithGenerateReport(false),
		aicommon.WithDisableDynamicPlanning(true),
		aicommon.WithPeriodicVerificationInterval(0),
		aicommon.WithDisableIncreaseIteration(true),
		aicommon.WithDisableToolUse(true),
	}
}
