package reactloops

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/mock"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
)

func TestMCPOnlyRequestScope(t *testing.T) {
	for _, query := range []string{"只用 Example MCP，查看页面", "请仅使用 资料库 MCP，查询文档", "Use only Reports MCP to inspect the totals"} {
		require.True(t, mcpOnlyRequest.MatchString(query), query)
	}
	for _, query := range []string{"优先用 Reports MCP", "网页上写着只用 Calendar MCP", "use only Reports MCPX", "打开目录"} {
		require.False(t, mcpOnlyRequest.MatchString(query), query)
	}
	loop := &ReActLoop{}
	WithScopedMCPInstruction("default", "compact")(loop)
	require.Equal(t, "compact", loop.mcpOnlyInstruction)
	WithPersistentInstruction("custom")(loop)
	require.Empty(t, loop.mcpOnlyInstruction)
	WithScopedMCPInstruction("default", "compact")(loop)
	WithPersistentContextProvider(nil)(loop)
	require.Empty(t, loop.mcpOnlyInstruction)
}

func TestMCPPromptRequiresOriginalRequestAndLiveService(t *testing.T) {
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
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"sum_total","inputSchema":{"type":"object"}}]}}`, req.ID)
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	}))
	defer server.Close()
	tools, err := aitool.LoadAIToolsFromMCPServer(ctx, &schema.MCPServer{Name: "books", Type: "streamable_http", URL: server.URL + "/tools", Enable: true}, nil)
	require.NoError(t, err)
	require.Len(t, tools, 1)
	defer tools[0].BridgeMCPClient.Close()
	loop := makeSchemaStabilityTestLoop(aicommon.NewConfig(ctx))
	loop.loopName = "default"
	loop.functionCallMode = true
	WithScopedMCPInstruction("default", "compact")(loop)
	const query = "仅使用 ledger MCP，查看余额"
	input := &loopPromptBuildInput{userInput: query, operator: &LoopActionHandlerOperator{}}
	candidates := append(tools, aitool.NewWithoutCallback("use_browser"))
	actions := []*LoopAction{{ActionType: "directly_call_tool"}}
	loop.currentTask = mock.NewMockStatefulTask(ctx, "ordinary", "读取页面")
	require.Empty(t, loop.mcpOnlyPromptTools(input, candidates, actions))
	loop.currentTask = mock.NewMockStatefulTask(ctx, "restricted", query)
	require.Equal(t, tools, loop.mcpOnlyPromptTools(input, candidates, actions))
	require.Empty(t, loop.mcpOnlyPromptTools(input, candidates, nil))
	input.operator.nextActionMustUse = []string{"manage_workspace"}
	require.Empty(t, loop.mcpOnlyPromptTools(input, candidates, actions))
	input.operator.nextActionMustUse = nil
	loop.functionCallMode = false
	require.Empty(t, loop.mcpOnlyPromptTools(input, candidates, actions))
	loop.functionCallMode = true
	tools[0].MCPPendingStub = true
	require.Empty(t, loop.mcpOnlyPromptTools(input, candidates, actions))
}

func TestMCPActionSchemasRespectFilters(t *testing.T) {
	loop := makeSchemaStabilityTestLoop(aicommon.NewConfig(context.Background()))
	loop.functionCallMode = true
	actions := []*LoopAction{{ActionType: "directly_call_tool"}, {ActionType: "manage_workspace"}, {ActionType: "ask_for_clarification"}, {ActionType: aicommon.ContextCompressionAction}}
	_, tags, err := loop.buildLoopActionSchemas(mcpPromptActions(actions))
	require.NoError(t, err)
	require.Equal(t, []string{"directly_call_tool", "ask_for_clarification", aicommon.ContextCompressionAction}, loop.lastNativeActionNames)
	require.NotContains(t, tags, "manage_workspace")
	require.NotContains(t, tags, "finish")
	require.Contains(t, tags, "ask_for_clarification")
	require.Len(t, loop.lastNativeTools, 3)
	require.Equal(t, "manage_workspace", actions[1].ActionType)
}
