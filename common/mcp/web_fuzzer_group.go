package mcp

import (
	"context"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func handleCreateWebFuzzerGroup(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			GroupID, GroupName, Color string
			TabIDs                    []string
			InitialTabs               []webFuzzerTabCreateInput
			Expand, OpenFlag          *bool
		}
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		_, hasTabs := req.Params.Arguments["tabIds"]
		_, hasInitial := req.Params.Arguments["initialTabs"]
		if hasTabs == hasInitial || (hasTabs && len(args.TabIDs) == 0) || (hasInitial && len(args.InitialTabs) == 0) {
			return nil, utils.Error("provide exactly one non-empty tabIds or initialTabs list")
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		if hasTabs {
			ids, err := validateWebFuzzerTabIDs(args.TabIDs)
			if err != nil {
				return nil, err
			}
			return createWebFuzzerGroup(ctx, s, state, strings.TrimSpace(args.GroupID), strings.TrimSpace(args.GroupName), args.Color,
				boolArgumentDefault(args.Expand, true), ids, boolArgumentDefault(args.OpenFlag, true))
		}
		group, err := yakit.BuildWebFuzzerGroupConfig(args.GroupName, func(options *yakit.WebFuzzerGroupBuildOptions) {
			options.GroupID = strings.TrimSpace(args.GroupID)
			options.Color = args.Color
			options.SortField = state.nextTopLevelSort()
			options.Expand = boolArgumentDefault(args.Expand, true)
		})
		if err != nil {
			return nil, err
		}
		if state.ByID[group.PageId] != nil {
			return nil, utils.Errorf("web fuzzer group id %q already exists", group.PageId)
		}
		return createWebFuzzerTabs(ctx, s, state, args.InitialTabs, group.PageId, group, boolArgumentDefault(args.OpenFlag, true))
	}
}

type webFuzzerGroupUpdateInput struct {
	GroupID, GroupName, Color string
	Expand                    bool
	OpenFlag                  *bool
}

func handleUpdateWebFuzzerGroup(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args webFuzzerGroupUpdateInput
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		return updateWebFuzzerGroup(ctx, s, state, args, nil, req.Params.Arguments)
	}
}

func handleDeleteWebFuzzerGroup(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			GroupID, TabDisposition string
			OpenFlag                *bool
		}
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if args.TabDisposition != "ungroup" && args.TabDisposition != "close" {
			return nil, utils.Error("tabDisposition must be ungroup or close")
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		return deleteWebFuzzerGroup(ctx, s, state, args.GroupID, args.TabDisposition == "close", boolArgumentDefault(args.OpenFlag, false))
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
	result := webFuzzerMutationResult("group-created", openFlag, changed, emptyGroupIDs)
	result["groupId"] = groupID
	result["groupName"] = groupName
	result["tabIds"] = tabIDs
	return state.mutationResult(result)
}

func updateWebFuzzerGroup(
	ctx context.Context,
	s *MCPServer,
	state *webFuzzerState,
	input webFuzzerGroupUpdateInput,
	tabIDs []string,
	arguments map[string]any,
) (*mcp.CallToolResult, error) {
	groupID := strings.TrimSpace(input.GroupID)
	groupName, color := input.GroupName, input.Color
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
	changedByID := make(map[string]*ypb.FuzzerConfig)
	membership, err := state.replaceGroupMembers(groupID, tabIDs, changedByID)
	if err != nil {
		return nil, err
	}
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
			root["expand"] = input.Expand
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	changedByID[groupID] = groupUpdated

	emptyGroupIDs := state.emptyGroupsAfter(membership, nil)
	for _, id := range emptyGroupIDs {
		delete(changedByID, id)
	}
	changed := sortedWebFuzzerConfigValues(changedByID)
	if err := saveWebFuzzerState(ctx, s, state, changed, emptyGroupIDs); err != nil {
		return nil, err
	}
	operation := "group-updated"
	if tabIDs != nil {
		operation = "group-tabs-set"
	}
	result := webFuzzerMutationResult(operation, boolArgumentDefault(input.OpenFlag, false), changed, emptyGroupIDs)
	if tabIDs != nil {
		result["tabIds"] = tabIDs
	}
	result["groupId"] = groupID
	return state.mutationResult(result)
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
	result := webFuzzerMutationResult("group-deleted", openFlag, changed, deletedIDs)
	result["groupId"] = groupID
	result["ungroupedTabIds"] = webFuzzerConfigIDs(changed)
	return state.mutationResult(result)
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
