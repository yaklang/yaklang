package mcp

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
)

func TestMCPModeBindsDefinitionAndHandlerTogether(t *testing.T) {
	// A neutral catalog entry, two servers and no shared mutable mode.
	set := &ToolSet{Tools: make(map[string]*ToolWithHandler)}
	WithModeTools(func(mode ServerMode) ToolSetOption {
		return WithTool(mcp.NewTool("mode_probe", mcp.WithDescription(string(mode))), func(*MCPServer) server.ToolHandlerFunc {
			return func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return mcp.NewToolResultText(string(mode)), nil
			}
		})
	})(set)
	probe := set.Tools["mode_probe"]
	newServer := func(mode ServerMode) *MCPServer {
		srv, err := NewMCPServer(WithMode(mode), func(cfg *MCPServerConfig) error {
			cfg.enableTools[probe.tool.Name] = probe
			return nil
		})
		require.NoError(t, err)
		return srv
	}
	headless := newServer(ModeHeadless)
	interactive := newServer(ModeInteractive)
	check := func(srv *MCPServer, want string) {
		t.Helper()
		ctx := context.Background()
		list := srv.server.HandleMessage(ctx, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		tools := list.(mcp.JSONRPCResponse).Result.(mcp.ListToolsResult).Tools
		require.Len(t, tools, 1)
		require.Equal(t, want, tools[0].Description)
		reply := srv.server.HandleMessage(ctx, []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"mode_probe","arguments":{}}}`))
		require.Equal(t, mcp.NewToolResultText(want), reply.(mcp.JSONRPCResponse).Result)
		result, err := probe.Invoke(ctx, srv, nil)
		require.NoError(t, err)
		require.Equal(t, mcp.NewToolResultText(want), result)
	}
	check(headless, "headless")
	check(interactive, "interactive")
	check(headless, "headless")
	require.Empty(t, probe.Tool().Description)
}
