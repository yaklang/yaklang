package chatglm

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aispec"
)

func TestGLMClient_Chat_ForwardsNativeToolCallOptions(t *testing.T) {
	var (
		mu          sync.Mutex
		capturedReq map[string]any
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		var parsed map[string]any
		require.NoError(t, json.Unmarshal(body, &parsed))
		mu.Lock()
		capturedReq = parsed
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		chunks := []string{
			`data: {"id":"chatcmpl-glm-test","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_glm_1","type":"function","function":{"name":"adjust_todolist","arguments":"{\"identifier\":\"init\"}"}}]},"finish_reason":null}]}` + "\n\n",
			`data: {"id":"chatcmpl-glm-test","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}` + "\n\n",
			"data: [DONE]\n\n",
		}
		for _, c := range chunks {
			_, _ = w.Write([]byte(c))
		}
	}))
	defer srv.Close()

	var (
		cbMu           sync.Mutex
		receivedCalls  []*aispec.ToolCall
		receivedFinish string
		streamedArgs   string
	)

	client := &GLMClient{}
	client.LoadOption(
		aispec.WithBaseURL(srv.URL+"/api/paas/v4/chat/completions"),
		aispec.WithAPIKey("test-id.test-secret"),
		aispec.WithModel("glm-5.3-flash"),
		aispec.WithTools([]aispec.Tool{
			{
				Type: "function",
				Function: aispec.ToolFunction{
					Name:        "adjust_todolist",
					Description: "Update todo list",
					Parameters: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"identifier": map[string]any{"type": "string"},
						},
					},
				},
			},
		}),
		aispec.WithToolChoice("required"),
		aispec.WithToolCallCallback(func(calls []*aispec.ToolCall) {
			cbMu.Lock()
			receivedCalls = append(receivedCalls, calls...)
			cbMu.Unlock()
		}),
		aispec.WithFinishReasonCallback(func(reason string, _ []byte) {
			cbMu.Lock()
			receivedFinish = reason
			cbMu.Unlock()
		}),
		aispec.WithToolCallArgumentsStreamHandler(func(r io.Reader) {
			b, _ := io.ReadAll(r)
			cbMu.Lock()
			streamedArgs += string(b)
			cbMu.Unlock()
		}),
	)

	out, err := client.Chat("start pentest")
	require.NoError(t, err)

	mu.Lock()
	req := capturedReq
	mu.Unlock()
	require.NotNil(t, req)
	require.Equal(t, "required", req["tool_choice"])
	tools, ok := req["tools"].([]any)
	require.True(t, ok)
	require.Len(t, tools, 1)

	cbMu.Lock()
	defer cbMu.Unlock()
	require.Equal(t, "tool_calls", receivedFinish)
	require.NotEmpty(t, receivedCalls)
	require.Equal(t, "adjust_todolist", receivedCalls[0].Function.Name)
	require.Equal(t, `{"identifier":"init"}`, receivedCalls[0].Function.Arguments)
	require.Equal(t, `{"identifier":"init"}`, streamedArgs)
	require.NotContains(t, out, "<|TOOL_CALL_")
}
