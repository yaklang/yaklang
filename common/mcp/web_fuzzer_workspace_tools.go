package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func handleReadWebFuzzerWorkspace(name string) ToolHandlerWrapperFunc {
	return func(s *MCPServer) server.ToolHandlerFunc {
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if err := s.ensureLocalClient(); err != nil {
				return nil, err
			}
			var args struct {
				TabID, GroupID, Scope, NameContains, Cursor string
				Limit, Depth                                int
				IncludeRequest                              *bool
				TabIDs, GroupIDs                            []string
			}
			if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
				return nil, err
			}
			args.GroupID = strings.TrimSpace(args.GroupID)
			state, err := loadWebFuzzerState(ctx, s)
			if err != nil {
				return nil, err
			}
			result := map[string]any{"source": "live-cache", "invalidItems": state.Errors, "workspaceRevision": state.snapshot.Revision, "changedBy": state.snapshot.ChangedBy}
			if name == "list_web_fuzzer_groups" || name == "get_web_fuzzer_workspace" {
				result["colorOverview"] = state.groupColorOverview()
			}
			if name == "get_web_fuzzer_tab" || name == "get_web_fuzzer_group" {
				var record *webFuzzerStoredItem
				if name == "get_web_fuzzer_tab" {
					record, err = state.requireTab(args.TabID)
				} else {
					record, err = state.requireGroup(args.GroupID)
				}
				if err != nil {
					return nil, err
				}
				node := webFuzzerRecordSummary(record, boolArgumentDefault(args.IncludeRequest, true))
				if record.IsGroup {
					node["tabCount"] = len(state.tabsInGroup(record.Config.PageId))
				}
				result["node"] = node
				return NewCommonCallToolResult(result)
			}
			if name == "get_web_fuzzer_workspace" {
				if args.Depth == 0 {
					args.Depth = 2
				}
				if args.Depth != 1 && args.Depth != 2 {
					return nil, utils.Error("depth must be 1 or 2; nested groups are unsupported")
				}
				if len(state.Items) > 1000 {
					return nil, utils.Error("workspace exceeds 1000 nodes; use paginated list_web_fuzzer_groups/list_web_fuzzer_tabs")
				}
				nodes := []map[string]any{}
				for _, item := range state.Items {
					if item.ParseErr != nil || item.Item.GroupID != "0" {
						continue
					}
					node := webFuzzerRecordSummary(item, false)
					if item.IsGroup {
						members := state.tabsInGroup(item.Config.PageId)
						node["tabCount"] = len(members)
						if args.Depth == 2 {
							children := []map[string]any{}
							for _, tab := range members {
								children = append(children, webFuzzerRecordSummary(tab, false))
							}
							node["tabs"] = children
						}
					}
					nodes = append(nodes, node)
				}
				sort.SliceStable(nodes, func(i, j int) bool { return numericMapValue(nodes[i], "sort") < numericMapValue(nodes[j], "sort") })
				result["nodes"] = nodes
				return NewCommonCallToolResult(result)
			}
			kind := "group"
			if name == "list_web_fuzzer_tabs" {
				kind = "tab"
				if args.Scope == "" {
					args.Scope = "all"
				}
				switch args.Scope {
				case "all", "ungrouped":
					if args.GroupID != "" {
						return nil, utils.Error("groupId requires scope=group")
					}
					if args.Scope == "ungrouped" {
						args.GroupID = "0"
					}
				case "group":
					if _, err := state.requireGroup(args.GroupID); err != nil {
						return nil, err
					}
				default:
					return nil, utils.Error("scope must be all, ungrouped, or group")
				}
			}
			if args.Limit == 0 {
				args.Limit = 100
			}
			if args.Limit < 1 || args.Limit > 500 {
				return nil, utils.Error("limit must be between 1 and 500")
			}
			var cursor struct {
				Filter string
				Offset int
			}
			ids := args.GroupIDs
			if kind == "tab" {
				ids = args.TabIDs
			}
			ids = uniqueNonEmptyStrings(ids)
			sort.Strings(ids)
			args.NameContains = strings.ToLower(strings.TrimSpace(args.NameContains))
			filterBytes, _ := json.Marshal([]any{name, args.GroupID, args.NameContains, ids, boolArgumentDefault(args.IncludeRequest, false)})
			filter := string(filterBytes)
			if args.Cursor != "" {
				data, err := base64.RawURLEncoding.DecodeString(args.Cursor)
				if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.Offset < 0 || cursor.Filter != filter {
					return nil, utils.Error("invalid cursor or changed filters")
				}
			}
			idSet := make(map[string]bool, len(ids))
			for _, id := range ids {
				idSet[id] = true
			}
			nodes := []map[string]any{}
			for _, item := range state.Items {
				if item.ParseErr != nil || item.IsGroup != (kind == "group") {
					continue
				}
				if len(idSet) > 0 && !idSet[item.Config.PageId] {
					continue
				}
				if args.NameContains != "" && !strings.Contains(strings.ToLower(item.Item.Verbose), args.NameContains) {
					continue
				}
				if kind == "tab" && args.GroupID != "" && item.Item.GroupID != args.GroupID {
					continue
				}
				node := webFuzzerRecordSummary(item, boolArgumentDefault(args.IncludeRequest, false))
				if item.IsGroup {
					node["tabCount"] = len(state.tabsInGroup(item.Config.PageId))
				}
				nodes = append(nodes, node)
			}
			positions := make(map[string]int, len(state.Items))
			for index, item := range state.Items {
				positions[item.Config.PageId] = index
			}
			parent := func(node map[string]any) *webFuzzerStoredItem {
				tab := state.ByID[node["tabId"].(string)]
				if group := state.ByID[tab.Item.GroupID]; group != nil && group.IsGroup && group.ParseErr == nil {
					return group
				}
				return tab
			}
			// Preserve root display order, with each group's members kept together.
			sort.SliceStable(nodes, func(i, j int) bool {
				if kind == "tab" {
					left, right := parent(nodes[i]), parent(nodes[j])
					if left.Item.SortField != right.Item.SortField {
						return left.Item.SortField < right.Item.SortField
					}
					if left.Config.PageId != right.Config.PageId {
						return positions[left.Config.PageId] < positions[right.Config.PageId]
					}
				}
				return numericMapValue(nodes[i], "sort") < numericMapValue(nodes[j], "sort")
			})
			if cursor.Offset > len(nodes) {
				return nil, utils.Error("invalid cursor offset")
			}
			end := min(cursor.Offset+args.Limit, len(nodes))
			result["items"], result["total"] = nodes[cursor.Offset:end], len(nodes)
			if end < len(nodes) {
				cursor.Filter, cursor.Offset = filter, end
				data, _ := json.Marshal(cursor)
				result["nextCursor"] = base64.RawURLEncoding.EncodeToString(data)
			}
			return NewCommonCallToolResult(result)
		}
	}
}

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
