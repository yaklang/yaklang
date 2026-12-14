package mcp

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestWebFuzzerTabRejectsReservedIDs(t *testing.T) {
	for _, id := range []string{"0", "looks-like-group"} {
		_, err := (webFuzzerTabCreateInput{TabID: id, Request: "GET / HTTP/1.1\r\nHost: example.com\r\n\r\n"}).build("0", 1, "tab")
		require.ErrorContains(t, err, "tabId cannot")
	}
}

func TestWebFuzzerWorkspaceToolsLifecycle(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.CallPostInitDatabase()
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	require.NoError(t, srv.BindLocalGRPCClient())
	ctx := context.Background()
	original, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	_, err = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: "[]"})
	require.NoError(t, err)
	ids := []string{}
	t.Cleanup(func() {
		_, _ = srv.grpcClient.DeleteFuzzerConfig(ctx, &ypb.DeleteFuzzerConfigRequest{PageId: ids})
		_, _ = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: original.Value})
	})
	create := func(name string, count int) (string, []string) {
		tabs := []any{}
		for i := 0; i < count; i++ {
			tabs = append(tabs, map[string]any{"request": "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false})
		}
		result := invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_group", map[string]any{"groupName": name, "initialTabs": tabs, "openFlag": false})
		groupID := result["groupId"].(string)
		ids = append(ids, groupID)
		members := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_tabs", map[string]any{"scope": "group", "groupId": groupID})
		tabIDs := []string{}
		for _, item := range members["items"].([]any) {
			tabID := item.(map[string]any)["tabId"].(string)
			tabIDs = append(tabIDs, tabID)
			ids = append(ids, tabID)
		}
		return groupID, tabIDs
	}
	first, tabs := create("同名分组", 2)
	second, _ := create("同名分组", 1)
	require.NotEqual(t, first, second)
	groups := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_groups", map[string]any{"nameContains": "同名"})
	require.EqualValues(t, 2, groups["total"])
	group := invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_group", map[string]any{"groupId": first})
	require.Equal(t, "group", group["node"].(map[string]any)["kind"])
	require.Equal(t, first, group["node"].(map[string]any)["groupId"])
	require.EqualValues(t, 2, group["node"].(map[string]any)["tabCount"])
	tab := invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_tab", map[string]any{"tabId": tabs[0]})
	require.Equal(t, "tab", tab["node"].(map[string]any)["kind"])
	require.Equal(t, tabs[0], tab["node"].(map[string]any)["tabId"])
	require.Contains(t, tab["node"].(map[string]any), "request")
	for _, depth := range []int{1, 2} {
		workspace := invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_workspace", map[string]any{"depth": depth})
		roots := workspace["nodes"].([]any)
		require.Len(t, roots, 2)
		_, expanded := roots[0].(map[string]any)["tabs"]
		require.Equal(t, depth == 2, expanded)
	}
	page := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_tabs", map[string]any{"limit": 1})
	require.Len(t, page["items"].([]any), 1)
	require.NotContains(t, page["items"].([]any)[0].(map[string]any), "request")
	invokeWebFuzzerTool(t, ctx, srv, "update_web_fuzzer_group", map[string]any{"groupId": first, "groupName": "renamed"})
	next := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_tabs", map[string]any{"limit": 1, "cursor": page["nextCursor"]})
	require.Len(t, next["items"].([]any), 1)
	require.NotEqual(t, page["items"].([]any)[0].(map[string]any)["tabId"], next["items"].([]any)[0].(map[string]any)["tabId"])
	_, err = InvokeBuiltinTool(ctx, srv, "list_web_fuzzer_tabs", map[string]any{"nameContains": "changed", "cursor": page["nextCursor"]})
	require.ErrorContains(t, err, "changed filters")
	moved := invokeWebFuzzerTool(t, ctx, srv, "move_web_fuzzer_tabs", map[string]any{"tabIds": tabs, "targetGroupId": second})
	require.Contains(t, moved["deletedGroupIds"].([]any), first)
	_, err = InvokeBuiltinTool(ctx, srv, "get_web_fuzzer_group", map[string]any{"groupId": first})
	require.ErrorContains(t, err, "does not exist")
	_, err = InvokeBuiltinTool(ctx, srv, "create_web_fuzzer_tabs", map[string]any{"targetGroupId": first, "tabs": []any{map[string]any{"request": "GET / HTTP/1.1", "isHttps": false}}})
	require.ErrorContains(t, err, "does not exist")
	invokeWebFuzzerTool(t, ctx, srv, "delete_web_fuzzer_group", map[string]any{"groupId": second, "tabDisposition": "ungroup"})
	ungrouped := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_tabs", map[string]any{"scope": "ungrouped"})
	require.EqualValues(t, 3, ungrouped["total"])
}

func TestWebFuzzerWorkspaceToolsRejectAmbiguousAndEmptyGroups(t *testing.T) {
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	for _, args := range []map[string]any{
		{"groupName": "empty"},
		{"groupName": "ambiguous", "tabIds": []string{"a"}, "initialTabs": []any{}},
		{"groupName": "empty", "initialTabs": []any{}},
	} {
		_, err := InvokeBuiltinTool(context.Background(), srv, "create_web_fuzzer_group", args)
		require.Error(t, err)
	}
	_, err = InvokeBuiltinTool(context.Background(), srv, "delete_web_fuzzer_group", map[string]any{"groupId": "g-group"})
	require.ErrorContains(t, err, "tabDisposition")
}

func TestWebFuzzerListTabsWithInvalidParent(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	const cache = `[
		{"id":"bad-parent-group","sortFieId":"bad"},
		{"id":"valid-child","groupId":"bad-parent-group","sortFieId":2},
		{"id":"valid-root","sortFieId":1}
	]`
	_, err := srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: cache})
	require.NoError(t, err)
	page := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_tabs", nil)
	require.Len(t, page["invalidItems"], 1)
	items := page["items"].([]any)
	require.Len(t, items, 2)
	require.Equal(t, "valid-root", items[0].(map[string]any)["tabId"])
	require.Equal(t, "valid-child", items[1].(map[string]any)["tabId"])
	require.Equal(t, "bad-parent-group", items[1].(map[string]any)["groupId"])
}

