package reactloops

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
)

func TestSubAgentWorkspaceActionPolicy(t *testing.T) {
	identities := []struct {
		name string
		mark func(*ReActLoop)
	}{
		{"default_options", func(loop *ReActLoop) {
			for _, option := range DefaultSubAgentLoopOptions() {
				option(loop)
			}
		}},
		{"custom_builder_depth", func(loop *ReActLoop) { loop.Set(SubAgentDepthLoopVar, 1) }},
		{"task_identity", func(loop *ReActLoop) {
			task := aicommon.NewStatefulTaskBase("workspace-child", "", context.Background(), nil, true)
			task.SetSubAgent(true)
			loop.SetCurrentTask(task)
		}},
	}
	for _, native := range []bool{false, true} {
		for _, identity := range identities {
			t.Run(map[bool]string{false: "text", true: "native"}[native]+"/"+identity.name, func(t *testing.T) {
				loop := newCallAILoopTransactionTestLoop(t, native, nil)
				loop.actions.Set("manage_workspace", &LoopAction{ActionType: "manage_workspace"})
				loop.actions.Set("finish", &LoopAction{ActionType: "finish"})
				_, err := loop.GetActionHandler("manage_workspace")
				require.NoError(t, err, "top-level workspace management remains available")
				text, tools, err := loop.prepareLoopActionSchemas(nil)
				require.NoError(t, err)
				require.Contains(t, text+tools, "manage_workspace")
				identity.mark(loop)
				text, tools, err = loop.prepareLoopActionSchemas(nil)
				require.NoError(t, err)
				require.NotContains(t, text+tools, "manage_workspace")
				require.Contains(t, text+tools, "finish")
				require.NotContains(t, loop.lastNativeActionNames, "manage_workspace")
				require.NotContains(t, loop.GetAllActionNames(), "manage_workspace")
				_, err = loop.GetActionHandler("manage_workspace")
				require.ErrorContains(t, err, "denied by runtime policy", "hidden actions must also be blocked at execution lookup")
			})
		}
	}
}
