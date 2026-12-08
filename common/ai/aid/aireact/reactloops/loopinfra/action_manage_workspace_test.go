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
	fallback := &schema.AIWorkSpace{Name: yakit.DefaultAIWorkSpaceName}
	fallback.SetDirectories([]string{t.TempDir()})
	require.NoError(t, yakit.CreateAIWorkSpace(db, fallback))
	session := &schema.AISession{SessionID: "action-workspace", WorkSpaceID: int64(fallback.ID)}
	require.NoError(t, db.Create(session).Error)
	ctx := context.Background()
	cfg := aicommon.NewConfig(ctx, aicommon.WithPersistentSessionId(session.SessionID),
		aicommon.WithAIWorkSpaceID(int64(fallback.ID)), aicommon.WithAIWorkSpaceMonitorDB(func() *gorm.DB { return db }),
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
	primary, secondary := t.TempDir(), t.TempDir()
	require.Contains(t, invoke(map[string]any{"operation": "create", "name": "dedicated", "primary_directory": primary, "directories": []string{secondary}}, false), `"name":"dedicated"`)
	id := cfg.GetAIWorkSpaceID()
	require.NotEqual(t, int64(fallback.ID), id)
	for _, invalid := range []any{nil, "bad", []int{7}, []any{nil}} {
		receipt := invoke(map[string]any{"operation": "update", "primary_directory": primary, "directories": invalid}, false)
		require.NotContains(t, receipt, `"id":`)
		stored, err := yakit.GetAIWorkSpaceByID(db, id)
		require.NoError(t, err)
		require.Equal(t, []string{primary, secondary}, stored.GetDirectories())
	}
	require.Contains(t, invoke(map[string]any{"operation": "update", "primary_directory": "", "directories": []string{}}, false), "primary_directory is required")
	require.Contains(t, invoke(map[string]any{"operation": "update", "primary_directory": secondary, "directories": []string{}}, true), secondary)
	stored, err := yakit.GetAIWorkSpaceByID(db, id)
	require.NoError(t, err)
	require.Equal(t, []string{secondary}, stored.GetDirectories())
	require.Contains(t, invoke(map[string]any{"operation": "get"}, false), secondary)
}
