package mcp

import (
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestWebFuzzerConfiguredExecution(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t, WithMode(ModeHeadless))
	var mu sync.Mutex
	var received []string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		received = append(received, strings.Join([]string{r.URL.Path, r.URL.Query().Get("query"), r.PostForm.Get("form"), r.Header.Get("X-Config"), r.Header.Get("Cookie"), r.Header.Get("X-Hot-Patch")}, "|"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":"local-token"}`))
	}))
	defer target.Close()
	call := func(name string, args map[string]any) map[string]any {
		return invokeWebFuzzerTool(t, ctx, srv, name, args)
	}
	pair := func(k, v string) []any { return []any{map[string]any{"Key": k, "Value": v}} }
	packet := fmt.Sprintf("POST /{{params(who)}} HTTP/1.1\r\nHost: %s\r\nContent-Type: application/x-www-form-urlencoded\r\nConnection: close\r\nContent-Length: 3\r\n\r\nx=1", strings.TrimPrefix(target.URL, "http://"))
	call("create_web_fuzzer_group", map[string]any{"groupId": "configured-group", "groupName": "Configured", "initialTabs": []any{map[string]any{
		"tabId": "configured-tab", "request": packet, "isHttps": false,
		"params":       []any{map[string]any{"Key": "who", "Value": "local", "Type": "raw"}},
		"extractors":   []any{map[string]any{"Name": "token", "Type": "json", "Groups": []string{".token"}}},
		"matchers":     localWebFuzzerMatchers(),
		"hotPatchCode": `beforeRequest = func(isHttps, originReq, req) { return poc.ReplaceHTTPPacketHeader(req, "X-Hot-Patch", "enabled") }`,
		"settings":     map[string]any{"disableHotPatch": false, "noSystemProxy": true, "timeout": 3, "methodGet": pair("query", "get"), "methodPost": pair("form", "post"), "headers": pair("X-Config", "header"), "cookie": pair("session", "cookie")},
	}}})
	result := call("execute_web_fuzzer_tab", map[string]any{"tabId": "configured-tab"})
	require.Equal(t, true, result["ok"])
	check := func(task any) {
		list := call("query_web_fuzzer_execution_result", map[string]any{"taskId": task})
		require.EqualValues(t, 5, list["returnedResponses"])
		id := list["responses"].([]any)[0].(map[string]any)["responseId"]
		detail := call("get_web_fuzzer_response", map[string]any{"taskId": task, "responseId": id})
		require.Equal(t, true, detail["matchedByMatcher"])
		require.Equal(t, false, detail["matcherMarkFail"])
		require.Equal(t, "red", detail["hitColor"])
		require.Contains(t, detail["data"], `"token":"local-token"`)
		raw, _ := json.Marshal(detail["extractedResults"])
		require.Contains(t, string(raw), "local-token")
		request := call("get_web_fuzzer_response", map[string]any{"taskId": task, "responseId": id, "packet": "request"})
		require.Contains(t, request["data"], "POST /local")
	}
	check(result["taskId"])
	call("set_web_fuzzer_sequence", map[string]any{"groupId": "configured-group", "steps": []any{map[string]any{"tabId": "configured-tab"}}})
	sequence := call("execute_web_fuzzer_sequence", map[string]any{"groupId": "configured-group"})
	require.Equal(t, true, sequence["ok"])
	check(sequence["steps"].([]any)[0].(map[string]any)["taskIds"].([]any)[0])
	call("update_web_fuzzer_tab", map[string]any{"tabId": "configured-tab", "settings": map[string]any{"disableHotPatch": true}})
	call("execute_web_fuzzer_tab", map[string]any{"tabId": "configured-tab"})
	mu.Lock()
	defer mu.Unlock()
	expected := []string{}
	for _, hook := range []string{"enabled", "enabled", ""} {
		for _, prefix := range []string{"/local|||||", "/local|get||||", "/local||post|||", "/local|||header||", "/local||||session=cookie|"} {
			expected = append(expected, prefix+hook)
		}
	}
	require.ElementsMatch(t, expected, received)
}
