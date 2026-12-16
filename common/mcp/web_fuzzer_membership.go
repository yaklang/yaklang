package mcp

import (
	"context"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func handleSetWebFuzzerGroupTabs(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			GroupID  string
			TabIDs   []string
			OpenFlag *bool
		}
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		ids, err := validateWebFuzzerTabIDs(args.TabIDs)
		if err != nil {
			return nil, err
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		return updateWebFuzzerGroup(ctx, s, state, webFuzzerGroupUpdateInput{GroupID: args.GroupID, OpenFlag: args.OpenFlag}, ids, req.Params.Arguments)
	}
}

// Reject malformed member lists rather than silently dropping IDs or changing order.
func validateWebFuzzerTabIDs(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, utils.Error("tabIds is required and must not be empty")
	}
	result := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return nil, utils.Error("tabIds must contain unique, non-empty IDs")
		}
		seen[id] = true
		result = append(result, id)
	}
	return result, nil
}

func handleMoveWebFuzzerTabs(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			TabIDs        []string
			TargetGroupID string
			OpenFlag      *bool
		}
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		var err error
		args.TabIDs, err = validateWebFuzzerTabIDs(args.TabIDs)
		if err != nil {
			return nil, err
		}
		args.TargetGroupID = strings.TrimSpace(args.TargetGroupID)
		if len(args.TabIDs) == 0 || args.TargetGroupID == "" {
			return nil, utils.Error("non-empty tabIds and targetGroupId are required; use 0 for the root")
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		if args.TargetGroupID != "0" {
			if _, err := state.requireGroup(args.TargetGroupID); err != nil {
				return nil, err
			}
		}
		position := state.nextTopLevelSort()
		if args.TargetGroupID != "0" {
			position = state.nextGroupSort(args.TargetGroupID)
		}
		changed := []*ypb.FuzzerConfig{}
		membership := map[string]string{}
		for _, id := range args.TabIDs {
			tab, err := state.requireTab(id)
			if err != nil {
				return nil, err
			}
			if tab.Item.GroupID == args.TargetGroupID {
				continue
			}
			next, err := setWebFuzzerMembership(tab.Config, args.TargetGroupID, position)
			if err != nil {
				return nil, err
			}
			changed = append(changed, next)
			membership[id] = args.TargetGroupID
			position++
		}
		deleted := state.emptyGroupsAfter(membership, nil)
		if err := saveWebFuzzerState(ctx, s, state, changed, deleted); err != nil {
			return nil, err
		}
		result := webFuzzerMutationResult("tabs-moved", boolArgumentDefault(args.OpenFlag, false), changed, deleted)
		result["targetGroupId"], result["deletedGroupIds"] = args.TargetGroupID, deleted
		return state.mutationResult(result)
	}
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

// A nil list is a metadata-only edit. An explicit list also determines the new tab order.
func (state *webFuzzerState) replaceGroupMembers(groupID string, tabIDs []string, changedByID map[string]*ypb.FuzzerConfig) (map[string]string, error) {
	if tabIDs == nil {
		return nil, nil
	}
	currentMembers := state.tabsInGroup(groupID)
	requestedSet := make(map[string]*ypb.FuzzerConfig, len(tabIDs))
	for _, tabID := range tabIDs {
		tab, err := state.requireTab(tabID)
		if err != nil {
			return nil, err
		}
		requestedSet[tabID] = tab.Config
	}
	membership := make(map[string]string)
	nextTopSort := state.nextTopLevelSort()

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
		updated, mutateErr := setWebFuzzerMembership(requestedSet[tabID], groupID, int64(index+1))
		if mutateErr != nil {
			return nil, mutateErr
		}
		changedByID[tabID] = updated
		membership[tabID] = groupID
	}
	return membership, nil
}
