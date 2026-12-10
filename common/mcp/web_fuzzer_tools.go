package mcp

import (
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

const (
	webFuzzerTabNaming          = "Short purpose-oriented name for this HTTP step; use ordered names such as '01 Login' and '02 Fetch profile' for multi-step flows."
	webFuzzerGroupNaming        = "Short purpose-oriented group label; prefer 2-12 characters and never use a sentence, e.g. 'Login flow'. Names may repeat; IDs identify groups."
	webFuzzerColorGuidance      = "Inspect list_web_fuzzer_groups colorOverview first, then independently choose an unused preset or a distinct custom #RRGGBB color that fits the request context. Omitted preserves the existing color or uses the default for a new group."
	webFuzzerAutomationGuidance = " Use during MCP-controlled automation; do not modify Web Fuzzer while the user is testing manually. Concurrent manual and MCP edits are not merged. Changes are persisted before asynchronous UI pushes."
)

// Both creation entry points expose the same request settings.
func webFuzzerNewTabOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithString("request", mcp.Description("Raw HTTP request packet; may contain fuzztags"), mcp.Required()),
		mcp.WithBool("isHttps", mcp.Description("Whether the request uses HTTPS"), mcp.Required()),
		mcp.WithString("tabName", mcp.Description(webFuzzerTabNaming)),
		mcp.WithString("tabId", mcp.Description("Optional custom ID; normally omit to generate one. Must be unused, not '0', and not end in 'group'.")),
		mcp.WithString("proxy", mcp.Description("Comma-separated proxy URLs")),
		mcp.WithNumber("concurrent", mcp.Description("Request concurrency"), mcp.Min(1)),
		mcp.WithNumber("minDelaySeconds", mcp.Description("Minimum random delay in seconds; 0 <= min <= max. Omitted bounds default to 0."), mcp.Min(0)),
		mcp.WithNumber("maxDelaySeconds", mcp.Description("Maximum random delay in seconds"), mcp.Min(0)),
		mcp.WithString("hotPatchCode", mcp.Description("Hot patch Yak code")),
		mcp.WithString("actualAddr", mcp.Description("Actual address if different from the Host header")),
	}
}

