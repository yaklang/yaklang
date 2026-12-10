package mcp

import (
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

const (
	webFuzzerTabNaming                 = "Short purpose-oriented name for this HTTP step; use ordered names such as '01 Login' and '02 Fetch profile' for multi-step flows. Creation defaults to 'MCP Web Fuzzer N' when omitted; provide a meaningful name for review and reruns."
	webFuzzerGroupNaming               = "Non-empty, purpose-oriented group label; prefer 2-12 characters and never use a sentence, e.g. 'Login flow'. The hard limit is 24 characters. Names may repeat; IDs identify groups."
	webFuzzerColorGuidance             = "Preset name (purple, blue, lakeBlue, green, red, orange, bluePurple, grey) or custom #RRGGBB such as #3A7AFE. Inspect list_web_fuzzer_groups colorOverview first and independently choose an unused preset or distinct custom color suited to the request context. Duplicate colors are allowed. Creation defaults to purple when omitted; update preserves the color when omitted. Recommendations are advisory, not automatically applied."
	webFuzzerAutomationGuidance        = " Query current tabs/groups before modifying existing items so IDs and visual organization are current. Use during MCP-controlled automation; do not modify Web Fuzzer while the user is testing manually. Concurrent manual and MCP edits are not merged."
	webFuzzerTabID                     = "Existing tab ID returned as tabId by get/list tools or in tabIds by creation; copy it exactly. A tab name or group ID is not a tab ID."
	webFuzzerGroupID                   = "Existing group ID returned by create/get/list group tools; copy it exactly. Names do not identify groups. '0' denotes the root and is not a group."
	webFuzzerMemberIDs                 = "Non-empty ordered list of existing tab IDs from list_web_fuzzer_tabs. IDs must be unique and non-empty; group IDs and missing tabs are errors."
	webFuzzerFocus                     = "Whether to ask Yakit to focus the affected tabs. False still persists changes and pushes them to the UI; it does not disable synchronization."
	webFuzzerReadResult                = " Returns JSON in content[0].text with source='live-cache' and invalidItems diagnostics; nodes have kind='tab' or 'group' and stable IDs."
	webFuzzerMutationResultDescription = " Returns JSON in content[0].text with persisted=true and uiSync='pending': persistence succeeded, but UI rendering is not acknowledged. Mutation results report affected IDs as changedTabIds/changedGroupIds and/or closedTabIds/deletedGroupIds. These operations do not send HTTP requests. After a transport/storage error, query the workspace before retrying; a retry is not an idempotency guarantee."
	webFuzzerColorOverviewDescription  = " colorOverview covers ALL current groups, even on a filtered page: groupColorPalette, usedGroupColors, availableGroupColors, groupColorUsage (counts and group IDs/names), recommendedGroupColor and customGroupColorFormat. The recommendation uses an unused preset first, otherwise the least-used preset; a distinct custom color remains possible."
)

// Both creation entry points expose the same request settings.
func webFuzzerNewTabOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithString("request", mcp.Description("Complete non-empty HTTP request, including request line, Host header and CRLF header/body separator. In JSON encode line breaks as \\r\\n. May contain fuzztags; creation stores the request without sending it."), mcp.Required()),
		mcp.WithBool("isHttps", mcp.Description("Whether the request uses HTTPS"), mcp.Required()),
		mcp.WithString("tabName", mcp.Description(webFuzzerTabNaming)),
		mcp.WithString("tabId", mcp.Description("Optional custom NEW tab ID; normally omit to generate one. Must be unused in both current and saved configurations, not '0', and not end in 'group'. Never reuse an existing tab ID to update it.")),
		mcp.WithString("proxy", mcp.Description("Comma-separated proxy URLs, e.g. http://127.0.0.1:8080. Omit for no per-tab proxy override")),
		mcp.WithNumber("concurrent", mcp.Description("Positive integer request concurrency. Omit to use Yakit's default, with no per-tab concurrency override stored."), mcp.Min(1)),
		mcp.WithNumber("minDelaySeconds", mcp.Description("Minimum random delay in seconds; 0 <= min <= max. Omitted bounds default to 0."), mcp.Min(0)),
		mcp.WithNumber("maxDelaySeconds", mcp.Description("Maximum random delay in seconds; omitted defaults to 0 and must be >= minDelaySeconds. Set both bounds to 0 for no delay."), mcp.Min(0)),
		mcp.WithString("hotPatchCode", mcp.Description("Optional Yak source code stored with this tab, not a file path; applied by Yakit when the tab executes")),
		mcp.WithString("actualAddr", mcp.Description("Optional connection address override, e.g. 127.0.0.1:8080; does not rewrite the request Host header. Omit to use the request target")),
	}
}

