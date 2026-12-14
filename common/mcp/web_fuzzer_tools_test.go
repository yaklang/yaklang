package mcp

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func newWebFuzzerToolTestServer(t *testing.T, options ...McpServerOption) (*MCPServer, context.Context) {
	t.Helper()
	yakit.GuardConfigurationForTest(t)
	yakit.CallPostInitDatabase()
	opts := []McpServerOption{WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase)}
	opts = append(opts, options...)
	srv, err := NewMCPServer(opts...)
	require.NoError(t, err)
	require.NoError(t, srv.BindLocalGRPCClient())
	ctx := context.Background()
	original, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	_, err = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: "[]"})
	require.NoError(t, err)
	t.Cleanup(func() {
		state, err := loadWebFuzzerState(ctx, srv)
		if err == nil && len(state.Items) > 0 {
			_, _ = srv.grpcClient.DeleteFuzzerConfig(ctx, &ypb.DeleteFuzzerConfigRequest{PageId: webFuzzerRecordIDs(state.Items)})
		}
		_, _ = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: original.Value})
	})
	return srv, ctx
}

// A tool's instructions must never send the model to a retired entry point.
func TestWebFuzzerToolReferencesResolve(t *testing.T) {
	references := regexp.MustCompile(`\b[a-z]+_web_fuzzer_[a-z_]+\b`)
	for name, tool := range globalToolSets[webFuzzerToolSetName].Tools {
		raw, err := json.Marshal(tool.tool)
		require.NoError(t, err)
		for _, reference := range references.FindAllString(string(raw), -1) {
			require.NotNil(t, GetBuiltinToolByName(reference), "%s refers to missing tool %s", name, reference)
		}
	}
}

func TestWebFuzzerToolsFullSettingsColorsAndMemberOrder(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	firstID, secondID := uuid.NewString(), uuid.NewString()
	groupID := uuid.NewString() + "-group"
	request := "POST /login HTTP/1.1\r\nHost: example.test\r\nContent-Length: 0\r\n\r\n"
	created := invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_group", map[string]any{
		"groupId": groupID, "groupName": "登录流程", "color": "#123456", "expand": false, "openFlag": false,
		"initialTabs": []any{map[string]any{
			"tabId": firstID, "tabName": "01 登录", "request": request, "isHttps": true,
			"proxy": "http://127.0.0.1:8080", "concurrent": 3, "minDelaySeconds": 0.25, "maxDelaySeconds": 1.5,
			"hotPatchCode": "// preserved hot patch", "actualAddr": "127.0.0.1:443",
		}},
	})
	require.Equal(t, groupID, created["groupId"])
	require.Equal(t, false, created["openFlag"])
	group := invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_group", map[string]any{"groupId": groupID})["node"].(map[string]any)
	require.Equal(t, false, group["expand"])
	require.NotContains(t, group, "pageId")

	other := invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_group", map[string]any{
		"groupName": "另一分组", "color": "blue", "openFlag": false,
		"initialTabs": []any{map[string]any{"tabId": secondID, "request": "GET /profile HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": true}},
	})
	otherID := other["groupId"].(string)
	groups := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_groups", map[string]any{"nameContains": "登录", "limit": 1})
	require.EqualValues(t, 1, groups["total"])
	colors := groups["colorOverview"].(map[string]any)
	require.ElementsMatch(t, []any{"blue", "#123456"}, colors["usedGroupColors"])
	require.NotContains(t, colors["availableGroupColors"], "blue")
	workspace := invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_workspace", map[string]any{"depth": 1})
	require.Equal(t, colors, workspace["colorOverview"])

	full := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_tabs", map[string]any{"tabIds": []string{firstID}, "includeRequest": true})
	require.EqualValues(t, 1, full["total"])
	tab := full["items"].([]any)[0].(map[string]any)
	require.Equal(t, firstID, tab["tabId"])
	require.Equal(t, request, tab["request"])
	require.Equal(t, []any{"http://127.0.0.1:8080"}, tab["proxy"])
	require.EqualValues(t, 3, tab["concurrent"])
	require.EqualValues(t, 0.25, tab["minDelaySeconds"])
	require.EqualValues(t, 1.5, tab["maxDelaySeconds"])
	require.Equal(t, "// preserved hot patch", tab["hotPatchCode"])
	require.Equal(t, "127.0.0.1:443", tab["actualAddr"])

	third := invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_tabs", map[string]any{
		"targetGroupId": groupID, "openFlag": false,
		"tabs": []any{map[string]any{"request": "GET /confirm HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": true}},
	})["tabIds"].([]any)[0].(string)
	set := invokeWebFuzzerTool(t, ctx, srv, "set_web_fuzzer_group_tabs", map[string]any{
		"groupId": groupID, "tabIds": []string{secondID, firstID}, "openFlag": false,
	})
	require.Equal(t, []any{otherID}, set["deletedGroupIds"])
	checkOrder := func(ids ...string) {
		t.Helper()
		members := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_tabs", map[string]any{"scope": "group", "groupId": groupID})["items"].([]any)
		require.Len(t, members, len(ids))
		for i, id := range ids {
			require.Equal(t, id, members[i].(map[string]any)["tabId"])
			require.EqualValues(t, i+1, members[i].(map[string]any)["sort"])
		}
	}
	checkOrder(secondID, firstID)
	ungrouped := invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_tab", map[string]any{"tabId": third})["node"].(map[string]any)
	require.Equal(t, "0", ungrouped["groupId"])
	invokeWebFuzzerTool(t, ctx, srv, "set_web_fuzzer_group_tabs", map[string]any{"groupId": " " + groupID + " ", "tabIds": []string{firstID, secondID}})
	checkOrder(firstID, secondID)
	preserved := invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_tab", map[string]any{"tabId": firstID})["node"].(map[string]any)
	for _, field := range []string{"request", "proxy", "concurrent", "minDelaySeconds", "maxDelaySeconds", "hotPatchCode", "actualAddr"} {
		require.Equal(t, tab[field], preserved[field], field)
	}
}

