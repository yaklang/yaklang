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
	for _, scenario := range []string{"june", "limit", "invalid_schema", "accept", "cancel", "task_cancelled", "tool_timeout", "response_timeout", "resource_timeout"} {
		t.Run(scenario, func(t *testing.T) {
			action, version := scenario, mcp.LATEST_PROTOCOL_VERSION
			if scenario == "june" {
				action, version = "accept", mcp.ProtocolVersion2025_06_18
			}
			if scenario == "resource_timeout" {
				action = "accept"
			}
			type message struct {
				ID     json.RawMessage           `json:"id"`
				Method string                    `json:"method"`
				Params json.RawMessage           `json:"params"`
				Result mcp.FormElicitationResult `json:"result"`
				Error  *struct {
					Code int               `json:"code"`
					Data map[string]string `json:"data"`
				} `json:"error"`
			}
			initialized := make(chan mcp.InitializeRequest, 1)
			replies := make(chan message, 1)
			posted := make(chan message, 1)
			disconnected := make(chan struct{}, 1)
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
					fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":%q,"serverInfo":{"name":"fixture","version":"1"},"capabilities":{}}}`, incoming.ID, version)
				case "tools/call":
					defer func() { disconnected <- struct{}{} }()
					if action == "tool_timeout" {
						<-r.Context().Done()
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"id\":\"form-1\",\"method\":\"elicitation/create\",\"params\":{\"message\":\"Complete the local check\",\"requestedSchema\":{\"type\":\"object\",\"properties\":{\"confirmed\":{\"type\":\"boolean\"}}}}}\n\n")
					w.(http.Flusher).Flush()
					select {
					case reply := <-replies:
						if action == "response_timeout" {
							<-r.Context().Done()
							return
						}
						fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"structuredContent\":{\"action\":%q},\"content\":[]}}\n\n", incoming.ID, reply.Result.Action)
					case <-r.Context().Done():
					}
				case "resources/read":
					<-r.Context().Done()
				case "":
					if r.Header.Get(mcp.HeaderSessionID) != "handoff-fixture" || r.Header.Get(mcp.HeaderProtocolVersion) != version {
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
			const activeTimeout = 150 * time.Millisecond
			client.httpClient.Timeout = 2 * activeTimeout
			var init mcp.InitializeRequest
			init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
			init.Params.Capabilities.Elicitation = &mcp.ElicitationCapabilities{Form: &struct{}{}}
			_, err = client.Initialize(ctx, init)
			require.NoError(t, err)
			require.NotNil(t, (<-initialized).Params.Capabilities.Elicitation.Form)

			prompt := make(chan mcp.FormElicitationRequest, 1)
			user := make(chan struct{})
			callCtx, stopTask := context.WithCancel(ctx)
			defer stopTask()
			handle := func(ctx context.Context, request mcp.FormElicitationRequest) (mcp.FormElicitationResult, error) {
				prompt <- request
				select {
				case <-user:
					if scenario == "limit" {
						return mcp.FormElicitationResult{}, fmt.Errorf("%w: private reason", mcp.ErrElicitationLimit)
					}
					if scenario == "invalid_schema" {
						return mcp.FormElicitationResult{}, mcp.ErrInvalidElicitationSchema
					}
					answer := mcp.FormElicitationResult{Action: action}
					if action == "response_timeout" {
						answer.Action = "accept"
					}
					if action == "accept" {
						answer.Content = map[string]any{"confirmed": true}
					}
					return answer, nil
				case <-ctx.Done():
					return mcp.FormElicitationResult{}, ctx.Err()
				}
			}
			type outcome struct {
				result *mcp.CallToolResult
				err    error
			}
			done := make(chan outcome, 1)
			go func() {
				var req mcp.CallToolRequest
				req.Params.Name = "confirm_operation"
				if scenario == "resource_timeout" {
					invocation, cancel := client.ToolInvocationContext(callCtx, activeTimeout, handle)
					defer cancel()
					result, err := client.CallTool(invocation, req)
					if err == nil {
						_, err = client.ReadResource(invocation, mcp.ReadResourceRequest{})
					}
					done <- outcome{result, err}
					return
				}
				result, err := client.CallToolWithElicitation(callCtx, req, activeTimeout, handle)
				done <- outcome{result, err}
			}()
			if action == "tool_timeout" {
				require.ErrorIs(t, (<-done).err, context.DeadlineExceeded)
				require.Empty(t, prompt)
				return
			}
			select {
			case req := <-prompt:
				require.Equal(t, "Complete the local check", req.Message)
			case <-ctx.Done():
				t.Fatal("MCP question did not reach the calling task")
			}
			select {
			case <-done:
				t.Fatal("tool returned before the user's answer")
			case <-time.After(3 * activeTimeout):
			}
			if action == "task_cancelled" {
				stopTask()
				require.ErrorIs(t, (<-done).err, context.Canceled)
				select {
				case <-disconnected:
				case <-ctx.Done():
					t.Fatal("cancellation left the tool stream running")
				}
				require.Empty(t, posted)
				return
			}
			close(user)
			result := <-done
			if action == "response_timeout" || scenario == "resource_timeout" {
				require.ErrorIs(t, result.err, context.DeadlineExceeded)
				require.Equal(t, "accept", (<-posted).Result.Action)
				return
			}
			require.NoError(t, result.err)
			if scenario == "limit" {
				reply := <-posted
				require.NotNil(t, reply.Error)
				require.Equal(t, -32603, reply.Error.Code)
				require.Equal(t, map[string]string{"reason": "elicitation_limit"}, reply.Error.Data)
				require.Empty(t, reply.Result.Action)
				return
			}
			if scenario == "invalid_schema" {
				reply := <-posted
				require.NotNil(t, reply.Error)
				require.Equal(t, -32602, reply.Error.Code)
				return
			}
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

// A server can withdraw a question while it is being answered and ask a new
// one on the same stream. The old reply must never approve the replacement.
func TestStreamableHTTPMCPFormReplacement(t *testing.T) {
	started, withdrawn := make(chan struct{}), make(chan struct{})
	posted := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			ID     json.RawMessage
			Method string
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&msg) != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		switch msg.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":%q,"serverInfo":{"name":"inventory","version":"1"},"capabilities":{}}}`, msg.ID, mcp.LATEST_PROTOCOL_VERSION)
		case "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			send := func(payload string) {
				fmt.Fprintf(w, "data: %s\n\n", payload)
				w.(http.Flusher).Flush()
			}
			const old = `{"jsonrpc":"2.0","id":"lease","method":"elicitation/create","params":{"message":"old","requestedSchema":{"type":"object"}}}`
			send(old)
			select {
			case <-started:
			case <-r.Context().Done():
				return
			}
			send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"le\u0061se","reason":"expired"}}`)
			select {
			case <-withdrawn:
			case <-r.Context().Done():
				return
			}
			send(old)
			send(`{"jsonrpc":"2.0","id":7,"method":"elicitation/create","params":{"message":"new","requestedSchema":{"type":"object"}}}`)
			send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"7"}}`)
			select {
			case id := <-posted:
				if id != "7" {
					t.Errorf("unexpected reply to %s", id)
				}
				send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"content":[]}}`, msg.ID))
			case <-r.Context().Done():
			}
		case "":
			w.WriteHeader(http.StatusAccepted)
			posted <- string(msg.ID)
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := NewStreamableHTTPMCPClient(server.URL)
	require.NoError(t, err)
	defer c.Close()
	var init mcp.InitializeRequest
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.Capabilities.Elicitation = &mcp.ElicitationCapabilities{Form: &struct{}{}}
	_, err = c.Initialize(ctx, init)
	require.NoError(t, err)
	var request mcp.CallToolRequest
	request.Params.Name = "reserve"
	_, err = c.CallToolWithElicitation(ctx, request, time.Second, func(question context.Context, form mcp.FormElicitationRequest) (mcp.FormElicitationResult, error) {
		if form.Message == "old" {
			close(started)
			<-question.Done()
			close(withdrawn)
			return mcp.FormElicitationResult{}, question.Err()
		}
		return mcp.FormElicitationResult{Action: "accept"}, question.Err()
	})
	require.NoError(t, err)
	require.Empty(t, posted)
}
