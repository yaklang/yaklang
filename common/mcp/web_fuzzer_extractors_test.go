package mcp

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	rawmcp "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func TestWebFuzzerExtractorValidation(t *testing.T) {
	for _, raw := range []string{
		"null", "{}", "[null]",
		`[{"Name":"x","Type":"json","Groups":[]}]`,
		`[{"Name":"x","Type":"other","Groups":["x"]}]`,
		`[{"Name":"x","Type":"json","Scope":"typo","Groups":["."]}]`,
		`[{"Name":"x","Type":"json","Groups":["["]}]`,
		`[{"Name":"x","Type":"regex","Groups":["["]}]`,
		`[{"Name":"x","Type":"xpath","Groups":["["]}]`,
		`[{"Name":"x","Type":"regex","Groups":["a"],"RegexpMatchGroup":[-1]}]`,
		`[{"Name":"x","Type":"regex","Groups":["a"],"RegexpMatchGroup":[0.5]}]`,
		`[{"Name":"x","Type":"json","Groups":["."],"typo":true}]`,
		`[{"Name":" ","Type":"json","Groups":["."]}]`,
		`[{"Name":"x","Type":"json","Groups":["."]},{"Name":" x ","Type":"json","Groups":["."]}]`,
	} {
		t.Run(raw, func(t *testing.T) {
			var value any
			require.NoError(t, json.Unmarshal([]byte(raw), &value))
			_, err := parseWebFuzzerExtractors(value)
			require.Error(t, err)
		})
	}
	for _, tc := range []struct{ kind, expr string }{
		{"regex", `(?<=token=)\w+`}, {"json", ".token"}, {"xpath", "//input/@value"},
		{"kval", "content_type"}, {"nuclei-dsl", "status_code"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			rules, err := parseWebFuzzerExtractors([]any{map[string]any{"Name": "token", "Type": tc.kind, "Groups": []string{tc.expr}}})
			require.NoError(t, err)
			require.Equal(t, "body", rules[0].Scope)
			require.Equal(t, []int64{}, rules[0].RegexpMatchGroup)
		})
	}
}

func TestWebFuzzerExtractorEditsOnMCPWire(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t, WithMode(ModeHeadless))
	call := func(name string, args map[string]any) *rawmcp.CallToolResult {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		require.NoError(t, err)
		reply := srv.server.HandleMessage(ctx, raw)
		if failure, ok := reply.(rawmcp.JSONRPCError); ok {
			return rawmcp.NewToolResultError(failure.Error.Message)
		}
		require.IsType(t, rawmcp.JSONRPCResponse{}, reply)
		return reply.(rawmcp.JSONRPCResponse).Result.(*rawmcp.CallToolResult)
	}
	ok := func(name string, args map[string]any) map[string]any {
		t.Helper()
		result := call(name, args)
		require.False(t, result.IsError, "%s: %v", name, result.Content)
		return decodeWebFuzzerToolResult(t, result)
	}
	rules := []any{map[string]any{"Name": "token", "Type": "json", "Groups": []string{".token"}}}
	tab := map[string]any{"tabId": "extractor-tab", "request": "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false, "extractors": rules}
	ok("create_web_fuzzer_tabs", map[string]any{"tabs": []any{tab}})
	tab["tabId"] = "extractor-group-tab"
	ok("create_web_fuzzer_group", map[string]any{"groupId": "extractor-group", "groupName": "Extraction", "initialTabs": []any{tab}})
	for _, id := range []string{"extractor-tab", "extractor-group-tab"} {
		compact := ok("get_web_fuzzer_tab", map[string]any{"tabId": id, "includeRequest": false})
		require.NotContains(t, compact["node"], "extractors")
		full := ok("get_web_fuzzer_tab", map[string]any{"tabId": id, "includeRequest": false, "includeExtractors": true})
		saved := full["node"].(map[string]any)["extractors"]
		require.Len(t, saved, 1)
		require.Equal(t, "body", saved.([]any)[0].(map[string]any)["Scope"])
		rev := full["workspaceRevision"]
		ok("update_web_fuzzer_tab", map[string]any{"tabId": id, "tabName": "Preserved", "expectedRevision": rev})
		after := ok("get_web_fuzzer_tab", map[string]any{"tabId": id, "includeExtractors": true})
		require.Equal(t, saved, after["node"].(map[string]any)["extractors"])
		stale := call("update_web_fuzzer_tab", map[string]any{"tabId": id, "expectedRevision": rev, "extractors": []any{}})
		require.True(t, stale.IsError)
		require.Equal(t, "WORKSPACE_CHANGED", decodeWebFuzzerToolResult(t, stale)["code"])
		snapshot, err := yakit.ReadWebFuzzerSnapshot(srv.getProjectDatabase(), true)
		require.NoError(t, err)
		for _, invalid := range []any{nil, []any{nil}, []any{map[string]any{"Name": "x", "Type": "regex", "Groups": []string{"["}}}} {
			require.True(t, call("update_web_fuzzer_tab", map[string]any{"tabId": id, "tabName": "Must not save", "extractors": invalid}).IsError)
			unchanged, err := yakit.ReadWebFuzzerSnapshot(srv.getProjectDatabase(), true)
			require.NoError(t, err)
			require.Equal(t, snapshot, unchanged)
		}
		ok("update_web_fuzzer_tab", map[string]any{"tabId": id, "extractors": []any{}})
		cleared := ok("get_web_fuzzer_tab", map[string]any{"tabId": id, "includeExtractors": true})
		require.Equal(t, []any{}, cleared["node"].(map[string]any)["extractors"])
	}
}
