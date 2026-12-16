package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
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

func TestWebFuzzerRuleCountsOnMCPWire(t *testing.T) {
	for _, mode := range []ServerMode{ModeInteractive, ModeHeadless} {
		t.Run(string(mode), func(t *testing.T) {
			srv, ctx := newWebFuzzerToolTestServer(t, WithMode(mode))
			// These are pre-existing editor rules. The MCP edit below only renames the tab.
			const saved = `[
				{"id":"g-group","groupId":"0","verbose":"Review"},
				{"id":"saved","groupId":"g-group","verbose":"Original","pageParams":{
					"params":[{"Key":"","Value":""},{"Key":"private-key","Value":"private-value"}],
					"extractors":[{"Name":"private-rule"}],"matchers":[{"Name":"private-check"},{}]}},
				{"id":"empty","groupId":"0","pageParams":{}},
				{"id":"unknown","groupId":"0"}
			]`
			db := srv.getProjectDatabase()
			require.NoError(t, yakit.SaveWebFuzzerLiveCache(db, saved))
			_, err := yakit.SaveWebFuzzerSequence(ctx, db, nil, `[{"groupId":"g-group","cacheData":[
				{"id":"one","pageId":"saved","inheritVariables":false}]}]`, 0)
			require.NoError(t, err)
			call := func(name string, args map[string]any) map[string]any {
				t.Helper()
				raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
					"params": map[string]any{"name": name, "arguments": args}})
				require.NoError(t, err)
				reply := srv.server.HandleMessage(ctx, raw)
				require.IsType(t, mcp.JSONRPCResponse{}, reply)
				result := reply.(mcp.JSONRPCResponse).Result.(*mcp.CallToolResult)
				require.False(t, result.IsError, "%s: %v", name, result.Content)
				payload, err := json.Marshal(result)
				require.NoError(t, err)
				require.NotContains(t, string(payload), "private-")
				return decodeWebFuzzerToolResult(t, result)
			}
			want := map[string]any{"params": float64(1), "extractors": float64(1), "matchers": float64(2)}
			workspace := call("get_web_fuzzer_workspace", map[string]any{"depth": 2})
			group := workspace["nodes"].([]any)[0].(map[string]any)
			require.Equal(t, want, group["tabs"].([]any)[0].(map[string]any)["ruleCounts"])
			require.NotContains(t, group, "ruleCounts")
			page := call("list_web_fuzzer_tabs", map[string]any{})
			byID := map[string]map[string]any{}
			for _, item := range page["items"].([]any) {
				tab := item.(map[string]any)
				byID[tab["tabId"].(string)] = tab
			}
			require.Equal(t, want, byID["saved"]["ruleCounts"])
			require.NotContains(t, byID["saved"], "proxyCount")
			require.NotContains(t, byID["saved"], "hasHotPatchCode")
			require.Contains(t, byID, "unknown")
			require.NotContains(t, byID["unknown"], "ruleCounts")
			require.Equal(t, map[string]any{"params": float64(0), "extractors": float64(0), "matchers": float64(0)}, byID["empty"]["ruleCounts"])
			seq := call("get_web_fuzzer_sequence", map[string]any{"groupId": "g-group"})
			require.Equal(t, false, seq["steps"].([]any)[0].(map[string]any)["inheritVariables"])
			require.Equal(t, want, seq["tabsById"].(map[string]any)["saved"].(map[string]any)["ruleCounts"])
			if mode == ModeHeadless {
				before, err := loadWebFuzzerState(ctx, srv)
				require.NoError(t, err)
				edited := call("update_web_fuzzer_tab", map[string]any{"tabId": "saved", "tabName": "Renamed", "expectedRevision": page["workspaceRevision"]})
				require.Equal(t, true, edited["persisted"])
				after, err := loadWebFuzzerState(ctx, srv)
				require.NoError(t, err)
				require.Equal(t, "Renamed", after.ByID["saved"].Item.Verbose)
				require.Equal(t, before.ByID["saved"].Item.PageParams, after.ByID["saved"].Item.PageParams)
			}
			for _, include := range []bool{false, true} {
				detail := call("get_web_fuzzer_tab", map[string]any{"tabId": "saved", "includeRequest": include})
				require.Equal(t, want, detail["node"].(map[string]any)["ruleCounts"])
			}
		})
	}
}

func TestWebFuzzerWorkspaceReadOrderAndPagination(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	// Equal root positions use cache order. Members use their own sort order.
	const cache = `[
		{"id":"read-second","groupId":"read-a-group","sortFieId":2,"verbose":"Step B"},
		{"id":"read-a-group","sortFieId":2,"verbose":"Group A"},
		{"id":"read-root","sortFieId":2,"verbose":"Root"},
		{"id":"read-first","groupId":"read-a-group","sortFieId":1,"verbose":"Step A"},
		{"id":"read-b-group","sortFieId":1,"verbose":"Group B"},
		{"id":"read-other","groupId":"read-b-group","sortFieId":1,"verbose":"Other"}
	]`
	_, err := srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: cache})
	require.NoError(t, err)

	workspace := invokeWebFuzzerTool(t, ctx, srv, "get_web_fuzzer_workspace", nil)
	require.Equal(t, "live-cache", workspace["source"])
	require.NotEmpty(t, workspace["workspaceRevision"])
	require.Contains(t, workspace, "changedBy")
	roots := workspace["nodes"].([]any)
	require.Len(t, roots, 3)
	require.Equal(t, "read-b-group", roots[0].(map[string]any)["groupId"])
	group := roots[1].(map[string]any)
	require.Equal(t, "read-a-group", group["groupId"])
	require.Equal(t, "read-root", roots[2].(map[string]any)["tabId"])
	members := group["tabs"].([]any)
	require.Len(t, members, 2)
	require.Equal(t, "read-first", members[0].(map[string]any)["tabId"])
	require.Equal(t, "read-second", members[1].(map[string]any)["tabId"])

	first := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_tabs", map[string]any{"limit": 2})
	require.Equal(t, workspace["workspaceRevision"], first["workspaceRevision"])
	require.Equal(t, workspace["changedBy"], first["changedBy"])
	require.EqualValues(t, 4, first["total"])
	require.Equal(t, []any{roots[0].(map[string]any)["tabs"].([]any)[0], members[0]}, first["items"])
	// Existing cursors remain valid when the page size changes.
	cursor := base64.RawURLEncoding.EncodeToString([]byte(`{"Filter":"[\"list_web_fuzzer_tabs\",\"\",\"\",[],false]","Offset":2}`))
	require.Equal(t, cursor, first["nextCursor"])
	last := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_tabs", map[string]any{"cursor": cursor})
	require.Equal(t, []any{members[1], roots[2]}, last["items"])
	require.NotContains(t, last, "nextCursor")
	_, err = InvokeBuiltinTool(ctx, srv, "list_web_fuzzer_groups", map[string]any{"cursor": cursor})
	require.ErrorContains(t, err, "changed filters")

	filtered := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_tabs", map[string]any{
		"scope": "group", "groupId": " read-a-group ", "nameContains": " STEP ",
		"tabIds": []string{"read-root", "read-second", "read-second"},
	})
	require.Equal(t, []any{members[1]}, filtered["items"])
	empty := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_groups", map[string]any{"groupIds": []string{"missing"}})
	require.Equal(t, []any{}, empty["items"])
	require.Equal(t, workspace["colorOverview"], empty["colorOverview"])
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
