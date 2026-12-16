package mcp

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	rawmcp "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestCreateWebFuzzerTabToolRegistered(t *testing.T) {
	set, ok := globalToolSets[webFuzzerToolSetName]
	if !ok {
		t.Fatalf("web_fuzzer tool set not registered")
	}
	for _, name := range []string{
		"create_web_fuzzer_tabs", "create_web_fuzzer_group", "update_web_fuzzer_tab", "update_web_fuzzer_group",
		"move_web_fuzzer_tabs", "set_web_fuzzer_group_tabs", "close_web_fuzzer_tabs", "delete_web_fuzzer_group",
		"get_web_fuzzer_tab", "get_web_fuzzer_group", "list_web_fuzzer_tabs", "list_web_fuzzer_groups", "get_web_fuzzer_workspace",
		"edit_web_fuzzer_sequence_draft", "remove_web_fuzzer_sequence_step", "focus_web_fuzzer_sequence",
		"list_web_fuzzer_sequences", "get_web_fuzzer_sequence", "rename_web_fuzzer_sequence_step", "clear_web_fuzzer_sequence",
		"execute_web_fuzzer_tab", "query_web_fuzzer_execution_result",
	} {
		if _, exists := set.Tools[name]; !exists {
			t.Fatalf("tool not registered: %s", name)
		}
	}
	for _, retired := range []string{"create_web_fuzzer_tab", "query_web_fuzzer_tabs", "manage_web_fuzzer_tab_group", "delete_web_fuzzer_tabs", "create_web_fuzzer_sequence_draft", "add_web_fuzzer_sequence_draft_step", "move_web_fuzzer_sequence_draft_step"} {
		require.NotContains(t, set.Tools, retired)
		require.Nil(t, GetBuiltinToolByName(retired))
	}
	require.Len(t, set.Tools, 25)

	if _, exists := set.Tools["http_fuzzer"]; !exists {
		t.Fatalf("tool not registered: http_fuzzer")
	}
}

func TestWebFuzzerTabDelaySchema(t *testing.T) {
	for _, name := range []string{"update_web_fuzzer_tab", "execute_web_fuzzer_tab"} {
		properties := toolProps(t, name)
		for _, field := range []string{"minDelaySeconds", "maxDelaySeconds"} {
			assertProp(t, name, properties, field, "number")
			require.EqualValues(t, 0, properties[field]["minimum"])
			require.NotContains(t, properties[field], "default", "omitting an override must preserve the tab settings")
		}
	}
	assertStructArrayProp(t, "create_web_fuzzer_tabs", toolProps(t, "create_web_fuzzer_tabs"), "tabs", []string{"minDelaySeconds", "maxDelaySeconds"})
}

func TestWebFuzzerTabDelayValidation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		min, max float64
		valid    bool
	}{
		{"disabled", 0, 0, true},
		{"fractional", 0.25, 1.5, true},
		{"fixed", 1, 1, true},
		{"negative-min", -1, 1, false},
		{"negative-max", 0, -1, false},
		{"inverted", 2, 1, false},
		{"min-only", 1, 0, false},
		{"nan", math.NaN(), 1, false},
		{"infinite", 0, math.Inf(1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isHTTPS := false
			input := webFuzzerTabCreateInput{Request: "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n", IsHTTPS: &isHTTPS, MinDelaySeconds: tc.min, MaxDelaySeconds: tc.max}
			config, err := input.build("0", 1, "delay")
			if !tc.valid {
				require.ErrorContains(t, err, "random delay")
				return
			}
			require.NoError(t, err)
			item, err := yakit.ParseWebFuzzerConfig(config)
			require.NoError(t, err)
			require.Equal(t, tc.min, item.PageParams.MinDelaySeconds)
			require.Equal(t, tc.max, item.PageParams.MaxDelaySeconds)
		})
	}
}

func TestExecuteWebFuzzerTabRejectsInvalidDelay(t *testing.T) {
	srv, err := NewMCPServer(WithMode(ModeInteractive), WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	for _, tc := range []struct {
		name    string
		args    map[string]any
		message string
	}{
		{"missing-max", map[string]any{"minDelaySeconds": 0.0}, "supplied together"},
		{"missing-min", map[string]any{"maxDelaySeconds": 1.0}, "supplied together"},
		{"negative", map[string]any{"minDelaySeconds": -1.0, "maxDelaySeconds": 1.0}, "random delay"},
		{"inverted", map[string]any{"minDelaySeconds": 2.0, "maxDelaySeconds": 1.0}, "random delay"},
		{"nan", map[string]any{"minDelaySeconds": math.NaN(), "maxDelaySeconds": 1.0}, "random delay"},
		{"infinite", map[string]any{"minDelaySeconds": 0.0, "maxDelaySeconds": math.Inf(1)}, "random delay"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := InvokeBuiltinTool(context.Background(), srv, "execute_web_fuzzer_tab", tc.args)
			require.ErrorContains(t, err, tc.message)
		})
	}
}

