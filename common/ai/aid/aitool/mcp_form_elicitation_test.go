package aitool

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/client"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/schema"
)

func TestYTrayDeferredHandoffFollowsTaskContext(t *testing.T) {
	const handoffID = "00000000000000000000000000000001"
	const promptID = "00000000000000000000000000000002"
	for _, stopping := range []bool{false, true} {
		t.Run(fmt.Sprint("stopping=", stopping), func(t *testing.T) {
			sent := make(chan struct{})
			replies := make(chan string, 1)
			fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					ID     json.RawMessage `json:"id"`
					Method string          `json:"method"`
					Params map[string]any  `json:"params"`
				}
				_ = json.NewDecoder(r.Body).Decode(&request)
				w.Header().Set("Content-Type", "application/json")
				reply := func(result any) {
					_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
				}
				switch request.Method {
				case "initialize":
					w.Header().Set(mcp.HeaderSessionID, "fixture")
					reply(map[string]any{"protocolVersion": mcp.LATEST_PROTOCOL_VERSION, "capabilities": map[string]any{}})
				case "notifications/initialized":
					w.WriteHeader(http.StatusAccepted)
				case "tools/call":
					meta, _ := request.Params["_meta"].(map[string]any)
					if meta[mcp.YTrayDeferredHandoffMetadata] != true {
						t.Error("missing deferred handoff opt-in")
					}
					defer close(sent)
					reply(map[string]any{
						"content": []any{}, "structuredContent": map[string]any{"handoff_id": handoffID, "page_id": "p1", "requires_user_action": true},
						"_meta": map[string]any{mcp.YTrayDeferredHandoffMetadata: map[string]any{
							"prompt_id": promptID,
							"form": mcp.FormElicitationRequest{
								Message: "YTray requests confirmation", RequestedSchema: map[string]any{"type": "object"},
								Meta: map[string]any{mcp.YTrayBrowserHandoffMetadata: map[string]any{"id": handoffID}},
							},
						}},
					})
				case mcp.MethodYTrayHandoffComplete:
					if request.Params["prompt_id"] != promptID || r.Header.Get(mcp.HeaderSessionID) != "fixture" {
						t.Error("answer was not scoped to the original handoff and session")
					}
					answer, _ := request.Params["answer"].(map[string]any)
					action, _ := answer["action"].(string)
					if action == "accept" {
						content, _ := answer["content"].(map[string]any)
						if content["confirmation"] != "已完成，继续" {
							t.Error("the validated submission was not returned to the tool")
						}
					}
					replies <- action
					reply(map[string]any{"content": []any{}, "structuredContent": map[string]any{"page_id": "p1", "requires_user_action": action != "accept"}})
				default:
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			}))
			defer fixture.Close()
			transport, err := client.NewStreamableHTTPMCPClient(fixture.URL)
			require.NoError(t, err)
			defer transport.Close()
			var initialize mcp.InitializeRequest
			initialize.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
			initialize.Params.Capabilities.Elicitation = &mcp.ElicitationCapabilities{Form: &struct{}{}}
			initCtx, finishInit := context.WithTimeout(context.Background(), time.Second)
			_, err = transport.Initialize(initCtx, initialize)
			finishInit()
			require.NoError(t, err)

			task, stopTask := context.WithCancel(context.Background())
			defer stopTask()
			runtime := &ToolRuntimeConfig{RequestQuestion: func(ctx context.Context, question interaction.QuestionRequest) (*interaction.Submission, error) {
				<-sent
				_, deadline := ctx.Deadline()
				require.False(t, deadline, "the HTTP request deadline must not bound the question")
				require.Equal(t, handoffID, question.YTrayHandoffID)
				require.Equal(t, "YTray requests confirmation", question.Form.Title)
				require.Equal(t, "object", question.Form.Schema["type"])
				if stopping {
					stopTask()
					return nil, ctx.Err()
				}
				return &interaction.Submission{Values: map[string]any{"confirmation": "已完成，继续"}}, nil
			}}
			var request mcp.CallToolRequest
			request.Params.Name = "browser_click"
			result, err := runtime.callWithDeferredYTrayHandoff(task, transport, request, "ytray-browser")
			wantAnswer := "accept"
			if stopping {
				wantAnswer = "cancel"
				require.ErrorIs(t, err, context.Canceled)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, wantAnswer, <-replies)
			require.NotContains(t, result.Meta, mcp.YTrayDeferredHandoffMetadata)
			require.True(t, strings.Contains(string(result.StructuredContent), `"page_id":"p1"`))
		})
	}
}

