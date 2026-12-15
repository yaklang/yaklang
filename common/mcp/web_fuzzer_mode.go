package mcp

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

// initialize describes only tools exposed by this server. Keep the groups in a
// stable order even when the client enables a single tool or a legacy alias.
func webFuzzerInstructions(mode ServerMode, active map[string]bool) string {
	lines := []string{"Web Fuzzer (" + string(mode) + ")"}
	if active["http_fuzzer"] {
		lines = append(lines, "Standalone HTTP — http_fuzzer sends the supplied request and returns individual responses. It needs no editor and leaves workspace tabs unchanged.")
	}
	var workspace []string
	addGroup := func(summary string, names ...string) bool {
		var enabled []string
		for _, name := range names {
			if active[name] {
				enabled = append(enabled, name)
			}
		}
		if len(enabled) == 0 {
			return false
		}
		workspace = append(workspace, summary+" — "+strings.Join(enabled, ", "))
		return true
	}

	addGroup("Read saved project data and workspaceRevision without flushing or focusing an editor",
		"get_web_fuzzer_workspace", "list_web_fuzzer_tabs", "get_web_fuzzer_tab",
		"list_web_fuzzer_groups", "get_web_fuzzer_group",
		"list_web_fuzzer_sequences", "get_web_fuzzer_sequence")
	if addGroup("Edit saved data without sending HTTP requests",
		"create_web_fuzzer_tabs", "create_web_fuzzer_group", "update_web_fuzzer_tab", "update_web_fuzzer_group",
		"set_web_fuzzer_group_tabs", "move_web_fuzzer_tabs", "close_web_fuzzer_tabs", "delete_web_fuzzer_group",
		"create_web_fuzzer_sequence_draft", "add_web_fuzzer_sequence_draft_step", "move_web_fuzzer_sequence_draft_step", "remove_web_fuzzer_sequence_step",
		"rename_web_fuzzer_sequence_step", "clear_web_fuzzer_sequence", "set_web_fuzzer_sequence") {
		workspace = append(workspace, webFuzzerWriteContract(mode))
	}
	for name, enabled := range active {
		if !enabled || !strings.Contains(name, "_web_fuzzer_sequence") {
			continue
		}
		workspace = append(workspace, "A group can have one saved Sequence. Each stepId identifies one occurrence of a tab. Tab order and Sequence order are independent. Draft steps are unbound. Sequence edits never execute steps or request focus.")
		break
	}
	if active["focus_web_fuzzer_sequence"] {
		if mode == ModeInteractive {
			workspace = append(workspace, "focus_web_fuzzer_sequence requests editor selection only and requires expectedRevision.")
		} else {
			workspace = append(workspace, "focus_web_fuzzer_sequence is unavailable in headless mode (INTERACTIVE_MODE_REQUIRED).")
		}
	}
	if active["execute_web_fuzzer_tab"] {
		if mode == ModeInteractive {
			workspace = append(workspace, "execute_web_fuzzer_tab visibly activates one existing tab in a connected Yakit editor and returns a taskId and counts. It cannot run a group or Sequence.")
		} else {
			workspace = append(workspace, "execute_web_fuzzer_tab executes saved settings directly in the engine without an editor and returns taskId and counts. A connected editor participates in snapshot handoff. Timeout cancels the stream.")
		}
	}
	if active["execute_web_fuzzer_sequence"] {
		workspace = append(workspace, "execute_web_fuzzer_sequence captures the saved ordered steps and executes HTTPFuzzerSequence in the engine. Returns a separate taskIds list for each stepId, preserving repeated tabs and inherited cookies/variables.")
	}
	if len(workspace) > 0 {
		lines = append(lines, "Saved workspace", "- "+strings.Join(workspace, "\n- "))
	}
	if active["query_web_fuzzer_execution_result"] {
		lines = append(lines, "Task history — query_web_fuzzer_execution_result reads a completed task by taskId without bodies. It needs no editor, sends no requests and preserves focus.")
	}
	return strings.Join(lines, "\n")
}

// A headless endpoint can share an engine with an interactive endpoint. Editor
// presence controls the handoff, while server mode controls focus and execution.
func webFuzzerWriteContract(mode ServerMode) string {
	var editor string
	switch mode {
	case ModeInteractive:
		editor = "A connected Yakit editor and expectedRevision are required. Yakit locks editing, saves pending changes and reloads after commit. "
	case ModeHeadless:
		editor = "With no editor, expectedRevision is optional and uiSync is not_attached. A shared editor requires expectedRevision and participates in locking, saving and reloading. Headless edits never request focus. "
	default:
		return ""
	}
	return editor + "Use workspaceRevision as expectedRevision. WORKSPACE_EDITOR_UNAVAILABLE means a required editor is missing. " +
		"WORKSPACE_CHANGED rejects the edit. Re-read the snapshot and review changes (changedBy=user or mcp). " +
		"If persisted=true, uiSync=timeout or failed does not undo the commit."
}