func TestWaitForWebFuzzerExecutionReturnsOnlyMatchingCompletedTask(t *testing.T) {
	yakit.CallPostInitDatabase()
	db := consts.GetGormProjectDatabase()
	require.NotNil(t, db)

	executionID := uuid.NewString()
	task := &schema.WebFuzzerTask{
		FuzzerIndex:          executionID,
		FuzzerTabIndex:       "mcp-tab",
		HTTPFlowTotal:        1,
		HTTPFlowSuccessCount: 1,
		Ok:                   true,
		Reason:               "normal exit / user canceled",
	}
	require.NoError(t, db.Create(task).Error)
	t.Cleanup(func() { _ = db.Delete(task).Error })

	completed, err := waitForWebFuzzerExecution(context.Background(), db, "mcp-tab", executionID, time.Second)
	require.NoError(t, err)
	require.Equal(t, task.ID, completed.ID)
	require.True(t, completed.Ok)
}

func TestQueryWebFuzzerExecutionResultReturnsResponseMetadataWithoutBody(t *testing.T) {
	yakit.CallPostInitDatabase()
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithDatabaseProvider(nil, func() *gorm.DB {
		return consts.GetGormProjectDatabase()
	}))
	require.NoError(t, err)
	db := consts.GetGormProjectDatabase()
	require.NotNil(t, db)

	task := &schema.WebFuzzerTask{Ok: true, Reason: "normal exit", HTTPFlowTotal: 1, HTTPFlowSuccessCount: 1}
	require.NoError(t, db.Create(task).Error)
	response := &schema.WebFuzzerResponse{
		WebFuzzerTaskId: int(task.ID),
		OK:              true,
		StatusCode:      201,
		DurationMs:      42,
		Url:             "https://example.test/api",
		Content:         "sensitive response body must not be returned",
	}
	require.NoError(t, db.Create(response).Error)
	t.Cleanup(func() {
		_ = db.Delete(response).Error
		_ = db.Delete(task).Error
	})

	result := invokeWebFuzzerTool(t, context.Background(), srv, "query_web_fuzzer_execution_result", map[string]any{
		"taskId": float64(task.ID),
		"limit":  float64(1),
	})
	require.EqualValues(t, task.ID, result["taskId"])
	require.EqualValues(t, 1, result["returnedResponses"])
	responses := result["responses"].([]any)
	metadata := responses[0].(map[string]any)
	require.EqualValues(t, 201, metadata["statusCode"])
	require.EqualValues(t, 42, metadata["durationMs"])
	require.Equal(t, true, metadata["ok"])
	require.EqualValues(t, len(response.Content), metadata["storedBytes"])
	require.NotContains(t, result, "nextAfterResponseId")
	require.NotContains(t, metadata, "body")
}

func TestWebFuzzerHistoryPages(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	db := srv.getProjectDatabase()
	// The saved count can differ from the number of rows available to a reader.
	task := &schema.WebFuzzerTask{
		Ok: true, HTTPFlowTotal: 7, HTTPFlowSuccessCount: 6, HTTPFlowFailedCount: 1,
		RawFuzzTaskRequest: "private task settings",
	}
	require.NoError(t, db.Create(task).Error)
	t.Cleanup(func() { _ = db.Delete(task).Error })
	summary, err := yakit.GetWebFuzzerTaskSummary(db, int(task.ID))
	require.NoError(t, err)
	require.Empty(t, summary.RawFuzzTaskRequest)
	other := &schema.WebFuzzerTask{Ok: true, HTTPFlowTotal: 1}
	require.NoError(t, db.Create(other).Error)
	t.Cleanup(func() { _ = db.Delete(other).Error })
	add := func(taskID uint) uint {
		t.Helper()
		row := &schema.WebFuzzerResponse{
			WebFuzzerTaskId: int(taskID), Content: "测试内容", Request: "private", Payload: "private",
			StatusCode: 200, OK: true,
		}
		require.NoError(t, db.Create(row).Error)
		t.Cleanup(func() { _ = db.Delete(row).Error })
		return row.ID
	}
	first := add(task.ID)
	add(other.ID) // A gap in response IDs must not change the page boundary.
	middle, last := add(task.ID), add(task.ID)
	const name = "query_web_fuzzer_execution_result"
	page := func(after uint) map[string]any {
		t.Helper()
		return invokeWebFuzzerTool(t, ctx, srv, name, map[string]any{"taskId": task.ID, "limit": 2, "afterResponseId": after})
	}
	a := page(0)
	require.EqualValues(t, 7, a["totalResponses"])
	require.EqualValues(t, 6, a["successResponses"])
	require.EqualValues(t, 1, a["failedResponses"])
	require.EqualValues(t, 2, a["returnedResponses"])
	require.EqualValues(t, first, a["responses"].([]any)[0].(map[string]any)["responseId"])
	require.EqualValues(t, middle, a["nextAfterResponseId"])
	b := page(middle)
	require.EqualValues(t, 1, b["returnedResponses"])
	require.NotContains(t, b, "nextAfterResponseId")
	row := b["responses"].([]any)[0].(map[string]any)
	require.EqualValues(t, last, row["responseId"])
	require.EqualValues(t, len("测试内容"), row["storedBytes"])
	for _, key := range []string{"request", "content", "payload", "body"} {
		require.NotContains(t, row, key)
	}
	require.Equal(t, []any{}, page(last)["responses"])
	for _, args := range []map[string]any{{"limit": 0}, {"limit": 101}, {"afterResponseId": -1}} {
		args["taskId"] = task.ID
		_, err := InvokeBuiltinTool(ctx, srv, name, args)
		require.Error(t, err)
	}
}