func webFuzzerTools() ToolSetOption {
	return func(set *ToolSet) {
		add := func(name, description string, handler ToolHandlerWrapperFunc, options ...mcp.ToolOption) {
			WithTool(mcp.NewTool(name, append([]mcp.ToolOption{mcp.WithDescription(description + webFuzzerExampleDescription(name))}, options...)...), handler)(set)
		}
		mutate := func(name, description string, handler ToolHandlerWrapperFunc, options ...mcp.ToolOption) {
			add(name, description+webFuzzerAutomationGuidance+webFuzzerMutationResultDescription, handler, options...)
		}
		readContext := " Reads the persisted CURRENT workspace, excluding saved-only configurations and execution history; unsaved editor drafts may differ. Query stable IDs before changing existing items. Groups cannot contain groups and must have at least one tab." + webFuzzerReadResult
		add("get_web_fuzzer_tab", "Read one tab and its execution settings without sending a request. Returns node with tabId, name, parent groupId ('0' for root), sort, requestLine and isHttps, plus settings when includeRequest=true. A missing ID or a group ID is an error."+readContext, handleReadWebFuzzerWorkspace("get_web_fuzzer_tab"),
			mcp.WithString("tabId", mcp.Description(webFuzzerTabID), mcp.Required()), mcp.WithBool("includeRequest", mcp.Description("True (default) includes the complete request and saved execution settings; false returns a compact summary. proxy is returned as an array of URLs."), mcp.Default(true)))
		add("get_web_fuzzer_group", "Read one group's metadata. Returns node with groupId, name, color, expand, sort and tabCount; it does not inline members. Use list_web_fuzzer_tabs with scope=group to page through all members. A missing ID or a tab ID is an error."+readContext, handleReadWebFuzzerWorkspace("get_web_fuzzer_group"),
			mcp.WithString("groupId", mcp.Description(webFuzzerGroupID), mcp.Required()))
		for _, name := range []string{"list_web_fuzzer_tabs", "list_web_fuzzer_groups"} {
			options := []mcp.ToolOption{
				mcp.WithString("nameContains", mcp.Description("Optional case-insensitive substring match on display names; combined with ID and scope filters using AND")),
				mcp.WithNumber("limit", mcp.Description("Maximum items in this page, 1-500; defaults to 100. total is the full filtered count, not this page size."), mcp.Default(100), mcp.Min(1), mcp.Max(500)),
				mcp.WithString("cursor", mcp.Description("Opaque nextCursor from the preceding page. Omit for the first page; copy it without parsing. Keep scope, groupId, ID/name filters and includeRequest unchanged. No nextCursor means finished. Restart after modifying the workspace.")),
			}
			description := "List group summaries with groupId, name, color, expand, sort and tabCount. Returns items, total and nextCursor when more items remain; an unmatched filter returns an empty items array." + webFuzzerColorOverviewDescription
			if name == "list_web_fuzzer_tabs" {
				description = "List tabs in display order. Returns items, total and nextCursor when more items remain; an unmatched filter returns an empty items array. Follow nextCursor until absent to retrieve all matching tabs. Requests are omitted unless includeRequest=true. This is a metadata query, not an execution-history query."
				options = append(options,
					mcp.WithStringArray("tabIds", mcp.Description("Optional tab ID filter, combined with scope and name filters using AND; omit or pass [] for no ID filter. Unknown IDs produce no matching items.")),
					mcp.WithString("scope", mcp.Description("all (default): every tab, including grouped tabs; ungrouped: root tabs only; group: members of the required groupId. Groups themselves are never included."), mcp.Enum("all", "ungrouped", "group"), mcp.Default("all")),
					mcp.WithString("groupId", mcp.Description("Existing group ID, required for scope=group. Omit for scope=all/ungrouped; use scope=ungrouped rather than groupId=0.")),
					mcp.WithBool("includeRequest", mcp.Description("False (default) returns summaries; true also includes raw request, proxy URLs (an array), concurrent, delay bounds, hotPatchCode and actualAddr."), mcp.Default(false)))
			} else {
				options = append(options, mcp.WithStringArray("groupIds", mcp.Description("Optional group ID filter, combined with nameContains using AND; omit or pass [] for no ID filter. Unknown IDs produce no matching items.")))
			}
			add(name, description+readContext, handleReadWebFuzzerWorkspace(name), options...)
		}
		add("get_web_fuzzer_workspace", "Read the workspace tree as nodes: root tabs and group summaries, with nested tabs arrays at depth=2. Node kinds are explicit; requests are omitted. More than 1000 total nodes is an error, not a truncated tree; use paginated lists instead."+webFuzzerColorOverviewDescription+readContext, handleReadWebFuzzerWorkspace("get_web_fuzzer_workspace"),
			mcp.WithNumber("depth", mcp.Description("1: root tabs and group summaries only; 2 (default): also include each group's tabs. No deeper nesting is supported."), mcp.Default(2), mcp.Min(1), mcp.Max(2)))

		mutate("create_web_fuzzer_tabs", "Create one or more NEW tabs in one operation and one Yakit push; creation does not execute requests. Returns tabIds and, when appending, groupId/groupName. Use execute_web_fuzzer_tab to send a created request. Omit targetGroupId for standalone tabs; supply an EXISTING group ID to append new requests. A missing target is an error. To create a NEW group use create_web_fuzzer_group; to move existing tabs use move_web_fuzzer_tabs. Prefer batching meaningful HTTP steps when reproducing a vulnerability or inspecting exploit steps, with one clearly named tab per step for interactive review and reruns. Create all known steps in one batch rather than repeated single-tab calls; for a new grouped flow use create_web_fuzzer_group with initialTabs.", handleCreateWebFuzzerTabs,
			mcp.WithStructArray("tabs", []mcp.PropertyOption{mcp.Required(), webFuzzerNonEmptyArray, mcp.Description("One or more new request objects, in display order. Each requires request and isHttps; a single-tab call uses an array of length one.")}, webFuzzerNewTabOptions()...),
			mcp.WithString("targetGroupId", mcp.Description("Destination existing group ID from list_web_fuzzer_groups. Omit (or use '0') for root tabs. A missing group is an error; use create_web_fuzzer_group to create one.")),
			mcp.WithBool("openFlag", mcp.Description("Whether to focus the created tabs; defaults to true. False still saves and pushes the tabs."), mcp.Default(true)))
		mutate("create_web_fuzzer_group", "Create a NEW non-empty group and return groupId, groupName and tabIds. Creation does not execute requests. Groups are top-level containers, never nested. Supply exactly one of tabIds (move existing tabs) or initialTabs (create new requests). Prefer grouping meaningful HTTP steps when reproducing a vulnerability or inspecting exploit details, with one clearly named tab per step for interactive review and reruns. Query list_web_fuzzer_groups before creation for current IDs and colors; give each tab a clear step name. Appending to an existing group uses create_web_fuzzer_tabs with targetGroupId. Moving the last tab removes its former group.", handleCreateWebFuzzerGroup,
			mcp.WithString("groupName", mcp.Description(webFuzzerGroupNaming), mcp.Required(), mcp.MaxLength(yakit.WebFuzzerGroupNameMaxLength)),
			mcp.WithString("groupId", mcp.Description("Optional custom NEW group ID; normally omit to generate one. Must end with the literal suffix group, e.g. login-group. IDs present in current or saved configurations are rejected.")),
			mcp.WithString("color", mcp.Description(webFuzzerColorGuidance), mcp.Pattern(yakit.WebFuzzerGroupColorPattern())),
			mcp.WithBool("expand", mcp.Description("Whether the new group is initially expanded in Yakit; defaults to true"), mcp.Default(true)),
			mcp.WithStringArray("tabIds", mcp.Description("Non-empty, unique existing tab IDs in the desired member order. These tabs are moved, not copied. Mutually exclusive with initialTabs."), webFuzzerNonEmptyArray),
			mcp.WithStructArray("initialTabs", []mcp.PropertyOption{mcp.Description("Non-empty new request objects in member order; each requires request and isHttps. Supports the same execution settings as create_web_fuzzer_tabs. Mutually exclusive with tabIds."), webFuzzerNonEmptyArray}, webFuzzerNewTabOptions()...),
			mcp.WithBool("openFlag", mcp.Description("Whether to focus the created group; defaults to true. False still saves and pushes the group."), mcp.Default(true)),
			func(tool *mcp.Tool) {
				tool.InputSchema.AllOf = []any{map[string]any{"oneOf": []any{
					map[string]any{"required": []string{"tabIds"}, "not": map[string]any{"required": []string{"initialTabs"}}},
					map[string]any{"required": []string{"initialTabs"}, "not": map[string]any{"required": []string{"tabIds"}}},
				}}}
			})
		mutate("update_web_fuzzer_tab", "Partially update an existing tab without executing it. Omitted fields are preserved; send only fields you intend to change. Do not use this tool to create a missing tab. Use move_web_fuzzer_tabs for membership changes, and set_web_fuzzer_group_tabs to reorder a group's members.", handleUpdateWebFuzzerTab,
			mcp.WithString("tabId", mcp.Description(webFuzzerTabID), mcp.Required()),
			mcp.WithString("tabName", mcp.Description(webFuzzerTabNaming)),
			mcp.WithString("request", mcp.Description("Replacement complete HTTP request with CRLF line breaks; must not be empty. Omit to preserve the existing request.")), mcp.WithBool("isHttps", mcp.Description("Set true for HTTPS or false for HTTP; omission preserves the current value.")),
			mcp.WithString("proxy", mcp.Description("Replacement comma-separated proxy URLs, e.g. http://127.0.0.1:8080. Empty string clears per-tab proxies; omission preserves them.")),
			mcp.WithNumber("concurrent", mcp.Description("New positive integer request concurrency; omission preserves the current value."), mcp.Min(1)),
			mcp.WithNumber("minDelaySeconds", mcp.Description("New minimum random delay in seconds; omitted retains the existing minimum. Must be finite and satisfy 0 <= min <= max."), mcp.Min(0)),
			mcp.WithNumber("maxDelaySeconds", mcp.Description("New maximum random delay in seconds; omitted retains the existing maximum. Must remain >= the minimum. Set both bounds to 0 to disable delay."), mcp.Min(0)),
			mcp.WithString("hotPatchCode", mcp.Description("Replacement Yak source code, not a file path. Empty string clears the hot patch; omission preserves it.")),
			mcp.WithString("actualAddr", mcp.Description("Replacement connection address, e.g. 127.0.0.1:8080. Empty string clears the override; omission preserves it.")),
			mcp.WithNumber("sort", mcp.Description("Positive integer sort value within the current parent, not an insertion index and not a request to renumber siblings. Omit to preserve order; use set_web_fuzzer_group_tabs for an exact member order."), mcp.Min(1)),
			mcp.WithBool("openFlag", mcp.Description(webFuzzerFocus+" Defaults to false."), mcp.Default(false)))
		mutate("update_web_fuzzer_group", "Change group metadata without changing membership. Omitted fields are preserved.", handleUpdateWebFuzzerGroup,
			mcp.WithString("groupId", mcp.Description(webFuzzerGroupID), mcp.Required()), mcp.WithString("groupName", mcp.Description(webFuzzerGroupNaming), mcp.MaxLength(yakit.WebFuzzerGroupNameMaxLength)),
			mcp.WithString("color", mcp.Description(webFuzzerColorGuidance), mcp.Pattern(yakit.WebFuzzerGroupColorPattern())), mcp.WithBool("expand", mcp.Description("True expands the group, false collapses it; omission preserves its current state.")), mcp.WithBool("openFlag", mcp.Description(webFuzzerFocus+" Defaults to false."), mcp.Default(false)))
		mutate("set_web_fuzzer_group_tabs", "Replace a group's ENTIRE membership with the non-empty tabIds list, in exactly that order. Omitted former members move to the root; listed tabs move from their previous groups. Retained tabs keep their IDs and requests. Query all current members first. Empty source groups are removed. For incremental moves use move_web_fuzzer_tabs.", handleSetWebFuzzerGroupTabs,
			mcp.WithString("groupId", mcp.Description(webFuzzerGroupID), mcp.Required()), mcp.WithStringArray("tabIds", mcp.Description(webFuzzerMemberIDs), mcp.Required(), webFuzzerNonEmptyArray), mcp.WithBool("openFlag", mcp.Description(webFuzzerFocus+" Defaults to false."), mcp.Default(false)))
		mutate("move_web_fuzzer_tabs", "Move EXISTING tabs to an existing group, or targetGroupId='0' for the root, without copying requests. Append newly moved tabs in the supplied order; tabs already at the destination retain their position. Empty source groups are removed. Use set_web_fuzzer_group_tabs for replacement or reordering.", handleMoveWebFuzzerTabs,
			mcp.WithStringArray("tabIds", mcp.Description(webFuzzerMemberIDs), mcp.Required(), webFuzzerNonEmptyArray), mcp.WithString("targetGroupId", mcp.Description("Destination existing group ID, or the literal string 0 to ungroup into the root. A missing destination never creates a group."), mcp.Required()), mcp.WithBool("openFlag", mcp.Description(webFuzzerFocus+" Defaults to false."), mcp.Default(false)))
		mutate("close_web_fuzzer_tabs", "Close existing tabs and delete their saved configurations. Remove groups left empty and clean sequence references. Execution history is retained.", handleCloseWebFuzzerTabs,
			mcp.WithStringArray("tabIds", mcp.Description(webFuzzerMemberIDs), mcp.Required(), webFuzzerNonEmptyArray))
		mutate("delete_web_fuzzer_group", "Delete a group. Explicitly choose tabDisposition: ungroup keeps members at the root; close also closes them and deletes their saved configurations. Execution history is retained.", handleDeleteWebFuzzerGroup,
			mcp.WithString("groupId", mcp.Description(webFuzzerGroupID), mcp.Required()), mcp.WithString("tabDisposition", mcp.Description("Required with no default: ungroup deletes only the container and keeps members at the root; close deletes both the container and member configurations. Both retain execution history."), mcp.Required(), mcp.Enum("ungroup", "close")), mcp.WithBool("openFlag", mcp.Description("Whether to focus retained tabs when tabDisposition=ungroup; defaults to false. Has no focus effect when all members are closed."), mcp.Default(false)))
		add("execute_web_fuzzer_tab", "Send the request of one EXISTING tab through a connected, compatible Yakit UI, activate that tab for visual review/screenshots, and wait for that exact task. Returns JSON in content[0].text with taskId, tabId, executionId, elapsedMs, ok, reason and response counts; completion alone does not mean every response succeeded. Use query_web_fuzzer_execution_result for summaries and the visible UI/screenshot for bodies. Each call starts a new execution; it does not send a second backend-side request. A timeout stops waiting but does not cancel the UI task; inspect Yakit before retrying to avoid duplicate requests."+webFuzzerAutomationGuidance, handleExecuteWebFuzzerTab,
			mcp.WithString("tabId", mcp.Description(webFuzzerTabID), mcp.Required()),
			mcp.WithNumber("minDelaySeconds", mcp.Description("Override delay for this execution only; supply both bounds with 0 <= min <= max. Omit both to use saved settings. Requires frontend delay override support."), mcp.Min(0)),
			mcp.WithNumber("maxDelaySeconds", mcp.Description("Maximum random delay for this execution only; must be supplied together with minDelaySeconds. Both must be finite and 0 <= min <= max. Set both to 0 to disable delay without changing saved settings."), mcp.Min(0)),
			mcp.WithNumber("timeoutSeconds", mcp.Description("How long to wait for UI task completion, in seconds: 1-300, default 60. This is not the per-request HTTP timeout and does not cancel execution when reached."), mcp.Default(60), mcp.Min(1), mcp.Max(300)))
		add("query_web_fuzzer_execution_result", "Read persisted response metadata for a completed task without rerunning requests. Returns JSON in content[0].text with taskId, ok, reason, totalResponses/successResponses/failedResponses, returnedResponses and responses (responseId, ok, statusCode, durationMs, url, storedBytes). This is a limited prefix of responses, not a paginated full-body API. A missing task ID is an error. Use the visible Web Fuzzer UI and screenshot for full response bodies.", handleQueryWebFuzzerExecutionResult,
			mcp.WithNumber("taskId", mcp.Description("Positive integer taskId returned by execute_web_fuzzer_tab; not a tab ID or executionId."), mcp.Required(), mcp.Min(1)), mcp.WithNumber("limit", mcp.Description("Maximum response summaries to return in stored response ID order, 1-100; default 10. returnedResponses may be less than totalResponses. There is no cursor."), mcp.Default(10), mcp.Min(1), mcp.Max(100)))
	}
}

func webFuzzerNonEmptyArray(schema map[string]any) { schema["minItems"] = 1 }