func TestCreateWebFuzzerTabRejectsSavedOnlyID(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.CallPostInitDatabase()
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	require.NoError(t, srv.BindLocalGRPCClient())
	ctx := context.Background()
	original, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	id := uuid.NewString()
	config, err := yakit.BuildWebFuzzerConfig(&ypb.FuzzerRequest{Request: "GET /saved HTTP/1.1\r\nHost: example.test\r\n\r\n"}, func(opts *yakit.WebFuzzerPageBuildOptions) { opts.PageID = id })
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = srv.grpcClient.DeleteFuzzerConfig(ctx, &ypb.DeleteFuzzerConfigRequest{PageId: []string{id}})
		_, _ = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: original.Value})
	})
	_, err = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: "[]"})
	require.NoError(t, err)
	_, err = srv.grpcClient.SaveFuzzerConfig(ctx, &ypb.SaveFuzzerConfigRequest{Data: []*ypb.FuzzerConfig{config}})
	require.NoError(t, err)
	_, err = InvokeBuiltinTool(ctx, srv, "create_web_fuzzer_tabs", map[string]any{"tabs": []any{map[string]any{
		"tabId": id, "request": "GET /replacement HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false,
	}}, "openFlag": true})
	require.ErrorContains(t, err, "already exists in saved configurations")
	saved, err := srv.grpcClient.QueryFuzzerConfig(ctx, &ypb.QueryFuzzerConfigRequest{PageId: []string{id}, Pagination: &ypb.Paging{Limit: -1}})
	require.NoError(t, err)
	require.Len(t, saved.Data, 1)
	require.Equal(t, config.Config, saved.Data[0].Config)
	current, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	require.JSONEq(t, "[]", current.Value)
}