func TestWebFuzzerGroupToolSchemaEncouragesConciseColoredGroups(t *testing.T) {
	set := globalToolSets[webFuzzerToolSetName]
	require.NotNil(t, set)
	for _, testCase := range []struct {
		toolName, colorField string
		wantDefault          bool
	}{
		{toolName: "create_web_fuzzer_group", colorField: "color"},
		{toolName: "update_web_fuzzer_group", colorField: "color"},
	} {
		tool := set.Tools[testCase.toolName]
		require.NotNil(t, tool)

		raw, err := json.Marshal(tool.tool)
		require.NoError(t, err)
		var schema map[string]any
		require.NoError(t, json.Unmarshal(raw, &schema))
		properties := schema["inputSchema"].(map[string]any)["properties"].(map[string]any)
		groupName := properties["groupName"].(map[string]any)
		groupColor := properties[testCase.colorField].(map[string]any)

		require.EqualValues(t, yakit.WebFuzzerGroupNameMaxLength, groupName["maxLength"])
		if testCase.wantDefault {
			require.Equal(t, yakit.WebFuzzerDefaultGroupColor, groupColor["default"])
		}
		require.Equal(t, yakit.WebFuzzerGroupColorPattern(), groupColor["pattern"])
	}
}

func TestWebFuzzerTabManagementLifecycle(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.CallPostInitDatabase()
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	require.NoError(t, srv.BindLocalGRPCClient())

	ctx := context.Background()
	originalLiveCache, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	defer func() {
		_, _ = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{
			Key:   yakit.WebFuzzerCacheProjectKey,
			Value: originalLiveCache.GetValue(),
		})
	}()

	groupID := uuid.NewString() + "-group"
	tabOneID := uuid.NewString()
	tabTwoID := uuid.NewString()
	manualTabID := uuid.NewString()
	allIDs := []string{groupID, tabOneID, tabTwoID, manualTabID}
	defer func() {
		_, _ = srv.grpcClient.DeleteFuzzerConfig(ctx, &ypb.DeleteFuzzerConfigRequest{PageId: allIDs})
	}()

	manualConfig, err := yakit.BuildWebFuzzerConfig(&ypb.FuzzerRequest{
		Request: "GET /manual HTTP/1.1\r\nHost: example.com\r\n\r\n",
	}, func(options *yakit.WebFuzzerPageBuildOptions) {
		options.PageID = manualTabID
		options.TabName = "manually opened tab"
	})
	require.NoError(t, err)
	_, err = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{
		Key:   yakit.WebFuzzerCacheProjectKey,
		Value: "[" + manualConfig.GetConfig() + "]",
	})
	require.NoError(t, err)

	created := invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_group", map[string]any{
		"groupName": "MCP lifecycle group",

		"openFlag": false,
		"initialTabs": []any{
			map[string]any{
				"tabId":           tabOneID,
				"tabName":         "login request",
				"request":         "GET /login HTTP/1.1\r\nHost: example.com\r\n\r\n",
				"isHttps":         true,
				"concurrent":      float64(5),
				"minDelaySeconds": 0.25,
				"maxDelaySeconds": 1.5,
			},
			map[string]any{
				"tabId":   tabTwoID,
				"tabName": "admin request",
				"request": "GET /admin HTTP/1.1\r\nHost: example.com\r\n\r\n",
				"isHttps": true,
			},
		},
	})
	require.Equal(t, "group-created", created["operation"])
	groupID = created["groupId"].(string)
	allIDs = append(allIDs, groupID)
	require.NotEmpty(t, groupID)
	assertDelay := func(min, max float64) {
		t.Helper()
		state, err := loadWebFuzzerState(ctx, srv)
		require.NoError(t, err)
		require.Equal(t, min, state.ByID[tabOneID].Item.PageParams.MinDelaySeconds)
		require.Equal(t, max, state.ByID[tabOneID].Item.PageParams.MaxDelaySeconds)
		response, err := srv.grpcClient.QueryFuzzerConfig(ctx, &ypb.QueryFuzzerConfigRequest{PageId: []string{tabOneID}, Pagination: &ypb.Paging{Limit: -1}})
		require.NoError(t, err)
		require.Len(t, response.GetData(), 1)
		item, err := yakit.ParseWebFuzzerConfig(response.GetData()[0])
		require.NoError(t, err)
		require.Equal(t, min, item.PageParams.MinDelaySeconds)
		require.Equal(t, max, item.PageParams.MaxDelaySeconds)
	}
	assertDelay(0.25, 1.5)

	queried := readWebFuzzerTestInventory(t, ctx, srv, map[string]any{
		"tabIds":         allIDs,
		"includeRequest": true,
	})
	require.EqualValues(t, 1, queried["totalGroups"])
	require.EqualValues(t, 3, queried["totalTabs"])
	require.Equal(t, "live-cache", queried["source"])
	require.Equal(t, []any{yakit.WebFuzzerDefaultGroupColor}, queried["usedGroupColors"])
	require.Equal(t, "blue", queried["recommendedGroupColor"])
	require.Equal(t, true, queried["colorCollisionAvoidable"])
	require.Equal(t, true, queried["customGroupColorSupported"])
	require.Equal(t, "#RRGGBB", queried["customGroupColorFormat"])
	require.NotContains(t, queried["availableGroupColors"], yakit.WebFuzzerDefaultGroupColor)

	updated := invokeWebFuzzerTool(t, ctx, srv, "update_web_fuzzer_tab", map[string]any{
		"tabId":    tabOneID,
		"tabName":  "renamed login request",
		"proxy":    "http://127.0.0.1:8080",
		"openFlag": false,
	})
	invokeWebFuzzerTool(t, ctx, srv, "move_web_fuzzer_tabs", map[string]any{"tabIds": []string{tabOneID}, "targetGroupId": "0"})
	require.Equal(t, "updated", updated["operation"])
	assertDelay(0.25, 1.5)
	invokeWebFuzzerTool(t, ctx, srv, "update_web_fuzzer_tab", map[string]any{"tabId": tabOneID, "maxDelaySeconds": 2.5})
	assertDelay(0.25, 2.5)
	_, err = InvokeBuiltinTool(ctx, srv, "update_web_fuzzer_tab", map[string]any{"tabId": tabOneID, "minDelaySeconds": 3.0})
	require.ErrorContains(t, err, "random delay")
	assertDelay(0.25, 2.5)
	invokeWebFuzzerTool(t, ctx, srv, "update_web_fuzzer_tab", map[string]any{"tabId": tabOneID, "minDelaySeconds": 0.0, "maxDelaySeconds": 0.0})
	assertDelay(0, 0)

	groupUpdated := invokeWebFuzzerTool(t, ctx, srv, "move_web_fuzzer_tabs", map[string]any{

		"targetGroupId": groupID,

		"tabIds": []string{tabOneID, manualTabID},
	})
	require.Equal(t, "tabs-moved", groupUpdated["operation"])
	invokeWebFuzzerTool(t, ctx, srv, "update_web_fuzzer_group", map[string]any{"groupId": groupID, "groupName": "renamed lifecycle group"})

	groupDeleted := invokeWebFuzzerTool(t, ctx, srv, "delete_web_fuzzer_group", map[string]any{

		"groupId":        groupID,
		"tabDisposition": "ungroup",
	})
	require.Equal(t, "group-deleted", groupDeleted["operation"])

	response, err := srv.grpcClient.QueryFuzzerConfig(ctx, &ypb.QueryFuzzerConfigRequest{
		PageId:     []string{tabOneID, tabTwoID, manualTabID},
		Pagination: &ypb.Paging{Limit: -1},
	})
	require.NoError(t, err)
	require.Len(t, response.GetData(), 3)
	for _, config := range response.GetData() {
		item, parseErr := yakit.ParseWebFuzzerConfig(config)
		require.NoError(t, parseErr)
		require.Equal(t, "0", item.GroupID)
	}

	deleted := invokeWebFuzzerTool(t, ctx, srv, "close_web_fuzzer_tabs", map[string]any{
		"tabIds": []string{tabOneID, tabTwoID, manualTabID},
	})
	require.ElementsMatch(t, []any{tabOneID, tabTwoID, manualTabID}, deleted["closedTabIds"])
}