func TestWebFuzzerToolsRejectAmbiguousInputsBeforeWriting(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	created := invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_group", map[string]any{
		"groupName": "原分组", "openFlag": false,
		"initialTabs": []any{map[string]any{"request": "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false}},
	})
	groupID, tabID := created["groupId"].(string), created["tabIds"].([]any)[0].(string)
	before, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"set_web_fuzzer_group_tabs", map[string]any{"groupId": groupID, "tabIds": []string{}}},
		{"set_web_fuzzer_group_tabs", map[string]any{"groupId": groupID, "tabIds": []string{tabID, tabID}}},
		{"set_web_fuzzer_group_tabs", map[string]any{"groupId": groupID, "tabIds": []string{tabID, "missing"}}},
		{"move_web_fuzzer_tabs", map[string]any{"targetGroupId": "0", "tabIds": []string{tabID, ""}}},
		{"update_web_fuzzer_group", map[string]any{"groupId": groupID, "tabIds": []string{tabID}}},
		{"update_web_fuzzer_tab", map[string]any{"pageId": tabID, "tabName": "must not rename"}},
		{"create_web_fuzzer_tabs", map[string]any{"groupName": "ambiguous", "tabs": []any{map[string]any{"request": "GET / HTTP/1.1", "isHttps": false}}}},
		{"create_web_fuzzer_group", map[string]any{"groupName": "ambiguous", "tabIds": []string{tabID}, "initialTabs": []any{}}},
	} {
		_, err := InvokeBuiltinTool(ctx, srv, tc.tool, tc.args)
		require.Error(t, err, "%s %#v", tc.tool, tc.args)
		after, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
		require.NoError(t, err)
		require.Equal(t, before.Value, after.Value)
	}
}

func TestWebFuzzerCreationValidatesEveryTabBeforeWriting(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	for _, tool := range []string{"create_web_fuzzer_tabs", "create_web_fuzzer_group"} {
		for _, tc := range []struct {
			name    string
			fields  map[string]any
			message string
		}{
			{"missing-https", map[string]any{}, "isHttps is required"},
			{"null-https", map[string]any{"isHttps": nil}, "isHttps is required"},
			{"zero-concurrency", map[string]any{"isHttps": false, "concurrent": 0}, "concurrent must be a positive integer"},
			{"negative-concurrency", map[string]any{"isHttps": false, "concurrent": -1}, "concurrent must be a positive integer"},
		} {
			t.Run(tool+"/"+tc.name, func(t *testing.T) {
				firstID, secondID, groupID := uuid.NewString(), uuid.NewString(), uuid.NewString()+"-group"
				valid := map[string]any{"tabId": firstID, "request": "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false}
				invalid := map[string]any{"tabId": secondID, "request": valid["request"]}
				for key, value := range tc.fields {
					invalid[key] = value
				}
				args := map[string]any{"tabs": []any{valid, invalid}, "openFlag": false}
				if tool == "create_web_fuzzer_group" {
					args = map[string]any{"groupId": groupID, "groupName": "validation", "initialTabs": []any{valid, invalid}, "openFlag": false}
				}
				before, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
				require.NoError(t, err)
				_, err = InvokeBuiltinTool(ctx, srv, tool, args)
				require.ErrorContains(t, err, tc.message)
				after, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
				require.NoError(t, err)
				require.Equal(t, before.Value, after.Value)
				configs, err := srv.grpcClient.QueryFuzzerConfig(ctx, &ypb.QueryFuzzerConfigRequest{PageId: []string{firstID, secondID, groupID}, Pagination: &ypb.Paging{Limit: -1}})
				require.NoError(t, err)
				require.Empty(t, configs.GetData(), "a valid earlier entry must not be partially persisted")
			})
		}
	}
}
