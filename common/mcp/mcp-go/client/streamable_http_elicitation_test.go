package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

func TestStreamableHTTPMCPFormElicitation(t *testing.T) {
	for _, action := range []string{"accept", "cancel"} {
		t.Run(action, func(t *testing.T) {
			type message struct {
				ID     json.RawMessage           `json:"id"`
				Method string                    `json:"method"`
				Params json.RawMessage           `json:"params"`
				Result mcp.FormElicitationResult `json:"result"`
			}
			initialized := make(chan mcp.InitializeRequest, 1)
			replies := make(chan message, 1)
			posted := make(chan message, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					w.WriteHeader(http.StatusOK)
					return
				}
				if r.Method != http.MethodPost {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				var incoming message
				if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				switch incoming.Method {
				case "initialize":
					rec := mcp.InitializeRequest{}
					if err := json.Unmarshal(incoming.Params, &rec.Params); err != nil {
						http.Error(w, err.Error(), http.StatusBadRequest)
						return
					}
					initialized <- rec
					w.Header().Set(mcp.HeaderSessionID, "handoff-fixture")
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","serverInfo":{"name":"fixture","version":"1"},"capabilities":{}}}`, incoming.ID)
				case "tools/call":
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"id\":\"form-1\",\"method\":\"elicitation/create\",\"params\":{\"message\":\"Complete the local check\",\"requestedSchema\":{\"type\":\"object\",\"properties\":{\"confirmed\":{\"type\":\"boolean\"}}}}}\n\n")
					w.(http.Flusher).Flush()
					select {
					case reply := <-replies:
						fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"structuredContent\":{\"action\":%q},\"content\":[]}}\n\n", incoming.ID, reply.Result.Action)
					case <-r.Context().Done():
					}
				case "":
					if r.Header.Get(mcp.HeaderSessionID) != "handoff-fixture" || r.Header.Get(mcp.HeaderProtocolVersion) != mcp.LATEST_PROTOCOL_VERSION {
						http.Error(w, "wrong MCP session", http.StatusBadRequest)
						return
					}
					posted <- incoming
					w.WriteHeader(http.StatusAccepted)
					replies <- incoming
				default:
					w.WriteHeader(http.StatusAccepted)
				}
			}))
			defer server.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			client, err := NewStreamableHTTPMCPClient(server.URL)
			require.NoError(t, err)
			defer client.Close()
			var init mcp.InitializeRequest
			init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
			init.Params.Capabilities.Elicitation = &mcp.ElicitationCapabilities{Form: &struct{}{}}
			_, err = client.Initialize(ctx, init)
			require.NoError(t, err)
			require.NotNil(t, (<-initialized).Params.Capabilities.Elicitation.Form)

			prompt := make(chan mcp.FormElicitationRequest, 1)
			user := make(chan struct{})
			callCtx := WithFormElicitation(ctx, func(ctx context.Context, request mcp.FormElicitationRequest) (mcp.FormElicitationResult, error) {
				prompt <- request
				select {
				case <-user:
					answer := mcp.FormElicitationResult{Action: action}
					if action == "accept" {
						answer.Content = map[string]any{"confirmed": true}
					}
					return answer, nil
				case <-ctx.Done():
					return mcp.FormElicitationResult{}, ctx.Err()
				}
			})
			type outcome struct {
				result *mcp.CallToolResult
				err    error
			}
			done := make(chan outcome, 1)
			go func() {
				var req mcp.CallToolRequest
				req.Params.Name = "browser_request_handoff"
				result, err := client.CallTool(callCtx, req)
				done <- outcome{result, err}
			}()
			select {
			case req := <-prompt:
				require.Equal(t, "Complete the local check", req.Message)
			case <-ctx.Done():
				t.Fatal("MCP question did not reach the calling task")
			}
			select {
			case <-done:
				t.Fatal("tool returned before the user's answer")
			default:
			}
			close(user)
			result := <-done
			require.NoError(t, result.err)
			require.JSONEq(t, fmt.Sprintf(`{"action":%q}`, action), string(result.result.StructuredContent))
			reply := <-posted
			require.JSONEq(t, `"form-1"`, string(reply.ID))
			require.Equal(t, action, reply.Result.Action)
			if action == "accept" {
				require.Equal(t, map[string]any{"confirmed": true}, reply.Result.Content)
			}
		})
	}
}