func TestWebFuzzerTabGroupMembershipModesAndCascadeDelete(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.CallPostInitDatabase()
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	require.NoError(t, srv.BindLocalGRPCClient())

	ctx := context.Background()
	originalLiveCache, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	_, err = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: "[]"})
	require.NoError(t, err)
	defer func() {
		_, _ = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{
			Key:   yakit.WebFuzzerCacheProjectKey,
			Value: originalLiveCache.GetValue(),
		})
	}()

	groupID := uuid.NewString() + "-group"
	tabA := uuid.NewString()
	tabB := uuid.NewString()
	tabC := uuid.NewString()
	tabD := uuid.NewString()
	allIDs := []string{groupID, tabA, tabB, tabC, tabD}
	defer func() {
		_, _ = srv.grpcClient.DeleteFuzzerConfig(ctx, &ypb.DeleteFuzzerConfigRequest{PageId: allIDs})
	}()

	tabs := make([]any, 0, 4)
	for _, pageID := range []string{tabA, tabB, tabC, tabD} {
		tabs = append(tabs, map[string]any{
			"tabId":   pageID,
			"tabName": "membership tab",
			"request": "GET /membership HTTP/1.1\r\nHost: example.com\r\n\r\n",
			"isHttps": false,
		})
	}
	invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_tabs", map[string]any{"tabs": tabs, "openFlag": false})
	invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_group", map[string]any{
		"groupId": groupID, "groupName": "membership", "tabIds": []string{tabA, tabB},
	})
	require.Equal(t, map[string]string{tabA: groupID, tabB: groupID, tabC: "0", tabD: "0"},
		webFuzzerTabMemberships(t, readWebFuzzerTestInventory(t, ctx, srv, map[string]any{"kind": "tab"})))

	invokeWebFuzzerTool(t, ctx, srv, "move_web_fuzzer_tabs", map[string]any{
		"targetGroupId": "0", "tabIds": []string{tabA},
	})
	require.Equal(t, map[string]string{tabA: "0", tabB: groupID, tabC: "0", tabD: "0"},
		webFuzzerTabMemberships(t, readWebFuzzerTestInventory(t, ctx, srv, map[string]any{"kind": "tab"})))

	invokeWebFuzzerTool(t, ctx, srv, "move_web_fuzzer_tabs", map[string]any{
		"targetGroupId": groupID, "tabIds": []string{tabC},
	})
	require.Equal(t, map[string]string{tabA: "0", tabB: groupID, tabC: groupID, tabD: "0"},
		webFuzzerTabMemberships(t, readWebFuzzerTestInventory(t, ctx, srv, map[string]any{"kind": "tab"})))

	invokeWebFuzzerTool(t, ctx, srv, "set_web_fuzzer_group_tabs", map[string]any{
		"groupId": groupID, "tabIds": []string{tabA, tabD},
	})
	require.Equal(t, map[string]string{tabA: groupID, tabB: "0", tabC: "0", tabD: groupID},
		webFuzzerTabMemberships(t, readWebFuzzerTestInventory(t, ctx, srv, map[string]any{"kind": "tab"})))

	deleted := invokeWebFuzzerTool(t, ctx, srv, "delete_web_fuzzer_group", map[string]any{
		"groupId": groupID, "tabDisposition": "close",
	})
	require.ElementsMatch(t, []any{tabA, tabD}, deleted["closedTabIds"])
	require.Equal(t, []any{groupID}, deleted["deletedGroupIds"])
	remaining := readWebFuzzerTestInventory(t, ctx, srv, map[string]any{})
	require.EqualValues(t, 0, remaining["totalGroups"])
	require.Equal(t, map[string]string{tabB: "0", tabC: "0"}, webFuzzerTabMemberships(t, remaining))

	invokeWebFuzzerTool(t, ctx, srv, "close_web_fuzzer_tabs", map[string]any{"tabIds": []string{tabB, tabC}})
}

