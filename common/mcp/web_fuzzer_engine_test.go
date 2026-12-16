package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func TestWebFuzzerEngineExecution(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	var mu sync.Mutex
	var received []string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		received = append(received, r.URL.Path+"|"+r.Header.Get("Cookie")+"|"+r.Header.Get("X-Token"))
		mu.Unlock()
		if r.URL.Path == "/first" {
			w.Header().Set("Set-Cookie", "session=local-test; Path=/")
			_, _ = w.Write([]byte(`{"token":"local-token"}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("local-response"))
	}))
	defer target.Close()
	packet := func(path string) string {
		return fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", path, strings.TrimPrefix(target.URL, "http://"))
	}
	call := func(tool string, args map[string]any) map[string]any {
		return invokeWebFuzzerTool(t, ctx, srv, tool, args)
	}
	call("create_web_fuzzer_group", map[string]any{"groupId": "engine-group", "groupName": "Local",
		"initialTabs": []any{map[string]any{"tabId": "engine-first", "isHttps": false, "request": packet("/first")},
			map[string]any{"tabId": "engine-next", "isHttps": false, "request": strings.Replace(packet("/next"), "Connection:", "X-Token: {{params(token)}}\r\nConnection:", 1)}}})
	// Persist the same extractor shape produced by the editor.
	snapshot, err := yakit.ReadWebFuzzerSnapshot(srv.getProjectDatabase(), true)
	require.NoError(t, err)
	var nodes []map[string]any
	require.NoError(t, json.Unmarshal([]byte(snapshot.Cache), &nodes))
	for _, node := range nodes {
		if node["id"] == "engine-first" {
			node["pageParams"].(map[string]any)["extractors"] = []any{map[string]any{"Name": "token", "Type": "json", "Scope": "body", "Groups": []string{".token"}}}
		}
	}
	raw, err := json.Marshal(nodes)
	require.NoError(t, err)
	require.NoError(t, yakit.SaveWebFuzzerLiveCache(srv.getProjectDatabase(), string(raw)))
	single := call("execute_web_fuzzer_tab", map[string]any{"tabId": "engine-first"})
	require.Equal(t, "completed", single["operation"])
	require.Equal(t, true, single["ok"])
	require.EqualValues(t, 1, single["totalResponses"])
	task := call("query_web_fuzzer_execution_result", map[string]any{"taskId": single["taskId"]})
	require.EqualValues(t, 1, task["returnedResponses"])
	require.EqualValues(t, 200, task["responses"].([]any)[0].(map[string]any)["statusCode"])
	call("set_web_fuzzer_sequence", map[string]any{"groupId": "engine-group", "steps": []any{
		map[string]any{"tabId": "engine-first"}, map[string]any{"tabId": "engine-next"}, map[string]any{"tabId": "engine-next"}}})
	saved := call("get_web_fuzzer_sequence", map[string]any{"groupId": "engine-group"})
	require.EqualValues(t, 3, saved["stepCount"])
	before, err := yakit.ReadWebFuzzerSnapshot(srv.getProjectDatabase(), true)
	require.NoError(t, err)
	result := call("execute_web_fuzzer_sequence", map[string]any{"groupId": "engine-group", "expectedRevision": saved["workspaceRevision"]})
	require.Equal(t, true, result["ok"])
	require.EqualValues(t, 3, result["totalResponses"])
	reports := result["steps"].([]any)
	require.Len(t, reports, 3)
	var ids []any
	for i, report := range reports {
		step := report.(map[string]any)
		require.Equal(t, "completed", step["status"])
		require.Equal(t, saved["steps"].([]any)[i].(map[string]any)["stepId"], step["stepId"])
		taskIDs := step["taskIds"].([]any)
		require.Len(t, taskIDs, 1)
		ids = append(ids, taskIDs[0])
		history := call("query_web_fuzzer_execution_result", map[string]any{"taskId": taskIDs[0]})
		require.EqualValues(t, 1, history["returnedResponses"])
	}
	require.NotEqual(t, ids[1], ids[2])
	mu.Lock()
	require.Equal(t, []string{"/first||", "/first||", "/next|session=local-test|local-token", "/next|session=local-test|local-token"}, received)
	mu.Unlock()
	after, err := yakit.ReadWebFuzzerSnapshot(srv.getProjectDatabase(), true)
	require.NoError(t, err)
	require.Equal(t, before, after, "executing a snapshot must not rewrite workspace data")

	// Each upstream response fans out through both later occurrences.
	call("update_web_fuzzer_tab", map[string]any{"tabId": "engine-first", "request": packet("/first?case={{int(1-2)}}")})
	fanout := call("execute_web_fuzzer_sequence", map[string]any{"groupId": "engine-group"})
	require.EqualValues(t, 6, fanout["totalResponses"])
	for i, report := range fanout["steps"].([]any) {
		require.Equal(t, "completed", report.(map[string]any)["status"])
		want := 2
		if i == 0 {
			want = 1
		}
		require.Len(t, report.(map[string]any)["taskIds"], want)
	}
	// All references and revision tokens are validated before the first send.
	call("edit_web_fuzzer_sequence_draft", map[string]any{"action": "add", "groupId": "engine-group", "name": "Unbound"})
	rejected, err := InvokeBuiltinTool(ctx, srv, "execute_web_fuzzer_sequence", map[string]any{"groupId": "engine-group", "expectedRevision": saved["workspaceRevision"]})
	require.NoError(t, err)
	require.True(t, rejected.IsError)
	_, err = InvokeBuiltinTool(ctx, srv, "execute_web_fuzzer_sequence", map[string]any{"groupId": "engine-group"})
	require.ErrorContains(t, err, "unbound")
	mu.Lock()
	require.Len(t, received, 10)
	mu.Unlock()
}

func TestWebFuzzerEngineCancellationAndConcurrentRuns(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	entered := make(chan struct{}, 8)
	cancelled := make(chan struct{}, 8)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			entered <- struct{}{}
			<-r.Context().Done()
			cancelled <- struct{}{}
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer target.Close()
	packet := func(path string) string {
		return fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", path, strings.TrimPrefix(target.URL, "http://"))
	}
	invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_tabs", map[string]any{"tabs": []any{map[string]any{"tabId": "slow", "request": packet("/slow"), "isHttps": false}, map[string]any{"tabId": "fast", "request": packet("/fast"), "isHttps": false}}})
	invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_group", map[string]any{"groupId": "cancel-group", "groupName": "Cancellation", "tabIds": []string{"slow"}})
	invokeWebFuzzerTool(t, ctx, srv, "set_web_fuzzer_sequence", map[string]any{"groupId": "cancel-group", "steps": []any{map[string]any{"tabId": "slow"}, map[string]any{"tabId": "slow"}}})
	for _, testCase := range []struct{ timeout, sequence bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		timeout := testCase.timeout
		run, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		var result map[string]any
		go func() {
			defer close(done)
			args := map[string]any{"tabId": "slow"}
			if timeout {
				args["timeoutSeconds"] = 1
			}
			tool := "execute_web_fuzzer_tab"
			if testCase.sequence {
				tool = "execute_web_fuzzer_sequence"
				delete(args, "tabId")
				args["groupId"] = "cancel-group"
			}
			response, err := InvokeBuiltinTool(run, srv, tool, args)
			require.NoError(t, err)
			require.True(t, response.IsError)
			result = decodeWebFuzzerToolResult(t, response)
		}()
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("request not started")
		}
		// The workspace writer is released during I/O and another execution can finish.
		first := invokeWebFuzzerTool(t, ctx, srv, "execute_web_fuzzer_tab", map[string]any{"tabId": "fast"})
		second := invokeWebFuzzerTool(t, ctx, srv, "execute_web_fuzzer_tab", map[string]any{"tabId": "fast"})
		require.NotEqual(t, first["executionId"], second["executionId"])
		require.NotEqual(t, first["taskId"], second["taskId"])
		if !timeout {
			cancel()
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("call did not stop")
		}
		cancel()
		require.Equal(t, "cancelled", result["operation"])
		select {
		case <-cancelled:
		case <-time.After(5 * time.Second):
			t.Fatal("engine did not close the request")
		}
	}
}
