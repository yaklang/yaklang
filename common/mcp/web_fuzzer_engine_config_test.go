package mcp

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestWebFuzzerEngineRestoresEditorSettings(t *testing.T) {
	srv, _ := newWebFuzzerToolTestServer(t)
	item := &webFuzzerStoredItem{Config: &ypb.FuzzerConfig{PageId: "saved", Config: `{"pageParams":{
 "request":"GET / HTTP/1.1\r\nHost: example.test\r\n\r\n",
 "actualHost":"127.0.0.1:18888","isHttps":true,"concurrent":3,
 "minDelaySeconds":0.25,"maxDelaySeconds":0.5,"repeatTimes":2,
 "proxy":["http://127.0.0.1:18889"],"params":[{"Key":"","Value":""},{"Key":"v","Value":"hello","Type":"raw"}],
 "matchers":[{"filterMode":"drop","HitColor":"red"}],
 "extractors":[{"Name":"token","Type":"json","Scope":"body","Groups":[".token"]}],
 "hotPatchCode":"// saved","disableHotPatch":false,
 "methodGet":[{"Key":"","Value":""},{"Key":"q","Value":"query"}],
 "methodPost":[{"Key":"form","Value":"post"}],
 "headers":[{"Key":"X-Test","Value":"header"}],"cookie":[{"Key":"session","Value":"cookie"}],
 "browserTransformSelection":{"deviceId":"device","profileId":"profile"},
 "dnsServers":["127.0.0.1"],"etcHosts":[{"Key":"example.test","Value":"127.0.0.1"}]
 }}`}}
	before := item.Config.Config
	request, err := savedWebFuzzerRequest(srv, item)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:18888", request.ActualAddr)
	require.Equal(t, "http://127.0.0.1:18889", request.Proxy)
	require.Equal(t, 3, int(request.Concurrent))
	require.Equal(t, 0.25, request.DelayMinSeconds)
	require.Equal(t, 0.5, request.DelayMaxSeconds)
	require.True(t, request.IsHTTPS)
	require.True(t, request.NoFollowRedirect)
	require.True(t, request.EngineDropPacket)
	require.EqualValues(t, 30, request.PerRequestTimeoutSeconds)
	require.Equal(t, "standard", request.FuzzTagMode)
	require.Len(t, request.Params, 1)
	require.Equal(t, "discard", request.Matchers[0].Action)
	require.Empty(t, request.Matchers[0].HitColor)
	require.Equal(t, "token", request.Extractors[0].Name)
	require.Equal(t, "// saved", request.HotPatchCode)
	require.False(t, request.DisableHotPatch)
	require.Len(t, request.MutateMethods, 4)
	for i, kind := range []string{"Get", "Post", "Headers", "Cookie"} {
		require.Equal(t, kind, request.MutateMethods[i].Type)
		require.Len(t, request.MutateMethods[i].Value, 1)
	}
	require.Equal(t, "q", request.MutateMethods[0].Value[0].Key)
	require.Equal(t, "cookie", request.MutateMethods[3].Value[0].Value)
	require.Equal(t, "device", request.BrowserExtensionDeviceId)
	require.Equal(t, "profile", request.BrowserTransformProfileId)
	require.Equal(t, []string{"127.0.0.1"}, request.DNSServers)
	require.Equal(t, "127.0.0.1", request.EtcHosts[0].Value)
	require.Equal(t, before, item.Config.Config)
}

func TestWebFuzzerSequenceReplacementPreservesIdentityAndRejectsInvalidReferences(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	call := func(tool string, args map[string]any) map[string]any {
		return invokeWebFuzzerTool(t, ctx, srv, tool, args)
	}
	call("create_web_fuzzer_group", map[string]any{"groupId": "replace-group", "groupName": "Replace", "initialTabs": []any{map[string]any{"tabId": "replace-tab", "request": "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false}}})
	call("set_web_fuzzer_sequence", map[string]any{"groupId": "replace-group", "steps": []any{map[string]any{"tabId": "replace-tab", "name": "One", "inheritCookies": false}, map[string]any{"tabId": "replace-tab", "name": "Two"}}})
	get := func() map[string]any {
		return call("get_web_fuzzer_sequence", map[string]any{"groupId": "replace-group"})
	}
	original := get()
	steps := original["steps"].([]any)
	first, second := steps[0].(map[string]any)["stepId"], steps[1].(map[string]any)["stepId"]
	call("set_web_fuzzer_sequence", map[string]any{"groupId": "replace-group", "steps": []any{map[string]any{"tabId": "replace-tab", "stepId": second}, map[string]any{"tabId": "replace-tab", "stepId": first}}})
	saved := get()
	require.Equal(t, second, saved["steps"].([]any)[0].(map[string]any)["stepId"])
	state, err := loadWebFuzzerSnapshot(ctx, srv, true)
	require.NoError(t, err)
	sequences, err := savedSequences(state.snapshot.Sequence)
	require.NoError(t, err)
	require.Equal(t, json.RawMessage("false"), sequences[0].steps[1]["inheritCookies"])
	for _, invalid := range []any{
		[]any{map[string]any{"tabId": "missing"}},
		[]any{map[string]any{"tabId": "replace-tab", "stepId": first}, map[string]any{"tabId": "replace-tab", "stepId": first}},
		[]any{map[string]any{"tabId": "replace-tab", "stepId": "missing"}},
		[]any{},
	} {
		_, err := InvokeBuiltinTool(ctx, srv, "set_web_fuzzer_sequence", map[string]any{"groupId": "replace-group", "steps": invalid})
		require.Error(t, err)
		require.Equal(t, saved, get())
	}
}
