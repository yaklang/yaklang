package reactloops

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSubAgentHidesWorkspaceManagementSchemas(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(map[bool]string{false: "text", true: "native"}[native], func(t *testing.T) {
			loop := newCallAILoopTransactionTestLoop(t, native, nil)
			loop.actions.Set("manage_workspace", &LoopAction{ActionType: "manage_workspace"})
			loop.actions.Set("finish", &LoopAction{ActionType: "finish"})
			text, tools, err := loop.prepareLoopActionSchemas(nil)
			require.NoError(t, err)
			require.Contains(t, text+tools, "manage_workspace")
			for _, option := range DefaultSubAgentLoopOptions() {
				option(loop)
			}
			text, tools, err = loop.prepareLoopActionSchemas(nil)
			require.NoError(t, err)
			require.NotContains(t, text+tools, "manage_workspace")
			require.Contains(t, text+tools, "finish")
			require.NotContains(t, loop.lastNativeActionNames, "manage_workspace")
		})
	}
}
