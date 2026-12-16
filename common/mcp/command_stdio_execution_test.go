package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testMCPStdioExecution(t *testing.T, binary string, entryArgs []string) {
	var received atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Add(1)
		if r.URL.Path != "/stdio" || r.Header.Get("X-CLI") != "enabled" {
			t.Errorf("CLI configuration was not applied: %s %q", r.URL.Path, r.Header.Get("X-CLI"))
		}
		_, _ = w.Write([]byte("stdio-response"))
	}))
	defer target.Close()
	home := filepath.Join(t.TempDir(), "home")
	run := func(calls ...map[string]any) map[int]map[string]any {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, append(append([]string{}, entryArgs...), "--transport", "stdio", "--tool", "web_fuzzer")...)
		cmd.Env = appendWithoutEnvKeys(os.Environ(), "YAKIT_HOME", "YAK_MCP_STDIO", "YAK_MCP_WORKER", "YAK_MCP_WORKER_ADDRESS", "YAK_MCP_WORKER_TOKEN", "YAK_DEFAULT_PROJECT_DATABASE_NAME", "YAK_DEFAULT_PROFILE_DATABASE_NAME", "SSA_DATABASE_RAW")
		cmd.Env = append(cmd.Env, "YAKIT_HOME="+home)
		var input bytes.Buffer
		encoder := json.NewEncoder(&input)
		require.NoError(t, encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "local-execution", "version": "1"}}}))
		require.NoError(t, encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}))
		for i, call := range calls {
			require.NoError(t, encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": i + 2, "method": "tools/call", "params": call}))
		}
		cmd.Stdin = &input
		output, err := cmd.Output()
		if exit, ok := err.(*exec.ExitError); ok {
			t.Log(string(exit.Stderr))
		}
		require.NoError(t, err)
		results := map[int]map[string]any{}
		for _, line := range bytes.Split(bytes.TrimSpace(output), []byte("\n")) {
			var reply struct {
				ID     int
				Error  any
				Result struct {
					IsError bool
					Content []struct{ Text string }
				}
			}
			require.NoError(t, json.Unmarshal(line, &reply))
			require.Nil(t, reply.Error)
			require.False(t, reply.Result.IsError)
			if reply.ID == 1 {
				continue
			}
			require.NotEmpty(t, reply.Result.Content)
			var value map[string]any
			require.NoError(t, json.Unmarshal([]byte(reply.Result.Content[0].Text), &value))
			results[reply.ID] = value
		}
		require.Len(t, results, len(calls))
		return results
	}
	tool := func(name string, args map[string]any) map[string]any {
		return map[string]any{"name": name, "arguments": args}
	}
	packet := fmt.Sprintf("GET /{{params(route)}} HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", strings.TrimPrefix(target.URL, "http://"))
	results := run(
		tool("create_web_fuzzer_group", map[string]any{"groupId": "stdio-group", "groupName": "CLI", "initialTabs": []any{map[string]any{"tabId": "stdio-tab", "request": packet, "isHttps": false,
			"params":       []any{map[string]any{"Key": "route", "Value": "stdio", "Type": "raw"}},
			"extractors":   []any{map[string]any{"Name": "result", "Type": "regex", "Groups": []string{"stdio-response"}}},
			"matchers":     []any{map[string]any{"SubMatchers": []any{map[string]any{"MatcherType": "word", "Group": []string{"stdio-response"}}}}},
			"hotPatchCode": `beforeRequest = func(isHttps, originReq, req) { return poc.ReplaceHTTPPacketHeader(req, "X-CLI", "enabled") }`,
			"settings":     map[string]any{"disableHotPatch": false, "timeout": 5},
		}}}),
		tool("execute_web_fuzzer_tab", map[string]any{"tabId": "stdio-tab"}),
		tool("set_web_fuzzer_sequence", map[string]any{"groupId": "stdio-group", "steps": []any{map[string]any{"tabId": "stdio-tab"}, map[string]any{"tabId": "stdio-tab"}}}),
		tool("execute_web_fuzzer_sequence", map[string]any{"groupId": "stdio-group"}),
	)
	require.Equal(t, true, results[3]["ok"])
	require.EqualValues(t, 1, results[3]["totalResponses"])
	require.Equal(t, true, results[5]["ok"])
	require.Equal(t, "completed", results[5]["operation"])
	require.EqualValues(t, 2, results[5]["totalResponses"])
	require.Len(t, results[5]["steps"], 2)
	for _, step := range results[5]["steps"].([]any) {
		require.Equal(t, "completed", step.(map[string]any)["status"])
	}
	require.EqualValues(t, 3, received.Load())
	history := run(tool("query_web_fuzzer_execution_result", map[string]any{"taskId": results[3]["taskId"]}))
	require.EqualValues(t, 1, history[2]["returnedResponses"])
	responseID := history[2]["responses"].([]any)[0].(map[string]any)["responseId"]
	detail := run(tool("get_web_fuzzer_response", map[string]any{"taskId": results[3]["taskId"], "responseId": responseID}))
	require.Equal(t, true, detail[2]["matchedByMatcher"])
	require.Contains(t, detail[2]["data"], "stdio-response")
	require.NotEmpty(t, detail[2]["extractedResults"])
	require.EqualValues(t, 3, received.Load(), "history lookup must not resend")
}
