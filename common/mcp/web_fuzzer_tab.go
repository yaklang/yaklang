package mcp

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type webFuzzerTabCreateInput struct {
	Request         string  `mapstructure:"request"`
	IsHTTPS         *bool   `mapstructure:"isHttps"`
	TabName         string  `mapstructure:"tabName"`
	TabID           string  `mapstructure:"tabId"`
	Proxy           string  `mapstructure:"proxy"`
	Concurrent      *int64  `mapstructure:"concurrent"`
	MinDelaySeconds float64 `mapstructure:"minDelaySeconds"`
	MaxDelaySeconds float64 `mapstructure:"maxDelaySeconds"`
	HotPatchCode    string  `mapstructure:"hotPatchCode"`
	ActualAddr      string  `mapstructure:"actualAddr"`
}

type webFuzzerStoredItem struct {
	Config   *ypb.FuzzerConfig
	Item     *yakit.WebFuzzerPageCacheItem
	ParseErr error
	IsGroup  bool
}

type webFuzzerState struct {
	Items       []*webFuzzerStoredItem
	ByID        map[string]*webFuzzerStoredItem
	Errors      []map[string]any
	tabsByGroup map[string][]*webFuzzerStoredItem
}

func decodeWebFuzzerArguments(arguments map[string]any, target any) error {
	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		DecodeHook:  decodeHook,
		Result:      target,
		ErrorUnused: true,
	})
	if err != nil {
		return utils.Wrap(err, "BUG: new map structure decoder error")
	}
	if err := decoder.Decode(arguments); err != nil {
		return utils.Wrap(err, "invalid argument")
	}
	return nil
}

func (input webFuzzerTabCreateInput) build(groupID string, sortField int64, fallbackName string) (*ypb.FuzzerConfig, error) {
	pageID := strings.TrimSpace(input.TabID)
	if pageID == "0" || yakit.WebFuzzerConfigTypeForID(pageID) == yakit.WebFuzzerConfigTypePageGroup {
		return nil, utils.Error("tabId cannot be 0 or end in group; omit tabId to generate a valid ID")
	}
	if err := validateWebFuzzerDelay(input.MinDelaySeconds, input.MaxDelaySeconds); err != nil {
		return nil, err
	}
	if input.IsHTTPS == nil {
		return nil, utils.Error("isHttps is required for each new tab; use false for HTTP or true for HTTPS")
	}
	if input.Concurrent != nil && *input.Concurrent < 1 {
		return nil, utils.Error("concurrent must be a positive integer")
	}
	req := &ypb.FuzzerRequest{
		Request:         input.Request,
		IsHTTPS:         *input.IsHTTPS,
		Proxy:           input.Proxy,
		DelayMinSeconds: input.MinDelaySeconds,
		DelayMaxSeconds: input.MaxDelaySeconds,
		HotPatchCode:    input.HotPatchCode,
		ActualAddr:      input.ActualAddr,
	}
	if input.Concurrent != nil {
		req.Concurrent = *input.Concurrent
	}
	return yakit.BuildWebFuzzerConfig(req, func(opts *yakit.WebFuzzerPageBuildOptions) {
		if pageID := strings.TrimSpace(input.TabID); pageID != "" {
			opts.PageID = pageID
		}
		if tabName := strings.TrimSpace(input.TabName); tabName != "" {
			opts.TabName = tabName
		} else if fallbackName != "" {
			opts.TabName = fallbackName
		}
		opts.GroupID = groupID
		opts.SortField = sortField
	})
}

func validateWebFuzzerDelay(min, max float64) error {
	if math.IsNaN(min) || math.IsInf(min, 0) || math.IsNaN(max) || math.IsInf(max, 0) || min < 0 || max < 0 || min > max {
		return utils.Error("random delay must be finite and satisfy 0 <= minDelaySeconds <= maxDelaySeconds")
	}
	return nil
}

func handleExecuteWebFuzzerTab(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			TabID           string   `mapstructure:"tabId"`
			TimeoutSeconds  int64    `mapstructure:"timeoutSeconds"`
			MinDelaySeconds *float64 `mapstructure:"minDelaySeconds"`
			MaxDelaySeconds *float64 `mapstructure:"maxDelaySeconds"`
		}
		if err := decodeWebFuzzerArguments(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if (args.MinDelaySeconds == nil) != (args.MaxDelaySeconds == nil) {
			return nil, utils.Error("minDelaySeconds and maxDelaySeconds must be supplied together for execution overrides")
		}
		if args.MinDelaySeconds != nil {
			if err := validateWebFuzzerDelay(*args.MinDelaySeconds, *args.MaxDelaySeconds); err != nil {
				return nil, err
			}
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		item, err := state.requireTab(args.TabID)
		if err != nil {
			return nil, err
		}
		pageID := item.Config.GetPageId()
		timeout := args.TimeoutSeconds
		if timeout == 0 {
			timeout = 60
		}
		if timeout < 1 || timeout > 300 {
			return nil, utils.Error("timeoutSeconds must be between 1 and 300")
		}
		db := s.getProjectDatabase()
		if db == nil {
			return nil, utils.Error("project database is unavailable")
		}
		executionID := uuid.NewString()
		startedAt := time.Now()
		yakit.BroadcastWebFuzzerExecution(executionID, pageID, startedAt.Add(time.Duration(timeout)*time.Second).UnixMilli(), func(push *yakit.WebFuzzerExecutionPush) {
			push.MinDelaySeconds = args.MinDelaySeconds
			push.MaxDelaySeconds = args.MaxDelaySeconds
		})
		task, err := waitForWebFuzzerExecution(ctx, db, pageID, executionID, time.Duration(timeout)*time.Second)
		if err != nil {
			return nil, err
		}
		return NewCommonCallToolResult(map[string]any{
			"operation":        "completed",
			"executionId":      executionID,
			"tabId":            pageID,
			"taskId":           task.ID,
			"elapsedMs":        time.Since(startedAt).Milliseconds(),
			"ok":               task.Ok,
			"reason":           task.Reason,
			"totalResponses":   task.HTTPFlowTotal,
			"successResponses": task.HTTPFlowSuccessCount,
			"failedResponses":  task.HTTPFlowFailedCount,
		})
	}
}

