package mcp

import (
	"context"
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

func handleUpdateWebFuzzerGroup(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			GroupID, GroupName, Color string
			Expand                    bool
			OpenFlag                  *bool
		}
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		return updateWebFuzzerGroup(ctx, s, state, args.GroupID, args.GroupName, args.Color, args.Expand, nil, req.Params.Arguments, boolArgumentDefault(args.OpenFlag, false))
	}
}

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
		return updateWebFuzzerGroup(ctx, s, state, args.GroupID, "", "", false, ids, req.Params.Arguments, boolArgumentDefault(args.OpenFlag, false))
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
