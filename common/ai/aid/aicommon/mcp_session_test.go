package aicommon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/schema"
)

func loadMCPSessionTool(t *testing.T) *aitool.Tool {
	t.Helper()
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage
			Method string
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","serverInfo":{"name":"ledger","version":"1"},"capabilities":{}}}`, req.ID)
		case "tools/list":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"read_page","inputSchema":{"type":"object","properties":{"page_id":{"type":"string"}},"required":["page_id"]}}]}}`, req.ID)
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	}))
	t.Cleanup(server.Close)
	tools, err := aitool.LoadAIToolsFromMCPServer(ctx, &schema.MCPServer{Name: "books_local", Type: "streamable_http", URL: server.URL + "/tools", Enable: true}, nil)
	require.NoError(t, err)
	require.Len(t, tools, 1)
	t.Cleanup(func() { _ = tools[0].BridgeMCPClient.Close() })
	return tools[0]
}

func TestMCPSessionWrapper(t *testing.T) {
	wrapper := &aitool.Tool{Tool: &mcp.Tool{Name: "call_mcp_tool"}}
	name := "mcp_books_local_read_page"
	tool := loadMCPSessionTool(t)
	require.False(t, tool.MatchesMCPSession("books", "local_read_page"))
	require.False(t, tool.MatchesMCPSession("ledger", "read_page"))
	runtime := &aitool.ToolRuntimeConfig{}
	count := 0
	tool.Callback = func(ctx context.Context, p aitool.InvokeParams, rc *aitool.ToolRuntimeConfig, stdout, stderr io.Writer) (any, error) {
		require.Same(t, runtime, rc)
		require.Equal(t, aitool.InvokeParams{"page_id": "p1"}, p)
		count++
		return "readback", nil
	}
	mgr := buildinaitools.NewToolManagerByToolGetter(func() []*aitool.Tool { return []*aitool.Tool{wrapper, tool} },
		buildinaitools.WithEnableAllTools(), buildinaitools.WithSearchToolEnabled(false), buildinaitools.WithForgeSearchToolEnabled(false))
	params := aitool.InvokeParams{"server_name": "books_local", "remote_tool": "read_page", "arguments": map[string]any{"page_id": "p1"}}
	bound, args, err := bindMCPSessionTool(mgr, wrapper, params)
	require.NoError(t, err)
	require.Equal(t, name, bound.Name)
	require.Same(t, tool.Tool, bound.Tool)
	require.Zero(t, count)
	result, err := bound.Callback(context.Background(), args, runtime, io.Discard, io.Discard)
	require.NoError(t, err)
	require.Equal(t, "readback", result)
	require.Equal(t, 1, count)
	for _, invalid := range []any{"[]", []any{}, map[string]any{"page_id": 2}, map[string]any{}} {
		_, _, err = bindMCPSessionTool(mgr, wrapper, aitool.InvokeParams{"server_name": "books_local", "remote_tool": "read_page", "arguments": invalid})
		require.Error(t, err, fmt.Sprint(invalid))
	}
	for _, bad := range []float64{-1, 0, 3601} {
		params["timeout"] = bad
		_, _, err = bindMCPSessionTool(mgr, wrapper, params)
		require.Error(t, err)
	}
	delete(params, "timeout")
	// No cross-runtime lookup or activation of tools outside the enabled set.
	tool.MCPPendingStub = true
	other := buildinaitools.NewToolManagerByToolGetter(nil, buildinaitools.WithOnlyTools(wrapper, tool))
	for _, manager := range []*buildinaitools.AiToolManager{mgr, other, nil} {
		selected, original, err := bindMCPSessionTool(manager, wrapper, params)
		require.NoError(t, err)
		require.Same(t, wrapper, selected)
		require.Equal(t, params, original)
	}
	require.Equal(t, 1, count)
}

func TestMCPSessionReviewUsesActualTool(t *testing.T) {
	ctx := context.Background()
	const remote = "read_page"
	noInvoke := aitool.WithNoRuntimeCallback(func(context.Context, aitool.InvokeParams, io.Writer, io.Writer) (any, error) {
		t.Fatal("review must not execute the tool")
		return nil, nil
	})
	wrapper, err := aitool.New("call_mcp_tool", noInvoke)
	require.NoError(t, err)
	live := loadMCPSessionTool(t)
	for _, server := range []string{"books_local", "books"} {
		t.Run(server, func(t *testing.T) {
			mgr := buildinaitools.NewToolManagerByToolGetter(func() []*aitool.Tool { return []*aitool.Tool{wrapper, live} },
				buildinaitools.WithEnableAllTools(), buildinaitools.WithSearchToolEnabled(false), buildinaitools.WithForgeSearchToolEnabled(false))
			cfg := NewTestConfig(ctx, WithAgreeYOLO(), WithWorkdir(t.TempDir()), WithAiToolManager(mgr), WithDisallowMCPServers(false))
			caller, err := NewToolCaller(ctx, WithToolCaller_AICallerConfig(cfg), WithToolCaller_Task(cfg.DefaultTask), WithToolCaller_Emitter(cfg.Emitter))
			require.NoError(t, err)
			params := aitool.InvokeParams{"server_name": server, "remote_tool": remote, "arguments": map[string]any{"page_id": "p1"}}
			review, err := caller.ReviewToolCall(wrapper, params)
			require.NoError(t, err)
			if server == "books_local" {
				require.Equal(t, live.Name, review.Tool.Name)
				require.Equal(t, "p1", review.Params["page_id"])
			} else {
				require.Same(t, wrapper, review.Tool)
				require.Equal(t, params, review.Params)
			}
		})
	}
}