func handleQueryWebFuzzerExecutionResult(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			TaskID int64 `mapstructure:"taskId"`
			Limit  int64 `mapstructure:"limit"`
		}
		if err := decodeWebFuzzerArguments(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if args.TaskID < 1 {
			return nil, utils.Error("taskId must be positive")
		}
		if args.Limit == 0 {
			args.Limit = 10
		}
		if args.Limit < 1 || args.Limit > 100 {
			return nil, utils.Error("limit must be between 1 and 100")
		}
		db := s.getProjectDatabase()
		if db == nil {
			return nil, utils.Error("project database is unavailable")
		}
		task, err := yakit.GetWebFuzzerTaskById(db, int(args.TaskID))
		if err != nil {
			if gorm.IsRecordNotFoundError(err) {
				return nil, utils.Errorf("Web Fuzzer task %d was not found", args.TaskID)
			}
			return nil, utils.Wrap(err, "query Web Fuzzer task")
		}
		responses, err := yakit.QueryWebFuzzerResponsesByTaskId(db, int64(task.ID), int(args.Limit))
		if err != nil {
			return nil, utils.Wrap(err, "query Web Fuzzer responses")
		}
		summaries := make([]map[string]any, 0, len(responses))
		for _, response := range responses {
			summaries = append(summaries, map[string]any{
				"responseId":  response.ID,
				"ok":          response.OK,
				"statusCode":  response.StatusCode,
				"durationMs":  response.DurationMs,
				"url":         response.Url,
				"storedBytes": len(response.Content),
			})
		}
		return NewCommonCallToolResult(map[string]any{
			"taskId":            task.ID,
			"ok":                task.Ok,
			"reason":            task.Reason,
			"totalResponses":    task.HTTPFlowTotal,
			"successResponses":  task.HTTPFlowSuccessCount,
			"failedResponses":   task.HTTPFlowFailedCount,
			"returnedResponses": len(summaries),
			"responses":         summaries,
		})
	}
}

func waitForWebFuzzerExecution(ctx context.Context, db *gorm.DB, pageID, executionID string, timeout time.Duration) (*schema.WebFuzzerTask, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		task, err := yakit.GetLatestWebFuzzerTaskByFuzzerIndex(db, executionID, pageID)
		if err == nil {
			return task, nil
		}
		if !gorm.IsRecordNotFoundError(err) {
			return nil, utils.Wrap(err, "query Web Fuzzer execution")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, utils.Errorf("Web Fuzzer execution %s did not finish within %s; ensure a compatible Yakit UI is connected", executionID, timeout)
		case <-ticker.C:
		}
	}
}

func handleCreateWebFuzzerTabs(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			Tabs          []webFuzzerTabCreateInput
			TargetGroupID string
			OpenFlag      *bool
		}
		if err := decodeWebFuzzerArguments(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		groupID := strings.TrimSpace(args.TargetGroupID)
		if groupID == "" {
			groupID = "0"
		}
		if groupID != "0" {
			if _, err := state.requireGroup(groupID); err != nil {
				return nil, err
			}
		}
		return createWebFuzzerTabs(ctx, s, state, args.Tabs, groupID, nil, boolArgumentDefault(args.OpenFlag, true))
	}
}

// Persist the validated batch before a single existing-protocol UI push.
// newGroup is supplied only by create_web_fuzzer_group.
func createWebFuzzerTabs(ctx context.Context, s *MCPServer, state *webFuzzerState, tabs []webFuzzerTabCreateInput, groupID string, newGroup *ypb.FuzzerConfig, openFlag bool) (*mcp.CallToolResult, error) {
	if len(tabs) == 0 {
		return nil, utils.Error("tabs is required and must not be empty")
	}
	configs := make([]*ypb.FuzzerConfig, 0, len(tabs)+1)
	if newGroup != nil {
		configs = append(configs, newGroup)
	}
	base := state.nextTopLevelSort()
	if groupID != "0" {
		base = state.nextGroupSort(groupID)
	}
	seen := map[string]bool{groupID: true}
	tabIDs := []string{}
	for index, input := range tabs {
		config, err := input.build(groupID, base+int64(index), "MCP Web Fuzzer "+utils.InterfaceToString(index+1))
		if err != nil {
			return nil, utils.Wrapf(err, "invalid tabs[%d]", index)
		}
		id := config.PageId
		if state.ByID[id] != nil {
			return nil, utils.Errorf("web fuzzer tabId %q already exists", id)
		}
		if seen[id] {
			return nil, utils.Errorf("duplicate tabId %q in batch", id)
		}
		seen[id] = true
		configs = append(configs, config)
		tabIDs = append(tabIDs, id)
	}
	if err := saveWebFuzzerState(ctx, s, state, configs, nil); err != nil {
		return nil, err
	}
	yakit.BroadcastWebFuzzerTab(openFlag, configs...)
	operation := "created"
	if newGroup != nil {
		operation = "group-created"
	}
	result := webFuzzerMutationResult(operation, openFlag, configs, nil)
	result["tabIds"] = tabIDs
	if groupID != "0" {
		result["groupId"] = groupID
		if newGroup != nil {
			item, _ := yakit.ParseWebFuzzerConfig(newGroup)
			result["groupName"] = item.Verbose
		} else {
			result["groupName"] = state.ByID[groupID].Item.Verbose
		}
	}
	return NewCommonCallToolResult(result)
}