func webFuzzerTools() ToolSetOption {
	return func(set *ToolSet) {
		add := func(name, description string, handler ToolHandlerWrapperFunc, options ...mcp.ToolOption) {
			WithTool(mcp.NewTool(name, append([]mcp.ToolOption{mcp.WithDescription(description)}, options...)...), handler)(set)
		}
		mutate := func(name, description string, handler ToolHandlerWrapperFunc, options ...mcp.ToolOption) {
			add(name, description+webFuzzerAutomationGuidance, handler, options...)
		}
		readContext := " Reads the persisted CURRENT workspace, excluding saved-only configurations and execution history; unsaved editor drafts may differ. Query stable IDs before changing existing items."
		add("get_web_fuzzer_tab", "Read one tab and its execution settings."+readContext, handleReadWebFuzzerWorkspace("get_web_fuzzer_tab"),
			mcp.WithString("tabId", mcp.Required()), mcp.WithBool("includeRequest", mcp.Default(true)))
		add("get_web_fuzzer_group", "Read one group's metadata and member count. Use list_web_fuzzer_tabs with scope=group for its members."+readContext, handleReadWebFuzzerWorkspace("get_web_fuzzer_group"),
			mcp.WithString("groupId", mcp.Required()))
		for _, name := range []string{"list_web_fuzzer_tabs", "list_web_fuzzer_groups"} {
			options := []mcp.ToolOption{
				mcp.WithString("nameContains", mcp.Description("Case-insensitive name filter")),
				mcp.WithNumber("limit", mcp.Default(100), mcp.Min(1), mcp.Max(500)),
				mcp.WithString("cursor", mcp.Description("nextCursor from the previous page; keep filters unchanged. Restart pagination after modifying the workspace.")),
			}
			description := "List groups with member counts. colorOverview covers ALL current groups regardless of pagination or filters, including used/available colors, presets and a recommendation."
			if name == "list_web_fuzzer_tabs" {
				description = "List tabs in display order. Follow nextCursor until absent to retrieve all matching tabs. Requests are omitted unless includeRequest=true."
				options = append(options,
					mcp.WithStringArray("tabIds", mcp.Description("Optional exact tab IDs; combined with other filters")),
					mcp.WithString("scope", mcp.Enum("all", "ungrouped", "group"), mcp.Default("all")),
					mcp.WithString("groupId", mcp.Description("Required only for scope=group")),
					mcp.WithBool("includeRequest", mcp.Description("Include complete requests and execution settings"), mcp.Default(false)))
			} else {
				options = append(options, mcp.WithStringArray("groupIds", mcp.Description("Optional exact group IDs")))
			}
			add(name, description+readContext, handleReadWebFuzzerWorkspace(name), options...)
		}
		add("get_web_fuzzer_workspace", "Read the workspace tree and global colorOverview. At most 1000 nodes; use paginated lists for larger workspaces. Requests are omitted."+readContext, handleReadWebFuzzerWorkspace("get_web_fuzzer_workspace"),
			mcp.WithNumber("depth", mcp.Description("1: root tabs and group summaries; 2: also include each group's tabs. Groups cannot contain groups."), mcp.Default(2), mcp.Min(1), mcp.Max(2)))

		mutate("create_web_fuzzer_tabs", "Create one or more NEW tabs in one operation. Omit targetGroupId for standalone tabs; supply an EXISTING group ID to append new requests. A missing target is an error. To create a NEW group use create_web_fuzzer_group; to move existing tabs use move_web_fuzzer_tabs. Prefer batching meaningful HTTP steps for vulnerability reproduction and interactive review, with one clearly named tab per step.", handleCreateWebFuzzerTabs,
			mcp.WithStructArray("tabs", []mcp.PropertyOption{mcp.Required(), webFuzzerNonEmptyArray, mcp.Description("New tabs in display order")}, webFuzzerNewTabOptions()...),
			mcp.WithString("targetGroupId", mcp.Description("Existing group ID; omit for root tabs")),
			mcp.WithBool("openFlag", mcp.Description("Switch to the created tabs in Yakit"), mcp.Default(true)))
		mutate("create_web_fuzzer_group", "Create a NEW non-empty group. Supply exactly one of tabIds (move existing tabs) or initialTabs (create new requests). Prefer grouping meaningful HTTP steps for multi-step vulnerability reproduction and interactive review/reruns. Query list_web_fuzzer_groups before creation for current IDs and colors; give each tab a clear step name. Appending to an existing group uses create_web_fuzzer_tabs with targetGroupId. Moving the last tab removes its former group.", handleCreateWebFuzzerGroup,
			mcp.WithString("groupName", mcp.Description(webFuzzerGroupNaming), mcp.Required(), mcp.MaxLength(yakit.WebFuzzerGroupNameMaxLength)),
			mcp.WithString("groupId", mcp.Description("Optional custom NEW group ID; normally omit. Existing IDs are rejected.")),
			mcp.WithString("color", mcp.Description(webFuzzerColorGuidance), mcp.Pattern(yakit.WebFuzzerGroupColorPattern())),
			mcp.WithBool("expand", mcp.Description("Initial expanded state"), mcp.Default(true)),
			mcp.WithStringArray("tabIds", mcp.Description("Non-empty existing tab IDs in member order; mutually exclusive with initialTabs"), webFuzzerNonEmptyArray),
			mcp.WithStructArray("initialTabs", []mcp.PropertyOption{mcp.Description("Non-empty new requests in member order; mutually exclusive with tabIds"), webFuzzerNonEmptyArray}, webFuzzerNewTabOptions()...),
			mcp.WithBool("openFlag", mcp.Description("Switch to the created group in Yakit"), mcp.Default(true)),
			func(tool *mcp.Tool) {
				tool.InputSchema.AllOf = []any{map[string]any{"oneOf": []any{
					map[string]any{"required": []string{"tabIds"}, "not": map[string]any{"required": []string{"initialTabs"}}},
					map[string]any{"required": []string{"initialTabs"}, "not": map[string]any{"required": []string{"tabIds"}}},
				}}}
			})
		mutate("update_web_fuzzer_tab", "Partially update an existing tab; unspecified settings are preserved. Use move_web_fuzzer_tabs for membership changes, and set_web_fuzzer_group_tabs to reorder a group's members.", handleUpdateWebFuzzerTab,
			mcp.WithString("tabId", mcp.Required()),
			mcp.WithString("tabName", mcp.Description(webFuzzerTabNaming)),
			mcp.WithString("request", mcp.Description("New raw HTTP request")), mcp.WithBool("isHttps"),
			mcp.WithString("proxy", mcp.Description("Comma-separated proxies; empty clears them")),
			mcp.WithNumber("concurrent", mcp.Min(1)),
			mcp.WithNumber("minDelaySeconds", mcp.Description("Omitted bounds retain their values; 0 <= min <= max"), mcp.Min(0)),
			mcp.WithNumber("maxDelaySeconds", mcp.Description("Set both bounds to 0 to disable delay"), mcp.Min(0)),
			mcp.WithString("hotPatchCode", mcp.Description("Empty clears the hot patch")),
			mcp.WithString("actualAddr", mcp.Description("Empty clears the address override")),
			mcp.WithNumber("sort", mcp.Description("Positive display sort value within the current parent; use set_web_fuzzer_group_tabs for a complete member order"), mcp.Min(1)),
			mcp.WithBool("openFlag", mcp.Default(false)))
		mutate("update_web_fuzzer_group", "Change group metadata without changing membership. Omitted fields are preserved.", handleUpdateWebFuzzerGroup,
			mcp.WithString("groupId", mcp.Required()), mcp.WithString("groupName", mcp.Description(webFuzzerGroupNaming), mcp.MaxLength(yakit.WebFuzzerGroupNameMaxLength)),
			mcp.WithString("color", mcp.Description(webFuzzerColorGuidance), mcp.Pattern(yakit.WebFuzzerGroupColorPattern())), mcp.WithBool("expand"), mcp.WithBool("openFlag", mcp.Default(false)))
		mutate("set_web_fuzzer_group_tabs", "Replace a group's ENTIRE membership with the non-empty tabIds list, in exactly that order. Omitted former members move to the root; listed tabs move from their previous groups. Retained tabs keep their IDs and requests. Query all current members first. Empty source groups are removed. For incremental moves use move_web_fuzzer_tabs.", handleSetWebFuzzerGroupTabs,
			mcp.WithString("groupId", mcp.Required()), mcp.WithStringArray("tabIds", mcp.Required(), webFuzzerNonEmptyArray), mcp.WithBool("openFlag", mcp.Default(false)))
		mutate("move_web_fuzzer_tabs", "Move EXISTING tabs to an existing group, or targetGroupId='0' for the root, without copying requests. Append newly moved tabs in the supplied order; tabs already at the destination retain their position. Empty source groups are removed. Use set_web_fuzzer_group_tabs for replacement or reordering.", handleMoveWebFuzzerTabs,
			mcp.WithStringArray("tabIds", mcp.Required(), webFuzzerNonEmptyArray), mcp.WithString("targetGroupId", mcp.Required()), mcp.WithBool("openFlag", mcp.Default(false)))
		mutate("close_web_fuzzer_tabs", "Close existing tabs and delete their saved configurations. Remove groups left empty and clean sequence references. Execution history is retained.", handleCloseWebFuzzerTabs,
			mcp.WithStringArray("tabIds", mcp.Required(), webFuzzerNonEmptyArray))
		mutate("delete_web_fuzzer_group", "Delete a group. Explicitly choose tabDisposition: ungroup keeps members at the root; close also closes them and deletes their saved configurations. Execution history is retained.", handleDeleteWebFuzzerGroup,
			mcp.WithString("groupId", mcp.Required()), mcp.WithString("tabDisposition", mcp.Required(), mcp.Enum("ungroup", "close")), mcp.WithBool("openFlag", mcp.Default(false)))
		mutate("execute_web_fuzzer_tab", "Activate one existing tab and execute it through Yakit's normal UI pipeline, then wait for that exact task. Returns taskId for query_web_fuzzer_execution_result. This does not send a second MCP-side HTTP request.", handleExecuteWebFuzzerTab,
			mcp.WithString("tabId", mcp.Required()),
			mcp.WithNumber("minDelaySeconds", mcp.Description("Override delay for this execution only; supply both bounds with 0 <= min <= max. Omit both to use saved settings. Requires frontend delay override support."), mcp.Min(0)),
			mcp.WithNumber("maxDelaySeconds", mcp.Description("Supply with minDelaySeconds; set both to 0 to disable delay"), mcp.Min(0)),
			mcp.WithNumber("timeoutSeconds", mcp.Default(60), mcp.Min(1), mcp.Max(300)))
		add("query_web_fuzzer_execution_result", "Read persisted response metadata for a completed task. Use the visible Web Fuzzer UI and screenshot for full response bodies.", handleQueryWebFuzzerExecutionResult,
			mcp.WithNumber("taskId", mcp.Required(), mcp.Min(1)), mcp.WithNumber("limit", mcp.Default(10), mcp.Min(1), mcp.Max(100)))
	}
}

func webFuzzerNonEmptyArray(schema map[string]any) { schema["minItems"] = 1 }