// Clients that skip initialize.instructions still need the mode contract in tools/list.
func webFuzzerDescription(mode ServerMode, name, description string, write bool) string {
	prefix := ""
	switch mode {
	case ModeInteractive:
		prefix = "Interactive mode. "
	case ModeHeadless:
		prefix = "Headless mode. "
	}
	switch name {
	case "http_fuzzer":
		prefix += "Standalone HTTP. No tab or editor is needed. "
	case "focus_web_fuzzer_sequence":
		if mode == ModeHeadless {
			return prefix + "Sequence focus. Unavailable in this mode (INTERACTIVE_MODE_REQUIRED). No request is sent."
		}
		prefix += "Sequence focus. Requires a connected editor and expectedRevision. A missing editor returns WORKSPACE_EDITOR_UNAVAILABLE. "
	case "execute_web_fuzzer_tab":
		if mode == ModeHeadless {
			return prefix + "Tab execution. Runs in the engine without an editor. " + description + " " + webFuzzerExecutionContract(mode) + webFuzzerExampleDescription(name, false)
		}
		prefix += "Tab execution. Without a connected editor, the server returns WORKSPACE_EDITOR_UNAVAILABLE. "
	case "execute_web_fuzzer_sequence":
		prefix += "Sequence execution. Runs in the engine. "
		description += " " + webFuzzerExecutionContract(mode)
	case "query_web_fuzzer_execution_result":
		prefix += "Task history. No editor is needed. Reading a task leaves the active tab unchanged. "
	default:
		if write {
			prefix += "Workspace edit. "
			description += " Returns persisted, workspaceRevision and uiSync. No HTTP request is sent."
			if mode != "" {
				description += "\n" + webFuzzerFocusNote(mode, name) + webFuzzerWriteContract(mode)
			}
		} else {
			prefix += "Workspace read. No editor is needed. Reads use the saved project snapshot without flushing pending edits or changing focus. "
		}
	}
	return prefix + description + webFuzzerExampleDescription(name, (write || name == "focus_web_fuzzer_sequence" || name == "execute_web_fuzzer_sequence") && mode == ModeInteractive)
}

func webFuzzerExecutionContract(mode ServerMode) string {
	requirement := "expectedRevision is optional without an editor and required when an editor is attached. "
	if mode == ModeInteractive {
		requirement = "A connected editor and expectedRevision are required. "
	}
	return requirement + "Capture follows the workspace editor handoff. WORKSPACE_CHANGED rejects stale state before sending. Re-read workspaceRevision and review changedBy=user or mcp. WORKSPACE_EDITOR_UNAVAILABLE means the required editor is missing. The editing lock is released before execution. Engine execution uses the captured configuration and does not request focus. Results are available through the returned task IDs."
}

func webFuzzerRevisionOption(mode ServerMode) mcp.ToolOption {
	const token = "Opaque workspaceRevision from the latest workspace read or successful edit. A stale value rejects the edit."
	if mode == ModeInteractive {
		return mcp.WithString("expectedRevision", mcp.Description(token), mcp.Required())
	}
	return mcp.WithString("expectedRevision", mcp.Description(token+" Optional unless an editor is attached."))
}

// Only these seven edits accept openFlag. The same defaults and focus targets
// are published in the tool description and the parameter schema.
var webFuzzerFocusOptions = map[string]struct {
	byDefault bool
	target    string
}{
	"create_web_fuzzer_tabs":    {true, "the first new tab"},
	"create_web_fuzzer_group":   {true, "the first group member"},
	"update_web_fuzzer_tab":     {false, "the updated tab"},
	"update_web_fuzzer_group":   {false, "the group, keeping its current member or view when possible"},
	"set_web_fuzzer_group_tabs": {false, "the first requested member"},
	"move_web_fuzzer_tabs":      {false, "the first tab that actually moved"},
	"delete_web_fuzzer_group":   {false, "the first ungrouped tab, if any"},
}

func webFuzzerFocusNote(mode ServerMode, name string) string {
	focus, ok := webFuzzerFocusOptions[name]
	if !ok {
		return "No focus request. "
	}
	if mode == ModeHeadless {
		return "openFlag is ignored. "
	}
	return "openFlag defaults to " + strconv.FormatBool(focus.byDefault) + ". True requests focus on " + focus.target + ". False preserves selection when possible. "
}