func TestWebFuzzerTabInvalidMutationsAreAtomic(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.CallPostInitDatabase()
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	require.NoError(t, srv.BindLocalGRPCClient())

	ctx := context.Background()
	originalLiveCache, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	_, err = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: "[]"})
	require.NoError(t, err)
	defer func() {
		_, _ = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{
			Key:   yakit.WebFuzzerCacheProjectKey,
			Value: originalLiveCache.GetValue(),
		})
	}()

	existingID := uuid.NewString()
	newID := uuid.NewString()
	missingID := uuid.NewString()
	invalidGroupID := uuid.NewString() + "-group"
	allIDs := []string{existingID, newID, invalidGroupID}
	defer func() {
		_, _ = srv.grpcClient.DeleteFuzzerConfig(ctx, &ypb.DeleteFuzzerConfigRequest{PageId: allIDs})
	}()

	invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_tabs", map[string]any{"tabs": []any{map[string]any{
		"tabId": existingID, "tabName": "existing", "request": "GET / HTTP/1.1\r\nHost: example.com\r\n\r\n", "isHttps": false,
	}}, "openFlag": true})

	_, err = InvokeBuiltinTool(ctx, srv, "create_web_fuzzer_tabs", map[string]any{
		"tabs": []any{
			map[string]any{"tabId": newID, "request": "GET /new HTTP/1.1\r\nHost: example.com\r\n\r\n", "isHttps": false},
			map[string]any{"tabId": existingID, "request": "GET /duplicate HTTP/1.1\r\nHost: example.com\r\n\r\n", "isHttps": false},
		},
	})
	require.ErrorContains(t, err, "already exists")
	_, err = InvokeBuiltinTool(ctx, srv, "create_web_fuzzer_tabs", map[string]any{
		"tabs": []any{
			map[string]any{"tabId": newID, "request": "GET /new HTTP/1.1\r\nHost: example.com\r\n\r\n", "isHttps": false},
			map[string]any{"request": "GET /invalid HTTP/1.1\r\nHost: example.com\r\n\r\n", "isHttps": false, "minDelaySeconds": 2.0, "maxDelaySeconds": 1.0},
		},
	})
	require.ErrorContains(t, err, "random delay")

	_, err = InvokeBuiltinTool(ctx, srv, "create_web_fuzzer_group", map[string]any{
		"groupId": invalidGroupID, "groupName": "invalid", "tabIds": []string{existingID, missingID},
	})
	require.ErrorContains(t, err, "does not exist")

	_, err = InvokeBuiltinTool(ctx, srv, "close_web_fuzzer_tabs", map[string]any{"tabIds": []string{existingID, missingID}})
	require.ErrorContains(t, err, "does not exist")

	_, err = InvokeBuiltinTool(ctx, srv, "move_web_fuzzer_tabs", map[string]any{
		"tabIds": []string{existingID}, "targetGroupId": invalidGroupID,
	})
	require.ErrorContains(t, err, "does not exist")

	state := readWebFuzzerTestInventory(t, ctx, srv, map[string]any{})
	require.EqualValues(t, 0, state["totalGroups"])
	require.Equal(t, map[string]string{existingID: "0"}, webFuzzerTabMemberships(t, state))

	invokeWebFuzzerTool(t, ctx, srv, "close_web_fuzzer_tabs", map[string]any{"tabIds": []string{existingID}})
}

