package buildinaitools

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

func TestMCPScriptToolsRespectRuntimePolicy(t *testing.T) {
	for _, name := range []string{"manage_mcp_server", "mcp_server_echo"} {
		t.Run(name, func(t *testing.T) {
			tool := aitool.NewWithoutCallback(name)
			mgr := NewToolManagerByToolGetter(func() []*aitool.Tool { return []*aitool.Tool{tool} }, WithEnabledTools([]string{name}))
			_, err := mgr.GetToolByName(name)
			require.NoError(t, err)
			mgr.SetDisallowMCPServers(true)
			_, err = mgr.GetToolByName(name)
			require.ErrorContains(t, err, "disabled")
			enabled, err := mgr.GetEnableTools()
			require.NoError(t, err)
			for _, item := range enabled {
				require.NotEqual(t, name, item.Name)
			}
		})
	}
}

func TestRetiredMCPToolsCannotBeRevivedByStoredScripts(t *testing.T) {
	for _, name := range []string{"query_mcp_tools", "call_mcp_tool"} {
		tool := aitool.NewWithoutCallback(name)
		mgr := NewToolManagerByToolGetter(func() []*aitool.Tool { return []*aitool.Tool{tool} }, WithEnableAllTools())
		require.Empty(t, mgr.safeToolsGetter())
		_, err := mgr.GetToolByName(name)
		require.ErrorContains(t, err, "deprecated")
		require.ErrorContains(t, err, "manage_mcp_server")
		require.ErrorContains(t, err, "mcp_<server>_<tool>")
	}
}

func TestMCPUnmountDoesNotRemoveAnotherConnectionsReplacement(t *testing.T) {
	// The server/tool pairs a_b/c and a/b_c yield the same local name.
	old := aitool.NewWithoutCallback("mcp_a_b_c")
	replacement := aitool.NewWithoutCallback(old.Name)
	mgr := NewToolManagerByToolGetter(nil, WithSearchToolEnabled(false), WithForgeSearchToolEnabled(false))
	first, second := &mcpBinding{}, &mcpBinding{}
	first.replace(mgr, []*aitool.Tool{old})
	second.replace(mgr, []*aitool.Tool{replacement})
	first.replace(mgr, nil)
	found, err := mgr.GetToolByName(old.Name)
	require.NoError(t, err)
	require.Same(t, replacement, found)
	second.replace(mgr, nil)
	_, err = mgr.GetToolByName(old.Name)
	require.Error(t, err)
}
