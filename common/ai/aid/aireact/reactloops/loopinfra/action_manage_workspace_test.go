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
	_, err = parent.GetActionHandler("manage_workspace")
	require.NoError(t, err, "a persistent top-level session must expose workspace management")
	loop, err := reactloops.CreateLoopByName(schema.AI_REACT_LOOP_NAME_DEFAULT,
		invoker, reactloops.DefaultSubAgentLoopOptions()...)
	require.NoError(t, err)
	require.True(t, loop.IsSubAgent())
	require.NotContains(t, loop.GetAllActionNames(), "manage_workspace")
	_, err = loop.GetActionHandler("manage_workspace")
	require.ErrorContains(t, err, "denied by runtime policy")
}

func TestManageWorkspaceSelectExisting(t *testing.T) {
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "workspace.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AIWorkSpace{}, &schema.AISession{}).Error)
	require.NoError(t, db.Create(&schema.AISession{SessionID: "select"}).Error)
	ctx := context.Background()
	provider := func() *gorm.DB { return db }
	cfg := aicommon.NewConfig(ctx, aicommon.WithPersistentSessionId("select"),
		aicommon.WithAIWorkSpaceMonitorDB(provider), aicommon.WithAIWorkSpaceSessionDB(provider),
		aicommon.WithAllowRequireForUserInteract(true), aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`))
	invoker := newTestInvoker(ctx)
	invoker.SetConfig(cfg)
	loop, err := reactloops.NewReActLoop("workspace-test", invoker)
	require.NoError(t, err)
	handler, err := loop.GetActionHandler("manage_workspace")
	require.NoError(t, err)
	task := newTestTask(ctx)
	invoke := func(params string, next ...string) string {
		t.Helper()
		action := parseToolBatchPromptExample(t, `{"@action":"manage_workspace",`+params+`}`, "manage_workspace")
		op := reactloops.NewActionHandlerOperator(task)
		handler.ActionHandler(loop, action, op)
		require.True(t, op.IsContinued())
		require.ElementsMatch(t, next, op.GetNextActionMustUse())
		return op.GetFeedback().String()
	}
	require.JSONEq(t, "[]", invoke(`"operation":"list"`))
	require.Contains(t, invoke(`"operation":"join"`), "没有可选择")
	task = newTestTask(ctx)
	for _, name := range []string{"WorkspaceA", "WorkspaceB"} {
		workspace := &schema.AIWorkSpace{Name: name}
		workspace.SetDirectories([]string{"/" + name})
		require.NoError(t, yakit.CreateAIWorkSpace(db, workspace))
	}
	require.JSONEq(t, `[{"id":1,"name":"WorkspaceA"},{"id":2,"name":"WorkspaceB"}]`, invoke(`"operation":"list"`))
	for _, params := range []string{`"operation":"join"`, `"operation":"join","name":"Workspace"`, `"operation":"join","workspace_id":999`} {
		reply := invoke(params, "ask_for_clarification")
		require.Contains(t, reply, "在当前任务内等待用户选择")
		require.NotContains(t, reply, "下一轮")
		require.Contains(t, reply, "WorkspaceA")
		require.Contains(t, reply, "WorkspaceB")
		require.NotContains(t, reply, "/WorkspaceA")
	}
	for _, id := range []string{"0", "-1", "1.5", "null", `"1"`} {
		require.Contains(t, invoke(`"operation":"join","name":"WorkspaceA","workspace_id":`+id), "workspace_id")
	}
	require.Contains(t, invoke(`"operation":"join","name":"WorkspaceA","directories":[]`), "do not accept directories")
	require.Zero(t, cfg.GetAIWorkSpaceID())
	require.Contains(t, invoke(`"next_action":{"operation":"join","workspace_id":1}`), "/WorkspaceA")
	require.Contains(t, invoke(`"operation":"join","name":"WorkspaceB"`), "already has a workspace")
	for _, target := range []string{`"name":" WorkspaceA "`, `"workspace_id":1`, `"name":"WorkspaceA","workspace_id":1`} {
		require.JSONEq(t, `{"id":1,"name":"WorkspaceA","directories":["/WorkspaceA"],"message":"当前会话已在该工作区，无需移动，归属未变。"}`,
			invoke(`"operation":"move",`+target))
	}
	// A matching ID alone is insufficient when the supplied name disagrees.
	require.Contains(t, invoke(`"operation":"move","workspace_id":1,"name":"WorkspaceB"`, "ask_for_clarification"), "缺少明确匹配的目标")
	cfg.SetClarificationPolicy(func() (bool, bool, int64) { return true, false, 1 })
	async := invoke(`"operation":"move"`, "ask_for_clarification_async")
	require.Contains(t, async, "WorkspaceB")
	require.Contains(t, async, "异步提供选项")
	require.NotContains(t, async, "在当前任务内等待用户选择")
	cfg.SetClarificationPolicy(nil)
	require.NoError(t, aicommon.WithAllowRequireForUserInteract(false)(cfg))
	reply := invoke(`"operation":"move"`)
	require.Contains(t, reply, "先完成不依赖目标工作区的任务")
	require.Contains(t, reply, "下一轮")
	require.NotContains(t, reply, "WorkspaceA")
	require.Contains(t, reply, "WorkspaceB")
	require.Contains(t, invoke(`"operation":"move","name":"WorkspaceB"`), "等待用户下一轮")
	require.EqualValues(t, 1, cfg.GetAIWorkSpaceID())
	meta, err := yakit.GetAISessionMetaBySessionID(db, "select")
	require.NoError(t, err)
	require.EqualValues(t, 1, meta.WorkSpaceID)
	task = newTestTask(ctx)
	require.JSONEq(t, `{"id":2,"name":"WorkspaceB","directories":["/WorkspaceB"]}`, invoke(`"operation":"move","name":"WorkspaceB"`))
	require.EqualValues(t, 2, cfg.GetAIWorkSpaceID())

	// Another client has already moved the session. Refresh the prompt state
	// even though this request must not report a second move.
	_, err = yakit.MoveAISessionWorkSpace(db, db, "select", 2, 1, "")
	require.NoError(t, err)
	require.Contains(t, invoke(`"operation":"move","workspace_id":1`), "当前会话已在该工作区")
	require.Equal(t, &aicommon.AIWorkSpaceSnapshot{ID: 1, Name: "WorkspaceA", Directories: []string{"/WorkspaceA"}},
		cfg.Timeline.CurrentAIWorkSpaceSnapshot())
}
