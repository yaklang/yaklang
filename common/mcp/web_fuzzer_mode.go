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
			workspace = append(workspace, "focus_web_fuzzer_sequence requires an online editor and expectedRevision. It waits for the selected step to be confirmed without executing it.")
		} else {
			workspace = append(workspace, "focus_web_fuzzer_sequence is unavailable in headless mode (INTERACTIVE_MODE_REQUIRED).")
		}
	}
	if active["execute_web_fuzzer_tab"] {
		if mode == ModeInteractive {
			workspace = append(workspace, "execute_web_fuzzer_tab visibly activates one existing tab in Yakit and uses its live editor settings. It returns taskId and counts and accepts no expectedRevision. Timeout stops waiting and the UI task may continue.")
		} else {
			workspace = append(workspace, "execute_web_fuzzer_tab executes saved settings directly in the engine and returns taskId and counts.")
		}
	}
	if active["execute_web_fuzzer_sequence"] {
		workspace = append(workspace, "execute_web_fuzzer_sequence runs saved steps in the engine. Check each stepId's status and reason. Only operation=completed confirms every step completed. completed_with_skips includes intentionally skipped steps. Missing results or failures return ok=false.")
	}
	if active["execute_web_fuzzer_sequence"] || (mode == ModeHeadless && active["execute_web_fuzzer_tab"]) {
		workspace = append(workspace, "Engine execution — "+webFuzzerExecutionContract(mode))
	}
	if active["execute_web_fuzzer_tab"] || active["execute_web_fuzzer_sequence"] {
		workspace = append(workspace, webFuzzerTaskProjectNote)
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
		editor = "Standalone edits allow omitting expectedRevision and return uiSync=not_attached. A shared editor requires expectedRevision and participates in locking, saving and reloading. Headless edits never request focus. Writes are blocked while an Interactive server requires a disconnected editor. "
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
		prefix += "Sequence focus. Requires a connected editor and expectedRevision. A missing editor returns WORKSPACE_EDITOR_UNAVAILABLE. Unconfirmed selection returns SEQUENCE_FOCUS_FAILED. "
	case "execute_web_fuzzer_tab":
		prefix += "Tab execution. "
		switch mode {
		case ModeHeadless:
			prefix += "Runs in the engine using saved tab settings. "
			description += " " + webFuzzerExecutionContract(mode)
		case ModeInteractive:
			prefix += "Activates the tab in Yakit and uses live editor settings without a revision check. No expectedRevision argument. Without a connected editor, the server returns WORKSPACE_EDITOR_UNAVAILABLE. Timeout stops waiting and the UI task may continue. "
		}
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
	if name == "execute_web_fuzzer_tab" || name == "execute_web_fuzzer_sequence" {
		description += " " + webFuzzerTaskProjectNote
	}
	return prefix + description + webFuzzerExampleDescription(name, (write || name == "focus_web_fuzzer_sequence" || name == "execute_web_fuzzer_sequence") && mode == ModeInteractive)
}

const webFuzzerTaskProjectNote = "Task IDs belong to the original project. If projectChanged=true, return to that project before reading task history."

func webFuzzerExecutionContract(mode ServerMode) string {
	var requirement string
	switch mode {
	case ModeHeadless:
		requirement = "expectedRevision is optional without an editor and required with a shared editor. "
	case ModeInteractive:
		requirement = "A connected editor and expectedRevision are required. A missing editor returns WORKSPACE_EDITOR_UNAVAILABLE. "
	}
	return requirement + "A connected editor flushes pending changes and releases the edit lock before execution. Only saved settings are captured. " +
		"WORKSPACE_CHANGED rejects stale state before sending. Re-read workspaceRevision and check changedBy=user or mcp. WORKSPACE_SYNC_FAILED means execution did not start. " +
		"Execution does not request focus or stream results into Yakit. Timeout cancels the engine stream. A client cancellation notification alone does not stop it."
}

func webFuzzerRevisionOption(mode ServerMode) mcp.ToolOption {
	const token = "Opaque workspaceRevision from the latest workspace read or successful edit. A stale value rejects the operation."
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
