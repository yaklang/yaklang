package aitool

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/schema"
)

func TestRegisteredMCPToolCanAskAQuestion(t *testing.T) {
	replies := make(chan mcp.FormElicitationResult, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var request struct {
			ID     json.RawMessage           `json:"id"`
			Method string                    `json:"method"`
			Result mcp.FormElicitationResult `json:"result"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch request.Method {
		case "initialize":
			w.Header().Set(mcp.HeaderSessionID, "form-fixture")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","serverInfo":{"name":"fixture","version":"1"},"capabilities":{}}}`,
				request.ID)
		case "tools/list":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"confirm","inputSchema":{"type":"object"}}]}}`, request.ID)
		case "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintln(w, `data: {"jsonrpc":"2.0","id":"form01","method":"elicitation/create","params":{"message":"Confirm the task","requestedSchema":{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{"confirmed":{"type":"boolean"}}},"_meta":{"com.example/operation":{"id":"source"}}}}`)
			fmt.Fprintln(w)
			w.(http.Flusher).Flush()
			select {
			case reply := <-replies:
				fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"content\":[{\"type\":\"text\",\"text\":%q}]}}\n\n", request.ID, reply.Action)
			case <-r.Context().Done():
			}
		case "":
			if string(request.ID) != `"form01"` || r.Header.Get(mcp.HeaderSessionID) != "form-fixture" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			replies <- request.Result
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	tools, err := LoadAIToolsFromMCPServer(ctx, &schema.MCPServer{
		Name: "form-fixture", Type: "streamable_http", URL: server.URL, Enable: true,
	}, nil)
	require.NoError(t, err)
	require.Len(t, tools, 1)
	t.Cleanup(func() { _ = tools[0].BridgeMCPClient.Close() })
	require.False(t, tools[0].NoNeedUserReview)

	// An invocation without access to user input cancels the form instead of
	// authorizing the operation or waiting indefinitely.
	result, err := tools[0].Callback(ctx, InvokeParams{}, nil, io.Discard, io.Discard)
	require.NoError(t, err)
	require.Contains(t, fmt.Sprint(result), "cancel")

	asked := false
	runtime := &ToolRuntimeConfig{RequestQuestion: func(_ context.Context, question interaction.QuestionRequest) (*interaction.Submission, error) {
		asked = true
		require.Equal(t, interaction.ReplyToTool, question.ReplyTo.Kind)
		require.Equal(t, "form-fixture", question.ReplyTo.ServerName)
		require.Len(t, question.ReplyTo.EndpointSHA256, 64)
		require.Equal(t, "Confirm the task", question.Form.Title)
		require.Equal(t, map[string]any{"id": "source"}, question.Meta["com.example/operation"])
		return &interaction.Submission{Values: map[string]any{"confirmed": true}}, nil
	}}
	result, err = tools[0].Callback(ctx, InvokeParams{}, runtime, io.Discard, io.Discard)
	require.NoError(t, err)
	require.True(t, asked)
	require.Contains(t, fmt.Sprint(result), "accept")
}