func handleUpdateWebFuzzerTab(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		arguments := request.Params.Arguments
		var args struct {
			TabID           string   `mapstructure:"tabId"`
			TabName         string   `mapstructure:"tabName"`
			Request         string   `mapstructure:"request"`
			IsHTTPS         bool     `mapstructure:"isHttps"`
			Proxy           string   `mapstructure:"proxy"`
			Concurrent      int64    `mapstructure:"concurrent"`
			MinDelaySeconds *float64 `mapstructure:"minDelaySeconds"`
			MaxDelaySeconds *float64 `mapstructure:"maxDelaySeconds"`
			HotPatchCode    string   `mapstructure:"hotPatchCode"`
			ActualAddr      string   `mapstructure:"actualAddr"`
			Sort            int64    `mapstructure:"sort"`
			OpenFlag        *bool    `mapstructure:"openFlag"`
		}
		if err := decodeWebFuzzerArguments(arguments, &args); err != nil {
			return nil, err
		}
		args.TabID = strings.TrimSpace(args.TabID)
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		record, err := state.requireTab(args.TabID)
		if err != nil {
			return nil, err
		}

		updated, err := mutateWebFuzzerConfig(record.Config, func(root map[string]any) error {
			if _, exists := arguments["tabName"]; exists {
				name := strings.TrimSpace(args.TabName)
				if name == "" {
					return utils.Error("tabName must not be empty")
				}
				root["verbose"] = name
			}
			if _, exists := arguments["sort"]; exists {
				if args.Sort < 1 {
					return utils.Error("sort must be at least 1")
				}
				root["sortFieId"] = args.Sort
			}

			params := ensureWebFuzzerPageParams(root)
			if _, exists := arguments["request"]; exists {
				if args.Request == "" {
					return utils.Error("request must not be empty")
				}
				params["request"] = args.Request
			}
			if _, exists := arguments["isHttps"]; exists {
				params["isHttps"] = args.IsHTTPS
			}
			if _, exists := arguments["proxy"]; exists {
				params["proxy"] = splitWebFuzzerProxy(args.Proxy)
			}
			if _, exists := arguments["concurrent"]; exists {
				if args.Concurrent < 1 {
					return utils.Error("concurrent must be at least 1")
				}
				params["concurrent"] = args.Concurrent
			}
			if _, exists := arguments["hotPatchCode"]; exists {
				params["hotPatchCode"] = args.HotPatchCode
			}
			if _, exists := arguments["actualAddr"]; exists {
				params["actualHost"] = args.ActualAddr
			}
			if args.MinDelaySeconds != nil || args.MaxDelaySeconds != nil {
				var min, max float64
				if current := record.Item.PageParams; current != nil {
					min, max = current.MinDelaySeconds, current.MaxDelaySeconds
				}
				if args.MinDelaySeconds != nil {
					min = *args.MinDelaySeconds
					params["minDelaySeconds"] = min
				}
				if args.MaxDelaySeconds != nil {
					max = *args.MaxDelaySeconds
					params["maxDelaySeconds"] = max
				}
				if err := validateWebFuzzerDelay(min, max); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}

		if err := saveWebFuzzerState(ctx, s, state, []*ypb.FuzzerConfig{updated}, nil); err != nil {
			return nil, err
		}
		openFlag := boolArgumentDefault(args.OpenFlag, false)
		yakit.BroadcastWebFuzzerTabChanged(yakit.WebFuzzerTabPushActionUpdate, openFlag, []*ypb.FuzzerConfig{updated}, nil)
		return NewCommonCallToolResult(webFuzzerMutationResult("updated", openFlag, []*ypb.FuzzerConfig{updated}, nil))
	}
}

func handleCloseWebFuzzerTabs(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			TabIDs []string `mapstructure:"tabIds"`
		}
		if err := decodeWebFuzzerArguments(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		pageIDs, err := validateWebFuzzerTabIDs(args.TabIDs)
		if err != nil {
			return nil, err
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		for _, pageID := range pageIDs {
			if _, err := state.requireTab(pageID); err != nil {
				return nil, err
			}
		}
		deletedSet := make(map[string]struct{}, len(pageIDs))
		for _, pageID := range pageIDs {
			deletedSet[pageID] = struct{}{}
		}
		emptyGroupIDs := state.emptyGroupsAfter(nil, deletedSet)
		allDeleted := uniqueNonEmptyStrings(append(pageIDs, emptyGroupIDs...))
		if err := saveWebFuzzerState(ctx, s, state, nil, allDeleted); err != nil {
			return nil, err
		}
		yakit.BroadcastWebFuzzerTabChanged(yakit.WebFuzzerTabPushActionDelete, false, nil, allDeleted)
		return NewCommonCallToolResult(map[string]any{
			"status":          "ok",
			"persisted":       true,
			"uiSync":          "pending",
			"closedTabIds":    pageIDs,
			"deletedGroupIds": emptyGroupIDs,
		})
	}
}

func createWebFuzzerGroup(
	ctx context.Context,
	s *MCPServer,
	state *webFuzzerState,
	groupID, groupName, color string,
	expand bool,
	tabIDs []string,
	openFlag bool,
) (*mcp.CallToolResult, error) {
	if groupName == "" {
		return nil, utils.Error("groupName is required for create")
	}
	if len(tabIDs) == 0 {
		return nil, utils.Error("tabIds is required and must not be empty for create")
	}
	if requestedGroupID := strings.TrimSpace(groupID); requestedGroupID != "" {
		if _, found, resolveErr := state.resolveGroup(ctx, s, requestedGroupID); resolveErr != nil {
			return nil, resolveErr
		} else if found {
			return nil, utils.Errorf("web fuzzer group id %q already exists", requestedGroupID)
		}
	}
	for _, tabID := range tabIDs {
		if _, err := state.requireTab(tabID); err != nil {
			return nil, err
		}
	}
	groupConfig, err := yakit.BuildWebFuzzerGroupConfig(groupName, func(opts *yakit.WebFuzzerGroupBuildOptions) {
		opts.GroupID = groupID
		opts.Color = color
		opts.SortField = state.nextTopLevelSort()
		opts.Expand = expand
	})
	if err != nil {
		return nil, err
	}
	groupID = groupConfig.GetPageId()
	if _, exists := state.ByID[groupID]; exists {
		return nil, utils.Errorf("web fuzzer group id %q already exists", groupID)
	}

	changed := []*ypb.FuzzerConfig{groupConfig}
	membership := make(map[string]string, len(tabIDs))
	for index, tabID := range tabIDs {
		record, _ := state.requireTab(tabID)
		updated, mutateErr := setWebFuzzerMembership(record.Config, groupID, int64(index+1))
		if mutateErr != nil {
			return nil, mutateErr
		}
		changed = append(changed, updated)
		membership[tabID] = groupID
	}
	emptyGroupIDs := state.emptyGroupsAfter(membership, nil)
	if err := saveWebFuzzerState(ctx, s, state, changed, emptyGroupIDs); err != nil {
		return nil, err
	}
	broadcastWebFuzzerGroupMutation(openFlag, changed, emptyGroupIDs)
	result := webFuzzerMutationResult("group-created", openFlag, changed, emptyGroupIDs)
	result["groupId"] = groupID
	result["groupName"] = groupName
	result["tabIds"] = tabIDs
	return NewCommonCallToolResult(result)
}

func updateWebFuzzerGroup(
	ctx context.Context,
	s *MCPServer,
	state *webFuzzerState,
	groupID, groupName, color string,
	expand bool,
	tabIDs []string,
	arguments map[string]any,
	openFlag bool,
) (*mcp.CallToolResult, error) {
	groupID = strings.TrimSpace(groupID)
	group, err := state.requireGroup(groupID)
	if err != nil {
		return nil, err
	}
	if _, exists := arguments["groupName"]; exists {
		groupName, err = yakit.NormalizeWebFuzzerGroupName(groupName)
		if err != nil {
			return nil, err
		}
	}
	if _, exists := arguments["color"]; exists {
		color, err = yakit.NormalizeWebFuzzerGroupColor(color)
		if err != nil {
			return nil, err
		}
	}
	for _, tabID := range tabIDs {
		if _, err := state.requireTab(tabID); err != nil {
			return nil, err
		}
	}

	changedByID := make(map[string]*ypb.FuzzerConfig)
	groupUpdated, err := mutateWebFuzzerConfig(group.Config, func(root map[string]any) error {
		if _, exists := arguments["groupName"]; exists {
			if groupName == "" {
				return utils.Error("groupName must not be empty")
			}
			root["verbose"] = groupName
		}
		if _, exists := arguments["color"]; exists {
			root["color"] = color
		}
		if _, exists := arguments["expand"]; exists {
			root["expand"] = expand
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	changedByID[groupID] = groupUpdated

	currentMembers := state.tabsInGroup(groupID)
	requestedSet := make(map[string]struct{}, len(tabIDs))
	for _, tabID := range tabIDs {
		requestedSet[tabID] = struct{}{}
	}
	membership := make(map[string]string)
	nextTopSort := state.nextTopLevelSort()
	if tabIDs != nil {
		for _, member := range currentMembers {
			tabID := member.Config.GetPageId()
			if _, keep := requestedSet[tabID]; keep {
				continue
			}
			updated, mutateErr := setWebFuzzerMembership(member.Config, "0", nextTopSort)
			if mutateErr != nil {
				return nil, mutateErr
			}
			nextTopSort++
			changedByID[tabID] = updated
			membership[tabID] = "0"
		}
		for index, tabID := range tabIDs {
			record, _ := state.requireTab(tabID)
			updated, mutateErr := setWebFuzzerMembership(record.Config, groupID, int64(index+1))
			if mutateErr != nil {
				return nil, mutateErr
			}
			changedByID[tabID] = updated
			membership[tabID] = groupID
		}
	}

	emptyGroupIDs := state.emptyGroupsAfter(membership, nil)
	for _, id := range emptyGroupIDs {
		delete(changedByID, id)
	}
	changed := sortedWebFuzzerConfigValues(changedByID)
	if err := saveWebFuzzerState(ctx, s, state, changed, emptyGroupIDs); err != nil {
		return nil, err
	}
	broadcastWebFuzzerGroupMutation(openFlag, changed, emptyGroupIDs)
	operation := "group-updated"
	if tabIDs != nil {
		operation = "group-tabs-set"
	}
	result := webFuzzerMutationResult(operation, openFlag, changed, emptyGroupIDs)
	if tabIDs != nil {
		result["tabIds"] = tabIDs
	}
	result["groupId"] = groupID
	return NewCommonCallToolResult(result)
}

func deleteWebFuzzerGroup(
	ctx context.Context,
	s *MCPServer,
	state *webFuzzerState,
	groupID string,
	deleteTabs, openFlag bool,
) (*mcp.CallToolResult, error) {
	groupID = strings.TrimSpace(groupID)
	if _, err := state.requireGroup(groupID); err != nil {
		return nil, err
	}
	members := state.tabsInGroup(groupID)
	deletedIDs := []string{groupID}
	changed := make([]*ypb.FuzzerConfig, 0, len(members))
	if deleteTabs {
		for _, member := range members {
			deletedIDs = append(deletedIDs, member.Config.GetPageId())
		}
	} else {
		nextTopSort := state.nextTopLevelSort()
		for _, member := range members {
			updated, err := setWebFuzzerMembership(member.Config, "0", nextTopSort)
			if err != nil {
				return nil, err
			}
			nextTopSort++
			changed = append(changed, updated)
		}
	}
	if err := saveWebFuzzerState(ctx, s, state, changed, deletedIDs); err != nil {
		return nil, err
	}
	if len(changed) > 0 {
		yakit.BroadcastWebFuzzerTabChanged(yakit.WebFuzzerTabPushActionUpdate, openFlag, changed, nil)
	}
	yakit.BroadcastWebFuzzerTabChanged(yakit.WebFuzzerTabPushActionDelete, false, nil, deletedIDs)
	result := webFuzzerMutationResult("group-deleted", openFlag, changed, deletedIDs)
	result["groupId"] = groupID
	result["ungroupedTabIds"] = webFuzzerConfigIDs(changed)
	return NewCommonCallToolResult(result)
}

func loadWebFuzzerState(ctx context.Context, s *MCPServer) (*webFuzzerState, error) {
	var configs []*ypb.FuzzerConfig
	state := &webFuzzerState{ByID: make(map[string]*webFuzzerStoredItem)}
	liveCache, err := s.grpcClient.GetProjectKey(ctx, &ypb.GetKeyRequest{Key: yakit.WebFuzzerCacheProjectKey})
	if err != nil {
		return nil, utils.Wrap(err, "failed to query live web fuzzer cache")
	}
	rawCache := strings.TrimSpace(liveCache.GetValue())
	if rawCache == "" {
		rawCache = "[]"
	}
	rawCache, _, err = yakit.NormalizeWebFuzzerLiveCache(rawCache)
	if err != nil {
		return nil, err
	}
	configs, err = webFuzzerConfigsFromLiveCache(rawCache)
	if err != nil {
		return nil, err
	}

	indexByID := make(map[string]int, len(configs))
	for _, config := range configs {
		record := &webFuzzerStoredItem{Config: config}
		item, parseErr := yakit.ParseWebFuzzerConfig(config)
		record.Item = item
		record.ParseErr = parseErr
		record.IsGroup = config.GetType() == yakit.WebFuzzerConfigTypePageGroup
		// The cache is normalized above; keep the ordered list and ID index
		// consistent when materializing the workspace.
		if index, exists := indexByID[config.GetPageId()]; exists {
			state.Items[index] = record
		} else {
			indexByID[config.GetPageId()] = len(state.Items)
			state.Items = append(state.Items, record)
		}
		state.ByID[config.GetPageId()] = record
	}
	for _, record := range state.Items {
		if record.ParseErr == nil {
			continue
		}
		state.Errors = append(state.Errors, map[string]any{
			"pageId": record.Config.GetPageId(),
			"type":   record.Config.GetType(),
			"error":  record.ParseErr.Error(),
		})
	}
	return state, nil
}

func webFuzzerConfigsFromLiveCache(rawCache string) ([]*ypb.FuzzerConfig, error) {
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(rawCache), &items); err != nil {
		return nil, utils.Wrap(err, "unmarshal live web fuzzer cache failed")
	}
	configs := make([]*ypb.FuzzerConfig, 0, len(items))
	for index, raw := range items {
		var identity struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &identity); err != nil {
			return nil, utils.Wrapf(err, "unmarshal live web fuzzer cache item %d failed", index)
		}
		identity.ID = strings.TrimSpace(identity.ID)
		if identity.ID == "" {
			return nil, utils.Errorf("live web fuzzer cache item %d has no id", index)
		}
		configType := yakit.WebFuzzerConfigTypeForID(identity.ID)
		configs = append(configs, &ypb.FuzzerConfig{
			PageId: identity.ID,
			Type:   configType,
			Config: string(raw),
		})
	}
	return configs, nil
}

func (state *webFuzzerState) requireTab(pageID string) (*webFuzzerStoredItem, error) {
	record, err := state.require(pageID)
	if err != nil {
		return nil, err
	}
	if record.IsGroup {
		return nil, utils.Errorf("web fuzzer page id %q is a group; use the group tools", pageID)
	}
	return record, nil
}

func (state *webFuzzerState) requireGroup(groupID string) (*webFuzzerStoredItem, error) {
	record, err := state.require(strings.TrimSpace(groupID))
	if err != nil {
		return nil, err
	}
	if !record.IsGroup {
		return nil, utils.Errorf("web fuzzer page id %q is not a group", groupID)
	}
	return record, nil
}

// resolveGroup checks saved IDs only to reject creation collisions. Saved
// records are not evidence that a group is open, and never rejoin the workspace.
func (state *webFuzzerState) resolveGroup(ctx context.Context, s *MCPServer, groupID string) (*webFuzzerStoredItem, bool, error) {
	if record, ok := state.ByID[groupID]; ok {
		return record, true, nil
	}
	response, err := s.grpcClient.QueryFuzzerConfig(ctx, &ypb.QueryFuzzerConfigRequest{PageId: []string{groupID}, Pagination: &ypb.Paging{Limit: -1}})
	if err != nil {
		return nil, false, err
	}
	return nil, len(response.Data) > 0, nil
}

func (state *webFuzzerState) require(pageID string) (*webFuzzerStoredItem, error) {
	pageID = strings.TrimSpace(pageID)
	if pageID == "" {
		return nil, utils.Error("tabId or groupId is required")
	}
	record, exists := state.ByID[pageID]
	if !exists {
		return nil, utils.Errorf("web fuzzer item %q does not exist; call list_web_fuzzer_tabs/list_web_fuzzer_groups first", pageID)
	}
	if record.ParseErr != nil {
		return nil, utils.Wrapf(record.ParseErr, "web fuzzer item %q is invalid", pageID)
	}
	return record, nil
}

func (state *webFuzzerState) nextTopLevelSort() int64 {
	var maximum int64
	for _, record := range state.Items {
		if record.ParseErr == nil && record.Item.GroupID == "0" && record.Item.SortField > maximum {
			maximum = record.Item.SortField
		}
	}
	return maximum + 1
}

func (state *webFuzzerState) nextGroupSort(groupID string) int64 {
	var maximum int64
	for _, record := range state.Items {
		if record.ParseErr == nil && !record.IsGroup && record.Item.GroupID == groupID && record.Item.SortField > maximum {
			maximum = record.Item.SortField
		}
	}
	return maximum + 1
}

func (state *webFuzzerState) tabsInGroup(groupID string) []*webFuzzerStoredItem {
	if state.tabsByGroup == nil {
		state.tabsByGroup = make(map[string][]*webFuzzerStoredItem)
		for _, record := range state.Items {
			if record.ParseErr == nil && !record.IsGroup {
				state.tabsByGroup[record.Item.GroupID] = append(state.tabsByGroup[record.Item.GroupID], record)
			}
		}
		for _, members := range state.tabsByGroup {
			sort.SliceStable(members, func(i, j int) bool { return members[i].Item.SortField < members[j].Item.SortField })
		}
	}
	return state.tabsByGroup[groupID]
}

// emptyGroupsAfter returns groups that have no members after applying the
// supplied page membership overrides and page deletions.
func (state *webFuzzerState) emptyGroupsAfter(membership map[string]string, deleted map[string]struct{}) []string {
	counts := make(map[string]int)
	candidates := make(map[string]struct{})
	for _, record := range state.Items {
		if record.ParseErr != nil || record.IsGroup {
			continue
		}
		pageID := record.Config.GetPageId()
		originalGroupID := record.Item.GroupID
		if _, isDeleted := deleted[pageID]; isDeleted {
			if originalGroupID != "0" {
				candidates[originalGroupID] = struct{}{}
			}
			continue
		}
		groupID := originalGroupID
		if changedGroupID, changed := membership[pageID]; changed {
			groupID = changedGroupID
			if originalGroupID != "0" && originalGroupID != changedGroupID {
				candidates[originalGroupID] = struct{}{}
			}
		}
		if groupID != "0" {
			counts[groupID]++
		}
	}
	var result []string
	for _, record := range state.Items {
		_, affected := candidates[record.Config.GetPageId()]
		if record.ParseErr == nil && record.IsGroup && affected && counts[record.Config.GetPageId()] == 0 {
			result = append(result, record.Config.GetPageId())
		}
	}
	sort.Strings(result)
	return result
}

func (state *webFuzzerState) groupColorOverview() map[string]any {
	palette := yakit.WebFuzzerGroupColors()
	groupsByColor := make(map[string][]map[string]any)
	for _, record := range state.Items {
		if record.ParseErr != nil || !record.IsGroup {
			continue
		}
		color := strings.TrimSpace(record.Item.Color)
		if normalized, normalizeErr := yakit.NormalizeWebFuzzerGroupColor(color); normalizeErr == nil {
			color = normalized
		}
		groupsByColor[color] = append(groupsByColor[color], map[string]any{
			"groupId":   record.Config.GetPageId(),
			"groupName": record.Item.Verbose,
		})
	}

	usedColors := make([]string, 0, len(palette))
	availableColors := make([]string, 0, len(palette))
	usage := make([]map[string]any, 0, len(groupsByColor))
	recommendedColor := ""
	leastUsedColor := ""
	leastUsedCount := len(state.Items) + 1
	for _, color := range palette {
		groups := groupsByColor[color]
		if len(groups) == 0 {
			availableColors = append(availableColors, color)
			if recommendedColor == "" {
				recommendedColor = color
			}
			continue
		}
		usedColors = append(usedColors, color)
		usage = append(usage, map[string]any{
			"color":  color,
			"count":  len(groups),
			"groups": groups,
		})
		if len(groups) < leastUsedCount {
			leastUsedColor = color
			leastUsedCount = len(groups)
		}
		delete(groupsByColor, color)
	}
	if recommendedColor == "" {
		recommendedColor = leastUsedColor
	}
	customColors := make([]string, 0, len(groupsByColor))
	for color := range groupsByColor {
		customColors = append(customColors, color)
	}
	sort.Strings(customColors)
	for _, color := range customColors {
		groups := groupsByColor[color]
		usedColors = append(usedColors, color)
		usage = append(usage, map[string]any{
			"color":  color,
			"count":  len(groups),
			"groups": groups,
		})
	}

	return map[string]any{
		"groupColorPalette":             palette,
		"customGroupColorFormat":        "#RRGGBB",
		"customGroupColorSupported":     true,
		"groupColorUsage":               usage,
		"usedGroupColors":               usedColors,
		"availableGroupColors":          availableColors,
		"recommendedGroupColor":         recommendedColor,
		"presetColorCollisionAvoidable": len(availableColors) > 0,
		"colorCollisionAvoidable":       true,
	}
}

func webFuzzerRecordSummary(record *webFuzzerStoredItem, includeRequest bool) map[string]any {
	result := map[string]any{"name": record.Item.Verbose, "sort": record.Item.SortField}
	if record.IsGroup {
		result["kind"] = "group"
		result["groupId"] = record.Config.PageId
		result["expand"] = record.Item.Expand
		color := strings.TrimSpace(record.Item.Color)
		if normalized, normalizeErr := yakit.NormalizeWebFuzzerGroupColor(color); normalizeErr == nil {
			color = normalized
		}
		result["color"] = color
		return result
	}
	result["kind"] = "tab"
	result["tabId"] = record.Config.PageId
	result["groupId"] = record.Item.GroupID
	if record.Item.PageParams == nil {
		return result
	}
	requestLine := record.Item.PageParams.Request
	if index := strings.IndexAny(requestLine, "\r\n"); index >= 0 {
		requestLine = requestLine[:index]
	}
	result["requestLine"] = requestLine
	result["isHttps"] = record.Item.PageParams.IsHttps
	if includeRequest {
		result["request"] = record.Item.PageParams.Request
		result["actualAddr"] = record.Item.PageParams.ActualHost
		result["proxy"] = record.Item.PageParams.Proxy
		result["concurrent"] = record.Item.PageParams.Concurrent
		result["minDelaySeconds"] = record.Item.PageParams.MinDelaySeconds
		result["maxDelaySeconds"] = record.Item.PageParams.MaxDelaySeconds
		result["hotPatchCode"] = record.Item.PageParams.HotPatchCode
	}
	return result
}

func mutateWebFuzzerConfig(config *ypb.FuzzerConfig, mutate func(map[string]any) error) (*ypb.FuzzerConfig, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(config.GetConfig()), &root); err != nil {
		return nil, utils.Wrap(err, "unmarshal web fuzzer config failed")
	}
	if err := mutate(root); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(root)
	if err != nil {
		return nil, utils.Wrap(err, "marshal web fuzzer config failed")
	}
	updated := &ypb.FuzzerConfig{PageId: config.GetPageId(), Type: config.GetType(), Config: string(raw)}
	if _, err := yakit.ParseWebFuzzerConfig(updated); err != nil {
		return nil, err
	}
	return updated, nil
}

func setWebFuzzerMembership(config *ypb.FuzzerConfig, groupID string, sortField int64) (*ypb.FuzzerConfig, error) {
	return mutateWebFuzzerConfig(config, func(root map[string]any) error {
		root["groupId"] = groupID
		root["sortFieId"] = sortField
		if params, ok := root["pageParams"].(map[string]any); ok {
			params["groupId"] = groupID
		}
		return nil
	})
}

func ensureWebFuzzerPageParams(root map[string]any) map[string]any {
	if params, ok := root["pageParams"].(map[string]any); ok {
		return params
	}
	params := make(map[string]any)
	root["pageParams"] = params
	return params
}

func saveWebFuzzerState(
	ctx context.Context,
	s *MCPServer,
	state *webFuzzerState,
	changed []*ypb.FuzzerConfig,
	deletedIDs []string,
) error {
	if state == nil {
		return utils.Error("web fuzzer state is required")
	}
	deleted := make(map[string]struct{})
	for _, pageID := range uniqueNonEmptyStrings(deletedIDs) {
		deleted[pageID] = struct{}{}
	}
	changedByID := make(map[string]*ypb.FuzzerConfig)
	for _, config := range changed {
		if config != nil && config.GetPageId() != "" {
			changedByID[config.GetPageId()] = config
		}
	}

	ordered := make([]*ypb.FuzzerConfig, 0, len(state.Items)+len(changedByID))
	seen := make(map[string]struct{})
	for _, record := range state.Items {
		pageID := record.Config.GetPageId()
		if _, removed := deleted[pageID]; removed {
			continue
		}
		if _, duplicate := seen[pageID]; duplicate {
			continue
		}
		seen[pageID] = struct{}{}
		if updated, exists := changedByID[pageID]; exists {
			ordered = append(ordered, updated)
			delete(changedByID, pageID)
		} else {
			ordered = append(ordered, record.Config)
		}
	}
	for _, config := range changed {
		if config == nil {
			continue
		}
		if _, exists := changedByID[config.GetPageId()]; !exists {
			continue
		}
		ordered = append(ordered, config)
		delete(changedByID, config.GetPageId())
	}

	cacheItems := make([]json.RawMessage, 0, len(ordered))
	for _, config := range ordered {
		if !json.Valid([]byte(config.GetConfig())) {
			return utils.Errorf("web fuzzer config %q contains invalid JSON", config.GetPageId())
		}
		cacheItems = append(cacheItems, json.RawMessage(config.GetConfig()))
	}
	rawCache, err := json.Marshal(cacheItems)
	if err != nil {
		return utils.Wrap(err, "marshal live web fuzzer cache failed")
	}
	// Closed configurations are not workspace members. Reject their IDs
	// before saving a newly created tab or group, rather than overwriting them.
	newIDs := []string{}
	for _, config := range changed {
		if config != nil && state.ByID[config.PageId] == nil {
			newIDs = append(newIDs, config.PageId)
		}
	}
	if len(newIDs) > 0 {
		existing, err := s.grpcClient.QueryFuzzerConfig(ctx, &ypb.QueryFuzzerConfigRequest{
			PageId: newIDs, Pagination: &ypb.Paging{Limit: -1},
		})
		if err != nil {
			return err
		}
		if len(existing.GetData()) > 0 {
			return utils.Errorf("web fuzzer id %q already exists in saved configurations; create with a new ID", existing.Data[0].PageId)
		}
	}
	// Use the existing RPCs. This workflow assumes manual editing and MCP
	// automation do not modify the workspace at the same time.
	if len(changed) > 0 {
		if _, err := s.grpcClient.SaveFuzzerConfig(ctx, &ypb.SaveFuzzerConfigRequest{Data: changed}); err != nil {
			return utils.Wrap(err, "failed to save web fuzzer configs")
		}
	}
	if len(deletedIDs) > 0 {
		if _, err := s.grpcClient.DeleteFuzzerConfig(ctx, &ypb.DeleteFuzzerConfigRequest{PageId: deletedIDs}); err != nil {
			return utils.Wrap(err, "failed to delete web fuzzer configs")
		}
	}
	if _, err := s.grpcClient.SetProjectKey(ctx, &ypb.SetKeyRequest{
		Key: yakit.WebFuzzerCacheProjectKey, Value: string(rawCache),
	}); err != nil {
		return utils.Wrap(err, "failed to save web fuzzer cache")
	}
	return nil
}

func broadcastWebFuzzerGroupMutation(openFlag bool, changed []*ypb.FuzzerConfig, deletedGroupIDs []string) {
	if len(changed) > 0 {
		yakit.BroadcastWebFuzzerTabChanged(yakit.WebFuzzerTabPushActionUpdate, openFlag, changed, nil)
	}
	if len(deletedGroupIDs) > 0 {
		yakit.BroadcastWebFuzzerTabChanged(yakit.WebFuzzerTabPushActionDelete, false, nil, deletedGroupIDs)
	}
}

func webFuzzerMutationResult(operation string, openFlag bool, changed []*ypb.FuzzerConfig, deletedIDs []string) map[string]any {
	changedTabs, changedGroups, closedTabs, deletedGroups := []string{}, []string{}, []string{}, []string{}
	for _, config := range changed {
		if config.Type == yakit.WebFuzzerConfigTypePageGroup {
			changedGroups = append(changedGroups, config.PageId)
		} else {
			changedTabs = append(changedTabs, config.PageId)
		}
	}
	for _, id := range uniqueNonEmptyStrings(deletedIDs) {
		if yakit.WebFuzzerConfigTypeForID(id) == yakit.WebFuzzerConfigTypePageGroup {
			deletedGroups = append(deletedGroups, id)
		} else {
			closedTabs = append(closedTabs, id)
		}
	}
	return map[string]any{
		"status":          "ok",
		"persisted":       true,
		"uiSync":          "pending",
		"operation":       operation,
		"openFlag":        openFlag,
		"changedTabIds":   changedTabs,
		"changedGroupIds": changedGroups,
		"closedTabIds":    closedTabs,
		"deletedGroupIds": deletedGroups,
	}
}

func webFuzzerConfigIDs(configs []*ypb.FuzzerConfig) []string {
	result := make([]string, 0, len(configs))
	for _, config := range configs {
		if config != nil && config.GetPageId() != "" {
			result = append(result, config.GetPageId())
		}
	}
	return result
}

func webFuzzerRecordIDs(records []*webFuzzerStoredItem) []string {
	result := make([]string, 0, len(records))
	for _, record := range records {
		result = append(result, record.Config.GetPageId())
	}
	return result
}

func sortedWebFuzzerConfigValues(configs map[string]*ypb.FuzzerConfig) []*ypb.FuzzerConfig {
	keys := make([]string, 0, len(configs))
	for key := range configs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]*ypb.FuzzerConfig, 0, len(keys))
	for _, key := range keys {
		result = append(result, configs[key])
	}
	return result
}

func splitWebFuzzerProxy(proxy string) []string {
	parts := strings.Split(proxy, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			result = append(result, part)
		}
	}
	return result
}

func uniqueNonEmptyStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func boolArgumentDefault(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func numericMapValue(value map[string]any, key string) int64 {
	switch number := value[key].(type) {
	case int64:
		return number
	case int:
		return int64(number)
	case float64:
		return int64(number)
	default:
		return 0
	}
}
