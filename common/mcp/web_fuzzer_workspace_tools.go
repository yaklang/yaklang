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

func webFuzzerWorkspaceTools() ToolSetOption {
	return func(set *ToolSet) {
		for _, name := range []string{"get_web_fuzzer_tab", "get_web_fuzzer_group", "list_web_fuzzer_tabs", "list_web_fuzzer_groups", "get_web_fuzzer_workspace"} {
			options := []mcp.ToolOption{mcp.WithDescription("Read the persisted CURRENT Web Fuzzer workspace, not saved configurations or execution history. Query existing items before updating, deleting, moving or regrouping them so operations use current stable IDs and fit the existing organization. Results include explicit kind and stable IDs; local unsaved editor drafts may differ.")}
			switch name {
			case "get_web_fuzzer_tab":
				options = append(options, mcp.WithString("tabId", mcp.Required()), mcp.WithBool("includeRequest", mcp.Default(true)))
			case "get_web_fuzzer_group":
				options = append(options, mcp.WithString("groupId", mcp.Required()))
			case "get_web_fuzzer_workspace":
				options = append(options, mcp.WithNumber("depth", mcp.Description("1: root tabs and group summaries; 2: also include each group's tabs. Groups cannot contain groups. Requests are omitted."), mcp.Default(2), mcp.Min(1), mcp.Max(2)))
			default:
				options = append(options, mcp.WithString("nameContains"), mcp.WithNumber("limit", mcp.Default(100), mcp.Min(1), mcp.Max(500)), mcp.WithString("cursor", mcp.Description("nextCursor from the previous page; keep filters unchanged. Restart pagination after modifying the workspace.")))
				if name == "list_web_fuzzer_tabs" {
					options = append(options, mcp.WithString("scope", mcp.Enum("all", "ungrouped", "group"), mcp.Default("all")), mcp.WithString("groupId", mcp.Description("Required only for scope=group. Lists every member through pagination.")))
				}
			}
			WithTool(mcp.NewTool(name, options...), handleReadWebFuzzerWorkspace(name))(set)
		}
		WithTool(mcp.NewTool("create_web_fuzzer_group",
			mcp.WithDescription("Create a NEW non-empty group. Prefer grouped tabs to present multi-step vulnerability reproduction or exploit details for interactive review and reruns, with one clearly named tab per meaningful HTTP step. "+
				"Before creating a group, call query_web_fuzzer_tabs with kind=group to inspect current groups and usedGroupColors, then choose a short purpose-oriented name and a distinct color. "+
				"Supply either existing tabIds (moves those tabs) OR initialTabs (creates requests), never both. Example: {groupName:'Login',tabIds:['tab-id']}. "+
				"To append new requests to an EXISTING group, use create_web_fuzzer_tabs with targetGroupId. Names need not be unique; group IDs identify groups. Moving the last tab automatically removes its former group."),
			mcp.WithString("groupName", mcp.Description("Short purpose-oriented group label; prefer 2-12 characters and never use a sentence, e.g. 'Login flow'"), mcp.Required(), mcp.MaxLength(yakit.WebFuzzerGroupNameMaxLength)),
			mcp.WithString("color", mcp.Description("Recommended: inspect query_web_fuzzer_tabs usedGroupColors and availableGroupColors, then independently choose an unused preset or a distinct custom #RRGGBB color that fits the request context. Omitted uses the default"), mcp.Pattern(yakit.WebFuzzerGroupColorPattern())),
			mcp.WithStringArray("tabIds", mcp.Description("Non-empty existing tab IDs; mutually exclusive with initialTabs")),
			mcp.WithStructArray("initialTabs", []mcp.PropertyOption{mcp.Description("Non-empty new requests; mutually exclusive with tabIds")},
				mcp.WithString("request", mcp.Required()), mcp.WithBool("isHttps", mcp.Required()),
				mcp.WithString("tabName", mcp.Description("Short display name describing the HTTP step's purpose; for multi-step flows use ordered names such as '01 Login' and '02 Fetch profile'"))),
			mcp.WithBool("openFlag", mcp.Default(true)),
			func(tool *mcp.Tool) {
				tool.InputSchema.AllOf = []any{map[string]any{"oneOf": []any{
					map[string]any{"required": []string{"tabIds"}, "not": map[string]any{"required": []string{"initialTabs"}}, "properties": map[string]any{"tabIds": map[string]any{"minItems": 1}}},
					map[string]any{"required": []string{"initialTabs"}, "not": map[string]any{"required": []string{"tabIds"}}, "properties": map[string]any{"initialTabs": map[string]any{"minItems": 1}}},
				}}}
			},
		), handleCreateWebFuzzerGroup)(set)
		WithTool(mcp.NewTool("update_web_fuzzer_group",
			mcp.WithDescription("Rename or recolor an existing group. Does not change membership; use move_web_fuzzer_tabs for that."),
			mcp.WithString("groupId", mcp.Required()),
			mcp.WithString("groupName", mcp.Description("New short purpose-oriented group label; prefer 2-12 characters and never use a sentence"), mcp.MaxLength(yakit.WebFuzzerGroupNameMaxLength)),
			mcp.WithString("color", mcp.Description("Inspect query_web_fuzzer_tabs usedGroupColors and availableGroupColors before recoloring; choose an unused preset or a distinct custom #RRGGBB color that fits the request context. Omit to preserve the current color"), mcp.Pattern(yakit.WebFuzzerGroupColorPattern())),
			mcp.WithBool("expand"),
		), handleWebFuzzerGroupAlias("update"))(set)
		WithTool(mcp.NewTool("delete_web_fuzzer_group",
			mcp.WithDescription("Remove a group. tabDisposition is mandatory: ungroup keeps its tabs at the root; close closes them too. Execution history is not deleted."),
			mcp.WithString("groupId", mcp.Required()), mcp.WithString("tabDisposition", mcp.Required(), mcp.Enum("ungroup", "close")),
		), handleWebFuzzerGroupAlias("delete"))(set)
		WithTool(mcp.NewTool("move_web_fuzzer_tabs",
			mcp.WithDescription("Move EXISTING tabs without copying requests or changing IDs. targetGroupId must exist; use '0' for the root. Automatically removes source groups left empty. A missing target never creates a group."),
			mcp.WithStringArray("tabIds", mcp.Required()), mcp.WithString("targetGroupId", mcp.Required()),
		), handleMoveWebFuzzerTabs)(set)
		WithTool(mcp.NewTool("close_web_fuzzer_tabs",
			mcp.WithDescription("Close existing workspace tabs; automatically remove groups left empty. Does not delete execution history."),
			mcp.WithStringArray("tabIds", mcp.Required()),
		), func(s *MCPServer) server.ToolHandlerFunc {
			return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				req.Params.Arguments = map[string]any{"pageIds": req.Params.Arguments["tabIds"]}
				return handleDeleteWebFuzzerTabs(s)(ctx, req)
			}
		})(set)
		for _, name := range []string{
			"create_web_fuzzer_tab", "create_web_fuzzer_tabs", "update_web_fuzzer_tab", "delete_web_fuzzer_tabs",
			"manage_web_fuzzer_tab_group", "execute_web_fuzzer_tab", "create_web_fuzzer_group",
			"update_web_fuzzer_group", "delete_web_fuzzer_group", "move_web_fuzzer_tabs", "close_web_fuzzer_tabs",
		} {
			if tool := set.Tools[name]; tool != nil {
				tool.tool.Description += " Use during MCP-controlled automation; do not modify Web Fuzzer while the user is testing manually. Concurrent manual and MCP edits are not merged."
			}
		}
	}
}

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
			}
			if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
				return nil, err
			}
			state, err := loadWebFuzzerState(ctx, s)
			if err != nil {
				return nil, err
			}
			result := map[string]any{"source": "live-cache", "invalidItems": state.Errors}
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
				node := webFuzzerPublicSummary(webFuzzerRecordSummary(record, boolArgumentDefault(args.IncludeRequest, true)))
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
					node := webFuzzerPublicSummary(webFuzzerRecordSummary(item, false))
					if item.IsGroup {
						members := state.tabsInGroup(item.Config.PageId)
						node["tabCount"] = len(members)
						if args.Depth == 2 {
							children := []map[string]any{}
							for _, tab := range members {
								children = append(children, webFuzzerPublicSummary(webFuzzerRecordSummary(tab, false)))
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
			filter := name + "\x00" + args.GroupID + "\x00" + args.NameContains
			if args.Cursor != "" {
				data, err := base64.RawURLEncoding.DecodeString(args.Cursor)
				if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.Offset < 0 || cursor.Filter != filter {
					return nil, utils.Error("invalid cursor or changed filters")
				}
			}
			query := state.queryResult(nil, kind, args.NameContains, args.GroupID, false)
			key := "groups"
			if kind == "tab" {
				key = "tabs"
			}
			nodes := query[key].([]map[string]any)
			for _, node := range nodes {
				webFuzzerPublicSummary(node)
			}
			if kind == "group" {
				for _, node := range nodes {
					node["tabCount"] = len(node["tabIds"].([]string))
					delete(node, "tabIds")
				}
			}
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

// Resource IDs are explicit in the new tools. pageId remains a legacy alias
// for execute/update tools; groupId on a group must not mean its root parent.
func webFuzzerPublicSummary(node map[string]any) map[string]any {
	if node["kind"] == "group" {
		node["groupId"] = node["pageId"]
	} else {
		node["tabId"] = node["pageId"]
	}
	return node
}

func handleCreateWebFuzzerGroup(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.Params.Arguments
		name, _ := args["groupName"].(string)
		if strings.TrimSpace(name) == "" {
			return nil, utils.Error("groupName is required")
		}
		_, hasTabs := args["tabIds"]
		_, hasInitial := args["initialTabs"]
		if hasTabs == hasInitial {
			return nil, utils.Error("provide exactly one non-empty tabIds or initialTabs list")
		}
		if hasInitial {
			req.Params.Arguments = map[string]any{"tabs": args["initialTabs"], "groupName": args["groupName"], "groupColor": args["color"], "openFlag": args["openFlag"]}
			return handleCreateWebFuzzerTabs(s)(ctx, req)
		}
		req.Params.Arguments = map[string]any{"action": "create", "groupName": args["groupName"], "tabIds": args["tabIds"], "color": args["color"], "openFlag": args["openFlag"]}
		return handleManageWebFuzzerTabGroup(s)(ctx, req)
	}
}

func handleWebFuzzerGroupAlias(action string) ToolHandlerWrapperFunc {
	return func(s *MCPServer) server.ToolHandlerFunc {
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			args := map[string]any{"action": action, "groupId": req.Params.Arguments["groupId"]}
			if action == "delete" {
				disposition := utils.InterfaceToString(req.Params.Arguments["tabDisposition"])
				if disposition != "ungroup" && disposition != "close" {
					return nil, utils.Error("tabDisposition must be ungroup or close")
				}
				args["deleteTabs"] = disposition == "close"
			} else {
				for _, key := range []string{"groupName", "color", "expand"} {
					if value, ok := req.Params.Arguments[key]; ok {
						args[key] = value
					}
				}
			}
			req.Params.Arguments = args
			return handleManageWebFuzzerTabGroup(s)(ctx, req)
		}
	}
}

func handleMoveWebFuzzerTabs(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			TabIDs        []string
			TargetGroupID string
		}
		if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		args.TabIDs = uniqueNonEmptyStrings(args.TabIDs)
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
		broadcastWebFuzzerGroupMutation(false, changed, deleted)
		result := webFuzzerMutationResult("tabs-moved", false, changed, deleted)
		result["targetGroupId"], result["deletedGroupIds"] = args.TargetGroupID, deleted
		return NewCommonCallToolResult(result)
	}
}