func TestMutateWebFuzzerConfigPreservesUnknownFields(t *testing.T) {
	config, err := yakit.BuildWebFuzzerConfig(&ypb.FuzzerRequest{
		Request: "GET / HTTP/1.1\r\nHost: example.com\r\n\r\n",
	}, func(options *yakit.WebFuzzerPageBuildOptions) {
		options.PageID = "preserve-fields"
	})
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal([]byte(config.GetConfig()), &raw))
	raw["futureTopLevelField"] = map[string]any{"enabled": true}
	raw["pageParams"].(map[string]any)["futurePageField"] = "kept"
	withUnknown, err := json.Marshal(raw)
	require.NoError(t, err)
	config.Config = string(withUnknown)

	updated, err := mutateWebFuzzerConfig(config, func(root map[string]any) error {
		root["verbose"] = "renamed"
		return nil
	})
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(updated.GetConfig()), &raw))
	require.Equal(t, map[string]any{"enabled": true}, raw["futureTopLevelField"])
	require.Equal(t, "kept", raw["pageParams"].(map[string]any)["futurePageField"])
}

func TestWebFuzzerGroupColorOverviewUsesUnusedThenLeastUsedColor(t *testing.T) {
	state := &webFuzzerState{}
	for index, color := range yakit.WebFuzzerGroupColors() {
		config, err := yakit.BuildWebFuzzerGroupConfig("group-"+color, func(options *yakit.WebFuzzerGroupBuildOptions) {
			options.GroupID = color + "-group"
			options.Color = color
			options.SortField = int64(index + 1)
		})
		require.NoError(t, err)
		item, err := yakit.ParseWebFuzzerConfig(config)
		require.NoError(t, err)
		state.Items = append(state.Items, &webFuzzerStoredItem{Config: config, Item: item, IsGroup: true})
	}

	overview := state.groupColorOverview()
	require.Empty(t, overview["availableGroupColors"])
	require.Equal(t, false, overview["presetColorCollisionAvoidable"])
	require.Equal(t, true, overview["colorCollisionAvoidable"])
	require.Equal(t, yakit.WebFuzzerDefaultGroupColor, overview["recommendedGroupColor"])

	extraPurple, err := yakit.BuildWebFuzzerGroupConfig("second-purple", func(options *yakit.WebFuzzerGroupBuildOptions) {
		options.GroupID = "second-purple-group"
	})
	require.NoError(t, err)
	extraItem, err := yakit.ParseWebFuzzerConfig(extraPurple)
	require.NoError(t, err)
	state.Items = append(state.Items, &webFuzzerStoredItem{Config: extraPurple, Item: extraItem, IsGroup: true})

	overview = state.groupColorOverview()
	require.Equal(t, "blue", overview["recommendedGroupColor"])
}

func TestCreateWebFuzzerTabsReusesExistingGroup(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.CallPostInitDatabase()
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	require.NoError(t, srv.BindLocalGRPCClient())

	ctx := context.Background()
	originalLiveCache, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	_, err = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: "[]"})
	require.NoError(t, err)

	groupID := uuid.NewString() + "-group"
	firstTabID := uuid.NewString()
	secondTabID := uuid.NewString()
	allIDs := []string{groupID, firstTabID, secondTabID}
	defer func() {
		_, _ = srv.grpcClient.DeleteFuzzerConfig(ctx, &ypb.DeleteFuzzerConfigRequest{PageId: allIDs})
		_, _ = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{
			Key:   yakit.WebFuzzerCacheProjectKey,
			Value: originalLiveCache.GetValue(),
		})
	}()

	created := invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_group", map[string]any{
		"groupName": "漏洞328复测",

		"openFlag": false,
		"initialTabs": []any{
			map[string]any{
				"tabId":   firstTabID,
				"tabName": "328-对照",
				"request": "GET /first HTTP/1.1\r\nHost: example.com\r\n\r\n",
				"isHttps": false,
			},
		},
	})
	require.Equal(t, "group-created", created["operation"])
	groupID = created["groupId"].(string)
	allIDs = append(allIDs, groupID)
	require.NotEmpty(t, groupID)
	require.Equal(t, "漏洞328复测", created["groupName"])

	// The second call reuses the group and must not overwrite its metadata.
	reused := invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_tabs", map[string]any{
		"targetGroupId": groupID,
		"openFlag":      false,
		"tabs": []any{
			map[string]any{
				"tabId":   secondTabID,
				"tabName": "328-回读",
				"request": "GET /second HTTP/1.1\r\nHost: example.com\r\n\r\n",
				"isHttps": false,
			},
		},
	})
	require.Equal(t, "created", reused["operation"])
	require.Equal(t, groupID, reused["groupId"])
	require.Equal(t, "漏洞328复测", reused["groupName"])

	queried := readWebFuzzerTestInventory(t, ctx, srv, map[string]any{})
	require.EqualValues(t, 1, queried["totalGroups"])
	require.EqualValues(t, 2, queried["totalTabs"])
	require.Equal(t, map[string]string{firstTabID: groupID, secondTabID: groupID}, webFuzzerTabMemberships(t, queried))

	liveCache, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	var items []map[string]any
	require.NoError(t, json.Unmarshal([]byte(liveCache.GetValue()), &items))
	groupCount := 0
	maxChildSort := int64(0)
	for _, item := range items {
		if id, _ := item["id"].(string); id == groupID {
			groupCount++
		}
		if groupIDValue, _ := item["groupId"].(string); groupIDValue == groupID {
			if sortField, ok := item["sortFieId"].(float64); ok && int64(sortField) > maxChildSort {
				maxChildSort = int64(sortField)
			}
		}
	}
	require.Equal(t, 1, groupCount)
	require.Equal(t, int64(2), maxChildSort)

	response, err := srv.grpcClient.QueryFuzzerConfig(ctx, &ypb.QueryFuzzerConfigRequest{
		PageId:     []string{groupID},
		Pagination: &ypb.Paging{Limit: -1},
	})
	require.NoError(t, err)
	require.Len(t, response.GetData(), 1)
	groupItem, err := yakit.ParseWebFuzzerConfig(response.GetData()[0])
	require.NoError(t, err)
	require.Equal(t, "漏洞328复测", groupItem.Verbose)
}

