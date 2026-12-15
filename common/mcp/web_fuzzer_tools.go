package mcp

import (
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

const (
	webFuzzerTabNaming                = "Short purpose-oriented name for this HTTP step; use ordered names such as '01 Login' and '02 Fetch profile' for multi-step flows. Creation defaults to 'MCP Web Fuzzer N' when omitted; provide a meaningful name for review and reruns."
	webFuzzerGroupNaming              = "Non-empty, purpose-oriented group label; prefer 2-12 characters and never use a sentence, e.g. 'Login flow'. The hard limit is 24 characters. Names may repeat; IDs identify groups."
	webFuzzerColorGuidance            = "Preset name (purple, blue, lakeBlue, green, red, orange, bluePurple, grey) or custom #RRGGBB such as #3A7AFE. Inspect list_web_fuzzer_groups colorOverview first and independently choose an unused preset or distinct custom color suited to the request context. Duplicate colors are allowed. Creation defaults to purple when omitted; update preserves the color when omitted. Recommendations are advisory, not automatically applied."
	webFuzzerTabID                    = "Existing tab ID returned as tabId by get/list tools or in tabIds by creation; copy it exactly. A tab name or group ID is not a tab ID."
	webFuzzerGroupID                  = "Existing group ID returned by create/get/list group tools; copy it exactly. Names do not identify groups. '0' denotes the root and is not a group."
	webFuzzerMemberIDs                = "Non-empty ordered list of existing tab IDs from list_web_fuzzer_tabs. IDs must be unique and non-empty; group IDs and missing tabs are errors."
	webFuzzerReadResult               = " Returns JSON in content[0].text with source='live-cache' and invalidItems diagnostics; nodes have kind='tab' or 'group' and stable IDs."
	webFuzzerColorOverviewDescription = " colorOverview covers ALL current groups, even on a filtered page: groupColorPalette, usedGroupColors, availableGroupColors, groupColorUsage (counts and group IDs/names), recommendedGroupColor and customGroupColorFormat. The recommendation uses an unused preset first, otherwise the least-used preset; a distinct custom color remains possible."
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

func init() {
	AddGlobalToolSet(webFuzzerToolSetName, WithModeTools(httpFuzzerTool), WithModeTools(webFuzzerTools),
		func(set *ToolSet) { set.instructions = webFuzzerInstructions })
}

func webFuzzerTools(mode ServerMode) ToolSetOption {
	return func(set *ToolSet) {
		register := func(name, description string, handler ToolHandlerWrapperFunc, write bool, options ...mcp.ToolOption) {
			tool := mcp.NewTool(name, options...)
			tool.Description = webFuzzerDescription(mode, name, description, write)
			WithTool(tool, handler)(set)
		}
		add := func(name, description string, handler ToolHandlerWrapperFunc, options ...mcp.ToolOption) {
			register(name, description, handler, false, options...)
		}
		mutate := func(name, description string, handler ToolHandlerWrapperFunc, options ...mcp.ToolOption) {
			options = append(options, webFuzzerRevisionOption(mode))
			if focus, ok := webFuzzerFocusOptions[name]; ok {
				options = append(options, mcp.WithBool("openFlag",
					mcp.Description(webFuzzerFocusNote(mode, name)),
					mcp.Default(mode != ModeHeadless && focus.byDefault)))
			}
			register(name, description, withWebFuzzerWrite(mode, handler), true, options...)
		}
		readContext := " Reads the current saved workspace and returns workspaceRevision. Closed configurations and execution history are excluded." + webFuzzerReadResult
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

		mutate("create_web_fuzzer_tabs", "Create one or more new tabs in display order. Returns tabIds and, when appending, groupId and groupName. Omit targetGroupId for root tabs. A supplied group must exist. New groups are created with create_web_fuzzer_group.", handleCreateWebFuzzerTabs,
			mcp.WithStructArray("tabs", []mcp.PropertyOption{mcp.Required(), webFuzzerNonEmptyArray, mcp.Description("One or more new request objects, in display order. Each requires request and isHttps; a single-tab call uses an array of length one.")}, webFuzzerNewTabOptions()...),
			mcp.WithString("targetGroupId", mcp.Description("Destination existing group ID from list_web_fuzzer_groups. Omit (or use '0') for root tabs. A missing group is an error; use create_web_fuzzer_group to create one.")))
		mutate("create_web_fuzzer_group", "Create one top-level group and return groupId, groupName and tabIds. Supply either tabIds for existing tabs or initialTabs for new ones. Moving the last tab out of a group removes that group.", handleCreateWebFuzzerGroup,
			mcp.WithString("groupName", mcp.Description(webFuzzerGroupNaming), mcp.Required(), mcp.MaxLength(yakit.WebFuzzerGroupNameMaxLength)),
			mcp.WithString("groupId", mcp.Description("Optional custom NEW group ID; normally omit to generate one. Must end with the literal suffix group, e.g. login-group. IDs present in current or saved configurations are rejected.")),
			mcp.WithString("color", mcp.Description(webFuzzerColorGuidance), mcp.Pattern(yakit.WebFuzzerGroupColorPattern())),
			mcp.WithBool("expand", mcp.Description("Initial group expansion state. Defaults to true."), mcp.Default(true)),
			mcp.WithStringArray("tabIds", mcp.Description("Non-empty, unique existing tab IDs in the desired member order. These tabs are moved, not copied. Mutually exclusive with initialTabs."), webFuzzerNonEmptyArray),
			mcp.WithStructArray("initialTabs", []mcp.PropertyOption{mcp.Description("Non-empty new request objects in member order; each requires request and isHttps. Supports the same execution settings as create_web_fuzzer_tabs. Mutually exclusive with tabIds."), webFuzzerNonEmptyArray}, webFuzzerNewTabOptions()...),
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
			mcp.WithNumber("sort", mcp.Description("Positive integer sort value within the current parent, not an insertion index and not a request to renumber siblings. Omit to preserve order; use set_web_fuzzer_group_tabs for an exact member order."), mcp.Min(1)))
		mutate("update_web_fuzzer_group", "Change group metadata without changing membership. Omitted fields are preserved.", handleUpdateWebFuzzerGroup,
			mcp.WithString("groupId", mcp.Description(webFuzzerGroupID), mcp.Required()), mcp.WithString("groupName", mcp.Description(webFuzzerGroupNaming), mcp.MaxLength(yakit.WebFuzzerGroupNameMaxLength)),
			mcp.WithString("color", mcp.Description(webFuzzerColorGuidance), mcp.Pattern(yakit.WebFuzzerGroupColorPattern())), mcp.WithBool("expand", mcp.Description("True expands the group, false collapses it; omission preserves its current state.")))
		mutate("set_web_fuzzer_group_tabs", "Replace a group's ENTIRE membership with the non-empty tabIds list, in exactly that order. Omitted former members move to the root; listed tabs move from their previous groups. Retained tabs keep their IDs and requests. Query all current members first. Empty source groups are removed. For incremental moves use move_web_fuzzer_tabs.", handleSetWebFuzzerGroupTabs,
			mcp.WithString("groupId", mcp.Description(webFuzzerGroupID), mcp.Required()), mcp.WithStringArray("tabIds", mcp.Description(webFuzzerMemberIDs), mcp.Required(), webFuzzerNonEmptyArray))
		mutate("move_web_fuzzer_tabs", "Move EXISTING tabs to an existing group, or targetGroupId='0' for the root, without copying requests. Append newly moved tabs in the supplied order; tabs already at the destination retain their position. Empty source groups are removed. Use set_web_fuzzer_group_tabs for replacement or reordering.", handleMoveWebFuzzerTabs,
			mcp.WithStringArray("tabIds", mcp.Description(webFuzzerMemberIDs), mcp.Required(), webFuzzerNonEmptyArray), mcp.WithString("targetGroupId", mcp.Description("Destination existing group ID, or the literal string 0 to ungroup into the root. A missing destination never creates a group."), mcp.Required()))
		mutate("close_web_fuzzer_tabs", "Close existing tabs and delete their saved configurations. Remove groups left empty and clean sequence references. Execution history is retained.", handleCloseWebFuzzerTabs,
			mcp.WithStringArray("tabIds", mcp.Description(webFuzzerMemberIDs), mcp.Required(), webFuzzerNonEmptyArray))
		mutate("delete_web_fuzzer_group", "Delete a group. Explicitly choose tabDisposition: ungroup keeps members at the root; close also closes them and deletes their saved configurations. Execution history is retained.", handleDeleteWebFuzzerGroup,
			mcp.WithString("groupId", mcp.Description(webFuzzerGroupID), mcp.Required()), mcp.WithString("tabDisposition", mcp.Description("Required with no default: ungroup deletes only the container and keeps members at the root; close deletes both the container and member configurations. Both retain execution history."), mcp.Required(), mcp.Enum("ungroup", "close")))
		pageOptions := []mcp.ToolOption{
			mcp.WithNumber("offset", mcp.Description("Number of saved items to skip. Defaults to zero."), mcp.Min(0)),
			mcp.WithNumber("limit", mcp.Description("Page size from 1 to 500. Defaults to 50."), mcp.Min(1), mcp.Max(500)),
		}
		group := mcp.WithString("groupId", mcp.Description(webFuzzerGroupID), mcp.Required())
		add("list_web_fuzzer_sequences", "List saved, nonempty Sequences in open groups. Returns items with groupId, groupName and stepCount, total and workspaceRevision. An empty view is not a saved Sequence.", handleReadWebFuzzerSequences(false), pageOptions...)
		add("get_web_fuzzer_sequence", "Read one group's saved Sequence in display order. Returns stepCount, steps (stepId, name, tabId, saved inheritCookies/inheritVariables) and workspaceRevision. Unbound drafts have draft=true and an empty tabId. A tab can appear more than once. An existing group with no saved steps returns an empty list.", handleReadWebFuzzerSequences(true), append(pageOptions, group)...)
		stepID := mcp.WithString("stepId", mcp.Description("Exact stepId from get_web_fuzzer_sequence. Each occurrence has its own ID."), mcp.Required())
		label := mcp.WithString("name", mcp.Description("Single-line display name, 1 to 20 UTF-16 code units."), mcp.MaxLength(20), mcp.Required())
		mutate("create_web_fuzzer_sequence_draft", "Create the first named, unbound draft in an existing group. Rejects an existing Sequence. Returns groupId, stepId and stepCount.", handleNewSequenceDraft(true), group, label)
		mutate("add_web_fuzzer_sequence_draft_step", "Append a named, unbound row to a saved Sequence. Returns groupId, stepId and stepCount.", handleNewSequenceDraft(false), group, label)
		mutate("move_web_fuzzer_sequence_draft_step", "Move one unbound draft within the group. Bound steps keep their relative order. Returns groupId, stepId and stepCount.", handleMoveSequenceDraft, group, stepID,
			mcp.WithString("beforeStepId", mcp.Description("Existing step in this group to place the draft before. Omit to move it to the end.")))
		mutate("remove_web_fuzzer_sequence_step", "Remove one occurrence by stepId. Removing the last step clears the Sequence. Tabs, group and history remain. Returns groupId, stepId and stepCount.", handleRemoveSequenceStep, group, stepID,
			mcp.WithBool("confirm", mcp.Description("Must be true to remove this step."), mcp.Required()))
		mutate("rename_web_fuzzer_sequence_step", "Rename one saved step. Its tab, order and settings stay unchanged. Returns groupId, stepId and stepCount.", handleRenameWebFuzzerSequenceStep, group, stepID, label)
		mutate("clear_web_fuzzer_sequence", "Remove all saved Sequence steps from one group. This discards step labels and settings. The group, tabs and history remain. Returns groupId.", handleClearWebFuzzerSequence, group,
			mcp.WithBool("confirm", mcp.Description("Must be true to confirm removal of every saved step in this group."), mcp.Required()))

		focus := handleWebFuzzerEditorRequired
		focusOptions := []mcp.ToolOption{group, mcp.WithString("stepId", mcp.Description("Saved step to select. Omit for the first step."))}
		if mode == ModeInteractive {
			focus = withWebFuzzerWrite(mode, handleFocusWebFuzzerSequence)
			focusOptions = append(focusOptions, webFuzzerRevisionOption(mode))
		}
		add("focus_web_fuzzer_sequence", "Show a saved Sequence and select one step in Yakit. Returns groupId, stepId, workspaceRevision and uiSync after the editor confirms selection. No HTTP request is sent.", focus, focusOptions...)

		execute := handleEngineWebFuzzerExecution(mode, false)
		if mode == ModeInteractive {
			execute = handleExecuteWebFuzzerTab
		}
		add("execute_web_fuzzer_tab", "Runs one saved tab. Interactive activates and executes it in Yakit. Headless captures saved settings and executes directly in the engine. Groups and Sequences are outside the scope of this tool. Returns JSON in content[0].text with taskId, tabId, executionId, elapsedMs, ok, reason and response counts. Completion alone does not mean every response succeeded. Each call starts a new execution. Headless timeout or client cancellation cancels the engine stream and returns available task IDs with an error. Already sent requests may have taken effect. Interactive timeout stops waiting and the UI task may continue.", execute,
			mcp.WithString("tabId", mcp.Description(webFuzzerTabID), mcp.Required()),
			mcp.WithString("expectedRevision", mcp.Description("Headless execution snapshot revision. Optional without an editor, required when sharing an editor. Interactive tab execution uses its live editor and does not accept this argument.")),
			mcp.WithNumber("minDelaySeconds", mcp.Description("Override delay for this execution only; supply both bounds with 0 <= min <= max. Omit both to use saved settings. Supported in both modes."), mcp.Min(0)),
			mcp.WithNumber("maxDelaySeconds", mcp.Description("Maximum random delay for this execution only; must be supplied together with minDelaySeconds. Both must be finite and 0 <= min <= max. Set both to 0 to disable delay without changing saved settings."), mcp.Min(0)),
			mcp.WithNumber("timeoutSeconds", mcp.Description("Execution timeout in seconds, 1-300, default 60. Headless cancels its engine stream at the deadline. Interactive stops waiting for the UI task, which may continue."), mcp.Default(60), mcp.Min(1), mcp.Max(300)),
			func(tool *mcp.Tool) {
				if mode == ModeInteractive {
					tool.InputSchema.Properties.Delete("expectedRevision")
				}
			})
		add("execute_web_fuzzer_sequence", "Execute a saved Sequence directly in the engine in step order, in either mode. Captures all settings after the editor handoff, then releases the editing lock before sending requests. Preserves cookie and variable inheritance. Every upstream response can produce a downstream execution. Returns executionId, workspaceRevision, counts, up to 10 response summaries and steps with stepId, tabId and taskIds. Use query_web_fuzzer_execution_result for each task. Unbound or invalid steps reject the entire call before sending. Timeout and client cancellation cancel the stream. Sent requests may already have taken effect.", handleEngineWebFuzzerExecution(mode, true),
			group, webFuzzerRevisionOption(mode),
			mcp.WithNumber("timeoutSeconds", mcp.Description("Whole execution deadline in seconds, 1-300, default 60. Cancels engine execution when reached."), mcp.Min(1), mcp.Max(300), mcp.Default(60)))
		mutate("set_web_fuzzer_sequence", "Create or replace the complete ordered Sequence in an existing group. Repeated tab IDs are allowed. Copy an existing stepId to retain its identity and settings, or omit it to create a new occurrence. Omitted old steps are removed. Tabs must belong to the group. Returns groupId and stepCount. Read get_web_fuzzer_sequence after saving to obtain generated IDs.", handleSetWebFuzzerSequence,
			group,
			mcp.WithStructArray("steps", []mcp.PropertyOption{mcp.Description("Nonempty ordered list of step occurrences."), mcp.Required(), webFuzzerNonEmptyArray},
				mcp.WithString("stepId", mcp.Description("Optional existing stepId from this group's saved Sequence.")),
				mcp.WithString("tabId", mcp.Description(webFuzzerTabID), mcp.Required()),
				mcp.WithString("name", mcp.Description("Optional display name, 1-20 UTF-16 code units. Preserves an existing label or defaults to Step N."), mcp.MaxLength(20)),
				mcp.WithBool("inheritCookies", mcp.Description("Inherit the previous response's cookies. Defaults to true for new steps.")),
				mcp.WithBool("inheritVariables", mcp.Description("Inherit variables extracted by the previous step. Defaults to true for new steps."))))
		add("query_web_fuzzer_execution_result", "Read persisted response metadata for a completed task without rerunning requests. Returns JSON in content[0].text with taskId, ok, reason, totalResponses/successResponses/failedResponses, returnedResponses and responses (responseId, ok, statusCode, durationMs, url, storedBytes). This is a limited prefix of responses, not a paginated full-body API. A missing task ID is an error.", handleQueryWebFuzzerExecutionResult,
			mcp.WithNumber("taskId", mcp.Description("Positive numeric ID of a completed task in this project."), mcp.Required(), mcp.Min(1)), mcp.WithNumber("limit", mcp.Description("Maximum response summaries to return in stored response ID order, 1-100; default 10. returnedResponses may be less than totalResponses. There is no cursor."), mcp.Default(10), mcp.Min(1), mcp.Max(100)))
	}
}

func webFuzzerNonEmptyArray(schema map[string]any) { schema["minItems"] = 1 }