func TestYTrayHandoffRequiresTheLocalToolAndNegotiatedForm(t *testing.T) {
	formCapability := make(chan bool, 1)
	deferredCall := make(chan bool, 1)
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Capabilities mcp.ClientCapabilities `json:"capabilities"`
				Meta         map[string]any         `json:"_meta"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch request.Method {
		case "initialize":
			elicitation := request.Params.Capabilities.Elicitation
			formCapability <- elicitation != nil && elicitation.Form != nil
			w.Header().Set(mcp.HeaderSessionID, "fixture")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","serverInfo":{"name":"ytray-browser","version":"test"},"capabilities":{}}}`, request.ID)
		case "tools/list":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"browser_request_handoff","inputSchema":{"type":"object"},"_meta":{%q:true,%q:true}}]}}`,
				request.ID, mcp.YTrayBrowserHandoffMetadata, mcp.YTrayDeferredHandoffMetadata)
		case "tools/call":
			deferredCall <- request.Params.Meta[mcp.YTrayDeferredHandoffMetadata] == true
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"fixture"}]}}`, request.ID)
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	}))
	defer testServer.Close()
	endpoint := testServer.URL + "/browser/mcp"
	transport, err := client.NewStreamableHTTPMCPClient(endpoint)
	require.NoError(t, err)
	defer transport.Close()
	tool := &mcp.Tool{Name: "browser_request_handoff", Meta: map[string]any{mcp.YTrayBrowserHandoffMetadata: true}}
	server := &schema.MCPServer{Name: "ytray-browser", Type: "streamable_http", URL: endpoint}
	require.False(t, acceptsLocalYTrayHandoff(server, tool, transport))

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var request mcp.InitializeRequest
	request.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	request.Params.Capabilities.Elicitation = &mcp.ElicitationCapabilities{Form: &struct{}{}}
	_, err = transport.Initialize(ctx, request)
	require.NoError(t, err)
	require.True(t, <-formCapability)
	require.True(t, acceptsLocalYTrayHandoff(server, tool, transport))
	converted, err := convertMCPToolToAITool(tool, server, transport)
	require.NoError(t, err)
	require.True(t, converted.YTrayHandoff)
	require.True(t, converted.AcceptsYTrayHandoff)
	require.True(t, converted.RequireForeground)
	require.Equal(t, "browser_request_handoff", tool.Name)

	server.URL = "http://example.test/browser/mcp"
	require.False(t, acceptsLocalYTrayHandoff(server, tool, transport))
	server.URL = endpoint
	tool.Name = "browser_click"
	converted, err = convertMCPToolToAITool(tool, server, transport)
	require.NoError(t, err)
	require.True(t, converted.AcceptsYTrayHandoff)
	require.False(t, converted.YTrayHandoff, "being able to prompt must not bypass ordinary action review")
	tool.Name = "browser_list_instances"
	require.False(t, acceptsLocalYTrayHandoff(server, tool, transport))
	tool.Name = "browser_request_handoff"
	tool.Meta = nil
	require.False(t, acceptsLocalYTrayHandoff(server, tool, transport))

	for _, config := range []struct {
		name, path string
		handoff    bool
	}{
		{"ytray-browser", "/browser/mcp", true},
		{"ordinary-mcp", "/browser/mcp", false},
		{"ytray-browser", "/mcp", false},
	} {
		t.Run(config.name+config.path, func(t *testing.T) {
			tools, err := LoadAIToolsFromMCPServer(ctx, &schema.MCPServer{
				Name: config.name, Type: "streamable_http", URL: testServer.URL + config.path, Enable: true,
			}, nil)
			require.NoError(t, err)
			require.Len(t, tools, 1)
			t.Cleanup(func() { _ = tools[0].BridgeMCPClient.Close() })
			require.Equal(t, config.handoff, <-formCapability)
			require.Equal(t, config.handoff, tools[0].AcceptsYTrayHandoff)
			require.Equal(t, config.handoff, tools[0].RequireForeground)

			paused := false
			runtime := &ToolRuntimeConfig{
				YTrayHandoff:          tools[0].AcceptsYTrayHandoff,
				StopForBrowserHandoff: func() { paused = true },
				RequestQuestion: func(context.Context, interaction.QuestionRequest) (*interaction.Submission, error) {
					return nil, nil
				},
			}
			_, err = tools[0].Callback(ctx, InvokeParams{}, runtime, io.Discard, io.Discard)
			require.NoError(t, err)
			require.Equal(t, config.handoff, <-deferredCall)
			runtime.stopIfBrowserIsPaused(config.name, &mcp.CallToolResult{
				StructuredContent: json.RawMessage(`{"handoff_id":"fixture","requires_user_action":true}`),
			})
			require.Equal(t, config.handoff, paused)
		})
	}
}