func TestCreateWebFuzzerTabsRejectsSavedOnlyGroup(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.CallPostInitDatabase()
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	require.NoError(t, srv.BindLocalGRPCClient())

	ctx := context.Background()
	originalLiveCache, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	// Simulate a stale live-cache that does not contain the persisted group.
	_, err = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: "[]"})
	require.NoError(t, err)

	groupID := uuid.NewString() + "-group"
	existingTabID := uuid.NewString()
	newTabID := uuid.NewString()
	allIDs := []string{groupID, existingTabID, newTabID}
	defer func() {
		_, _ = srv.grpcClient.DeleteFuzzerConfig(ctx, &ypb.DeleteFuzzerConfigRequest{PageId: allIDs})
		_, _ = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{
			Key:   yakit.WebFuzzerCacheProjectKey,
			Value: originalLiveCache.GetValue(),
		})
	}()

	groupConfig, err := yakit.BuildWebFuzzerGroupConfig("DB 已有分组", func(options *yakit.WebFuzzerGroupBuildOptions) {
		options.GroupID = groupID
		options.SortField = 1
	})
	require.NoError(t, err)
	existingTab, err := yakit.BuildWebFuzzerConfig(&ypb.FuzzerRequest{
		Request: "GET /existing HTTP/1.1\r\nHost: example.com\r\n\r\n",
	}, func(options *yakit.WebFuzzerPageBuildOptions) {
		options.PageID = existingTabID
		options.GroupID = groupID
		options.SortField = 5
		options.TabName = "existing member"
	})
	require.NoError(t, err)
	_, err = srv.grpcClient.SaveFuzzerConfig(ctx, &ypb.SaveFuzzerConfigRequest{
		Data: []*ypb.FuzzerConfig{groupConfig, existingTab},
	})
	require.NoError(t, err)

	// A saved-only group may have been closed deliberately. Appending must
	// never resurrect it or any of its saved members.
	_, err = InvokeBuiltinTool(ctx, srv, "create_web_fuzzer_tabs", map[string]any{
		"targetGroupId": groupID, "openFlag": false,
		"tabs": []any{map[string]any{"tabId": newTabID, "request": "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n", "isHttps": false}},
	})
	require.ErrorContains(t, err, "does not exist")
	queried := readWebFuzzerTestInventory(t, ctx, srv, map[string]any{})
	require.EqualValues(t, 0, queried["totalGroups"])
	require.EqualValues(t, 0, queried["totalTabs"])

	response, err := srv.grpcClient.QueryFuzzerConfig(ctx, &ypb.QueryFuzzerConfigRequest{
		PageId:     []string{groupID},
		Pagination: &ypb.Paging{Limit: -1},
	})
	require.NoError(t, err)
	require.Len(t, response.GetData(), 1)
	groupItem, err := yakit.ParseWebFuzzerConfig(response.GetData()[0])
	require.NoError(t, err)
	require.Equal(t, "DB 已有分组", groupItem.Verbose)
}

func TestManageWebFuzzerGroupRejectsDatabaseGroupWhenCacheIsStale(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.CallPostInitDatabase()
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	require.NoError(t, srv.BindLocalGRPCClient())

	ctx := context.Background()
	originalLiveCache, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	_, err = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey, Value: "[]"})
	require.NoError(t, err)

	groupID := uuid.NewString() + "-group"
	tabID := uuid.NewString()
	allIDs := []string{groupID, tabID}
	defer func() {
		_, _ = srv.grpcClient.DeleteFuzzerConfig(ctx, &ypb.DeleteFuzzerConfigRequest{PageId: allIDs})
		_, _ = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{
			Key:   yakit.WebFuzzerCacheProjectKey,
			Value: originalLiveCache.GetValue(),
		})
	}()

	invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_tabs", map[string]any{"tabs": []any{map[string]any{
		"tabId":   tabID,
		"tabName": "loose tab",
		"request": "GET /loose HTTP/1.1\r\nHost: example.com\r\n\r\n",
		"isHttps": false,
	}}, "openFlag": false})
	groupConfig, err := yakit.BuildWebFuzzerGroupConfig("DB 已有分组", func(options *yakit.WebFuzzerGroupBuildOptions) {
		options.GroupID = groupID
	})
	require.NoError(t, err)
	_, err = srv.grpcClient.SaveFuzzerConfig(ctx, &ypb.SaveFuzzerConfigRequest{
		Data: []*ypb.FuzzerConfig{groupConfig},
	})
	require.NoError(t, err)

	_, err = InvokeBuiltinTool(ctx, srv, "create_web_fuzzer_group", map[string]any{

		"groupId":   groupID,
		"groupName": "不应覆盖",
		"tabIds":    []string{tabID},
	})
	require.ErrorContains(t, err, "already exists")

	response, err := srv.grpcClient.QueryFuzzerConfig(ctx, &ypb.QueryFuzzerConfigRequest{
		PageId:     []string{groupID},
		Pagination: &ypb.Paging{Limit: -1},
	})
	require.NoError(t, err)
	require.Len(t, response.GetData(), 1)
	groupItem, err := yakit.ParseWebFuzzerConfig(response.GetData()[0])
	require.NoError(t, err)
	require.Equal(t, "DB 已有分组", groupItem.Verbose)
}

