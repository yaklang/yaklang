package mcp

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func localWebFuzzerMatchers() []any {
	return []any{map[string]any{"filterMode": "onlyMatch", "HitColor": "red", "SubMatchers": []any{
		map[string]any{"MatcherType": "word", "Scope": "body", "Group": []string{"local-token"}},
	}}}
}

func TestWebFuzzerConfigurationEdits(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t, WithMode(ModeHeadless))
	call := func(name string, args map[string]any) map[string]any {
		return invokeWebFuzzerTool(t, ctx, srv, name, args)
	}
	params := []any{map[string]any{"Key": "who", "Value": "local", "Type": "raw"}}
	for _, group := range []bool{false, true} {
		id := fmt.Sprintf("rules-%t", group)
		tab := map[string]any{"tabId": id, "request": "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false, "params": params, "matchers": localWebFuzzerMatchers(), "settings": map[string]any{"disableHotPatch": false, "timeout": 2.5, "retryConfiguration": map[string]any{"statusCode": "503"}}}
		if group {
			call("create_web_fuzzer_group", map[string]any{"groupId": "rules-group", "groupName": "Rules", "initialTabs": []any{tab}})
		} else {
			call("create_web_fuzzer_tabs", map[string]any{"tabs": []any{tab}})
		}
		read := func() map[string]any {
			return call("get_web_fuzzer_tab", map[string]any{"tabId": id, "includeRequest": false, "includeParams": true, "includeMatchers": true, "includeSettings": true})["node"].(map[string]any)
		}
		before := read()
		require.Len(t, before["params"], 1)
		require.Len(t, before["matchers"], 1)
		require.Equal(t, false, before["settings"].(map[string]any)["disableHotPatch"])
		// Returned editor rules can be sent back unchanged; a partial settings edit keeps other fields.
		call("update_web_fuzzer_tab", map[string]any{"tabId": id, "params": before["params"], "matchers": before["matchers"], "settings": map[string]any{"retryConfiguration": map[string]any{"keyWord": "editor note"}}})
		after := read()
		require.Equal(t, before["params"], after["params"])
		require.Equal(t, before["matchers"], after["matchers"])
		require.EqualValues(t, 2.5, after["settings"].(map[string]any)["timeout"])
		require.Equal(t, "503", after["settings"].(map[string]any)["retryConfiguration"].(map[string]any)["statusCode"])
		beforeSnapshot, err := yakit.ReadWebFuzzerSnapshot(srv.getProjectDatabase(), true)
		require.NoError(t, err)
		for _, patch := range []map[string]any{
			{"params": nil}, {"params": []any{nil}}, {"params": []any{map[string]any{"Key": "x", "Value": "v", "Type": "unknown"}}},
			{"params": []any{map[string]any{"Key": "x", "Value": "a"}, map[string]any{"Key": "x", "Value": "b"}}},
			{"matchers": nil}, {"matchers": []any{map[string]any{"SubMatchers": []any{}}}},
			{"matchers": []any{map[string]any{"SubMatchers": []any{map[string]any{"MatcherType": "regex", "Group": []string{"["}}}}}},
			{"settings": nil}, {"settings": map[string]any{"unknown": true}}, {"settings": map[string]any{"timeout": -1}}, {"settings": map[string]any{"repeatTimes": 0.5}},
			{"settings": map[string]any{"randomChunkedMinLength": 30}}, {"settings": map[string]any{"headers": []any{nil}}},
		} {
			patch["tabId"], patch["tabName"] = id, "Must not save"
			_, err := InvokeBuiltinTool(ctx, srv, "update_web_fuzzer_tab", patch)
			require.Error(t, err, "%v", patch)
			unchanged, err := yakit.ReadWebFuzzerSnapshot(srv.getProjectDatabase(), true)
			require.NoError(t, err)
			require.Equal(t, beforeSnapshot, unchanged)
		}
		call("update_web_fuzzer_tab", map[string]any{"tabId": id, "params": []any{}, "matchers": []any{}})
		after = read()
		require.Empty(t, after["params"])
		require.Empty(t, after["matchers"])
	}
}
