package aitool

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/client"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/schema"
)

func TestMCPScopeHonorsDiscoveryOrderAndVisibility(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &sessionMCPClient{ctx: ctx, alias: "docs", info: mcp.Implementation{Name: "index", Title: "知识库"}, instructions: "Search first."}
	other := &sessionMCPClient{ctx: ctx, alias: "notes", info: c.info}
	search := &Tool{Tool: mcp.NewTool("search"), BridgeMCPClient: c}
	read := &Tool{Tool: mcp.NewTool("read"), BridgeMCPClient: c, mcpListIndex: 1}
	note := &Tool{Tool: mcp.NewTool("note"), BridgeMCPClient: other}
	visible := []*Tool{nil, {Tool: mcp.NewTool("cached"), BridgeMCPClient: other, MCPPendingStub: true}, read, search}
	for _, name := range []string{"Docs", "index", "知识库"} {
		selected := NamedMCPTools(visible, name)
		require.Equal(t, []*Tool{search, read}, selected)
		require.Contains(t, MCPToolGuidance(selected), "Search first.")
	}
	require.Same(t, read, visible[2])
	all := append(visible, note)
	require.Empty(t, NamedMCPTools(all, "知识库"))
	require.Equal(t, []string{"note", "search"}, MCPEntryPoints(all))
	require.Equal(t, []string{"read"}, MCPEntryPoints([]*Tool{read}))
	cancel()
	require.Empty(t, NamedMCPTools(visible, "docs"))
	require.Empty(t, MCPEntryPoints(all))
}

type recordedMCPCall struct {
	client.MCPClient
	args map[string]any
}

func (c *recordedMCPCall) CallTool(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	c.args = req.Params.Arguments
	return mcp.NewToolResultText("ok"), nil
}

func TestMCPScopePreservesDeclaredInputAndReviews(t *testing.T) {
	remote := new(recordedMCPCall)
	server := &schema.MCPServer{Name: "reports"}
	for _, readOnly := range []bool{false, true} {
		description := mcp.NewTool("select_runtime", mcp.WithString("runtime_id"))
		description.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: &readOnly}
		tool, err := convertMCPToolToAITool(description, server, remote)
		require.NoError(t, err)
		require.False(t, tool.NoNeedUserReview)
		require.Equal(t, !readOnly, tool.RequireForeground)
		require.Equal(t, !readOnly, tool.RejectInterruptedReplay)
		require.Equal(t, !readOnly, tool.ExclusiveBatchGroup != "")
		_, err = tool.InvokeWithParams(map[string]any{"runtime_id": "east"}, WithRuntimeConfig(&ToolRuntimeConfig{RuntimeID: "internal"}))
		require.NoError(t, err)
		require.Equal(t, map[string]any{"runtime_id": "east"}, remote.args)
		_, err = tool.InvokeWithParams(map[string]any{}, WithRuntimeConfig(&ToolRuntimeConfig{RuntimeID: "internal"}))
		require.NoError(t, err)
		require.Empty(t, remote.args)
	}
}