func TestQueryWebFuzzerTabsDedupesLegacyCache(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.CallPostInitDatabase()
	srv, err := NewMCPServer(WithEnableAllToolSets(), WithDatabaseProvider(nil, consts.GetGormProjectDatabase))
	require.NoError(t, err)
	require.NoError(t, srv.BindLocalGRPCClient())

	ctx := context.Background()
	originalLiveCache, err := srv.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	require.NoError(t, err)
	defer func() {
		_, _ = srv.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{
			Key:   yakit.WebFuzzerCacheProjectKey,
			Value: originalLiveCache.GetValue(),
		})
	}()

	groupID := uuid.NewString() + "-group"
	staleGroup, err := yakit.BuildWebFuzzerGroupConfig("漏洞328复测", func(options *yakit.WebFuzzerGroupBuildOptions) {
		options.GroupID = groupID
		options.SortField = 1
	})
	require.NoError(t, err)
	currentGroup, err := yakit.BuildWebFuzzerGroupConfig("未命名[恢复1]", func(options *yakit.WebFuzzerGroupBuildOptions) {
		options.GroupID = groupID
		options.SortField = 2
	})
	require.NoError(t, err)
	duplicated := "[" + staleGroup.GetConfig() + "," + currentGroup.GetConfig() + `,{"id":"legacy-member","groupId":"` + groupID + `","pageParams":{"request":"GET / HTTP/1.1"}}]`
	// Bypass the RPC normalizer to exercise the loadWebFuzzerState fallback.
	require.NoError(t, yakit.SetProjectKey(consts.GetGormProjectDatabase(), yakit.WebFuzzerCacheProjectKey, duplicated))

	queried := readWebFuzzerTestInventory(t, ctx, srv, map[string]any{})
	require.EqualValues(t, 1, queried["totalGroups"])
	groups, ok := queried["groups"].([]any)
	require.True(t, ok)
	require.Len(t, groups, 1)
	group, ok := groups[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, groupID, group["groupId"])
	require.Equal(t, "漏洞328复测", group["name"])
}

func invokeWebFuzzerTool(t *testing.T, ctx context.Context, srv *MCPServer, name string, args map[string]any) map[string]any {
	t.Helper()
	result, err := InvokeBuiltinTool(ctx, srv, name, args)
	require.NoError(t, err)
	return decodeWebFuzzerToolResult(t, result)
}

func decodeWebFuzzerToolResult(t *testing.T, result *rawmcp.CallToolResult) map[string]any {
	t.Helper()
	require.NotNil(t, result)
	require.NotEmpty(t, result.Content)
	text, ok := result.Content[0].(rawmcp.TextContent)
	require.True(t, ok)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal([]byte(text.Text), &decoded))
	return decoded
}

func webFuzzerTabMemberships(t *testing.T, result map[string]any) map[string]string {
	t.Helper()
	memberships := make(map[string]string)
	tabs, ok := result["tabs"].([]any)
	require.True(t, ok)
	for _, rawTab := range tabs {
		tab, ok := rawTab.(map[string]any)
		require.True(t, ok)
		pageID, ok := tab["tabId"].(string)
		require.True(t, ok)
		groupID, ok := tab["groupId"].(string)
		require.True(t, ok)
		memberships[pageID] = groupID
	}
	return memberships
}

func readWebFuzzerTestInventory(t *testing.T, ctx context.Context, srv *MCPServer, args map[string]any) map[string]any {
	t.Helper()
	tabArgs := map[string]any{"limit": 500}
	groupArgs := map[string]any{"limit": 500}
	if ids, ok := args["tabIds"]; ok {
		tabArgs["tabIds"] = ids
		groupArgs["groupIds"] = ids
	}
	if include, ok := args["includeRequest"]; ok {
		tabArgs["includeRequest"] = include
	}
	tabs := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_tabs", tabArgs)
	groups := invokeWebFuzzerTool(t, ctx, srv, "list_web_fuzzer_groups", groupArgs)
	require.NotContains(t, tabs, "nextCursor")
	require.NotContains(t, groups, "nextCursor")
	result := map[string]any{"tabs": tabs["items"], "groups": groups["items"], "totalTabs": tabs["total"], "totalGroups": groups["total"], "source": tabs["source"]}
	for k, v := range groups["colorOverview"].(map[string]any) {
		result[k] = v
	}
	return result
}
