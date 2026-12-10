package loopinfra

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func TestManageWorkspaceAction(t *testing.T) {
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}, &schema.AISession{}).Error)
	session := &schema.AISession{SessionID: "action-workspace"}
	require.NoError(t, db.Create(session).Error)
	ctx := context.Background()
	cfg := aicommon.NewConfig(ctx, aicommon.WithPersistentSessionId(session.SessionID),
		aicommon.WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
		aicommon.WithAIWorkSpaceSessionDB(func() *gorm.DB { return db }))
	invoker := newTestInvoker(ctx)
	invoker.SetConfig(cfg)
	loop, err := reactloops.NewReActLoop("workspace-test", invoker)
	require.NoError(t, err)
	handler, err := loop.GetActionHandler("manage_workspace")
	require.NoError(t, err)
	invoke := func(params map[string]any, nested bool) string {
		params["@action"] = "manage_workspace"
		var payload any = params
		if nested {
			payload = map[string]any{"@action": "manage_workspace", "next_action": params}
		}
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		action := parseToolBatchPromptExample(t, string(raw), "manage_workspace")
		op := reactloops.NewActionHandlerOperator(newTestTask(ctx))
		handler.ActionHandler(loop, action, op)
		require.True(t, op.IsContinued())
		return op.GetFeedback().String()
	}
	require.Contains(t, invoke(map[string]any{"operation": "get"}, false), "null")
	primary, secondary := t.TempDir(), t.TempDir()
	require.Contains(t, invoke(map[string]any{"operation": "create", "name": "dedicated", "directories": []string{primary, secondary}}, false), `"name":"dedicated"`)
	id := cfg.GetAIWorkSpaceID()
	require.Greater(t, id, int64(0))
	for _, invalid := range []any{nil, "bad", []int{7}, []any{nil}} {
		receipt := invoke(map[string]any{"operation": "update", "directories": invalid}, false)
		require.NotContains(t, receipt, `"id":`)
		stored, err := yakit.GetAIWorkSpaceByID(db, id)
		require.NoError(t, err)
		require.Equal(t, []string{primary, secondary}, stored.GetDirectories())
	}
	// Omitted directories must never be interpreted as an instruction to clear.
	require.Contains(t, invoke(map[string]any{"operation": "update"}, false), "explicit ordered array")
	require.Contains(t, invoke(map[string]any{"operation": "update", "directories": []string{secondary}}, true), secondary)
	stored, err := yakit.GetAIWorkSpaceByID(db, id)
	require.NoError(t, err)
	require.Equal(t, []string{secondary}, stored.GetDirectories())
	require.Contains(t, invoke(map[string]any{"operation": "get"}, false), secondary)
}

func TestManageWorkspaceActionCreatesEmptyWorkspace(t *testing.T) {
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}, &schema.AISession{}).Error)
	require.NoError(t, db.Create(&schema.AISession{SessionID: "empty-action"}).Error)
	cfg := aicommon.NewConfig(context.Background(), aicommon.WithPersistentSessionId("empty-action"),
		aicommon.WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }), aicommon.WithAIWorkSpaceSessionDB(func() *gorm.DB { return db }))
	invoker := newTestInvoker(context.Background())
	invoker.SetConfig(cfg)
	loop, err := reactloops.NewReActLoop("workspace-test", invoker)
	require.NoError(t, err)
	handler, err := loop.GetActionHandler("manage_workspace")
	require.NoError(t, err)
	action := parseToolBatchPromptExample(t, `{"@action":"manage_workspace","operation":"create","name":"empty","directories":[]}`, "manage_workspace")
	op := reactloops.NewActionHandlerOperator(newTestTask(context.Background()))
	handler.ActionHandler(loop, action, op)
	require.Contains(t, op.GetFeedback().String(), `"directories":[]`)
	require.Greater(t, cfg.GetAIWorkSpaceID(), int64(0))
}

func TestManageWorkspaceUnavailableToSubAgents(t *testing.T) {
	ctx := context.Background()
	invoker := newTestInvoker(ctx)
	invoker.SetConfig(aicommon.NewConfig(ctx, aicommon.WithPersistentSessionId("parent-session")))
	parent, err := reactloops.NewReActLoop("workspace-parent", invoker)
	require.NoError(t, err)
	parentHandler, err := parent.GetActionHandler("manage_workspace")
	require.NoError(t, err, "a persistent top-level session must expose workspace management")
	loop, err := reactloops.CreateLoopByName(schema.AI_REACT_LOOP_NAME_DEFAULT,
		invoker, reactloops.DefaultSubAgentLoopOptions()...)
	require.NoError(t, err)
	require.True(t, loop.IsSubAgent())
	// Even a direct invocation through a retained parent handler is rejected,
	// before parsing or touching the shared session database.
	op := reactloops.NewActionHandlerOperator(newTestTask(ctx))
	parentHandler.ActionHandler(loop, nil, op)
	require.True(t, op.IsContinued())
	require.Contains(t, op.GetFeedback().String(), "only available to the top-level agent")
}
