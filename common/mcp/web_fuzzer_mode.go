package mcp

import (
	"strings"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

// Clients receive this once at initialization. Keep per-tool descriptions
// self-contained as some clients only display tools/list.
func webFuzzerInstructions(mode ServerMode, active map[string]bool) string {
	lines := []string{"Web Fuzzer (" + string(mode) + ")"}
	if active["http_fuzzer"] {
		lines = append(lines, "Standalone HTTP — http_fuzzer sends the supplied request immediately and returns individual responses. It leaves workspace tabs unchanged.")
	}
	var workspace []string
	for name := range active {
		switch name {
		case "http_fuzzer", "execute_web_fuzzer_tab", "query_web_fuzzer_execution_result",
			"list_web_fuzzer_sequences", "get_web_fuzzer_sequence", "rename_web_fuzzer_sequence_step", "clear_web_fuzzer_sequence":
			continue
		}
		text := "Tab and group changes save drafts without sending HTTP requests. Group order is independent of Sequence steps."
		if active["get_web_fuzzer_workspace"] {
			text = "get_web_fuzzer_workspace shows the saved tree. " + text
		}
		if mode == ModeInteractive {
			text += " The user shares this workspace in Yakit. On WORKSPACE_CHANGED, read the latest state and review the user's changes before editing again."
		} else {
			text += " Changes persist in the project without opening a window."
		}
		workspace = append(workspace, text)
		break
	}
	if active["list_web_fuzzer_sequences"] || active["get_web_fuzzer_sequence"] || active["rename_web_fuzzer_sequence_step"] || active["clear_web_fuzzer_sequence"] {
		workspace = append(workspace, "Each group can have one saved Sequence. A stepId identifies one occurrence of a tab. Sequence metadata changes never send requests or change group membership.")
	}
	if active["execute_web_fuzzer_tab"] {
		if mode == ModeInteractive {
			workspace = append(workspace, "execute_web_fuzzer_tab visibly activates and sends one existing tab in Yakit and returns a taskId and counts. It does not run a group or Sequence.")
		} else {
			workspace = append(workspace, "execute_web_fuzzer_tab is unavailable in headless mode. There is no automatic fallback.")
		}
	}
	if active["query_web_fuzzer_execution_result"] {
		workspace = append(workspace, "query_web_fuzzer_execution_result reads a completed task by taskId and returns response metadata without bodies. It sends no requests.")
	}
	if len(workspace) > 0 {
		lines = append(lines, "Saved workspace", "- "+strings.Join(workspace, "\n- "))
	}
	return strings.Join(lines, "\n")
}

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
	case "execute_web_fuzzer_tab":
		if mode == ModeHeadless {
			return prefix + "Tab execution. Unavailable in this mode (INTERACTIVE_MODE_REQUIRED). A connected Yakit editor is required."
		}
		prefix += "Tab execution. "
	case "query_web_fuzzer_execution_result":
		prefix += "Task history. Reading a task leaves the active tab unchanged. "
	default:
		if write {
			prefix += "Workspace edit. "
			switch mode {
			case ModeInteractive:
				prefix += "Yakit saves pending user edits before the change and reloads afterward. A connected editor and expectedRevision are required. On WORKSPACE_CHANGED, re-read the workspace and review any user edits (changedBy=user). A uiSync timeout or failure does not undo a persisted edit. "
			case ModeHeadless:
				prefix += "Without an editor, expectedRevision is optional and uiSync is not_attached. A shared editor requires a revision and synchronizes without taking focus. "
			}
		} else {
			prefix += "Workspace read. "
			if mode == ModeInteractive {
				prefix += "The user may have unsaved changes in Yakit. Edits require the latest workspaceRevision as expectedRevision. "
			}
		}
	}
	return prefix + description + webFuzzerExampleDescription(name, write && mode == ModeInteractive)
}

func webFuzzerRevisionOption(mode ServerMode) mcp.ToolOption {
	const token = "Opaque workspaceRevision from the latest workspace read or successful edit."
	if mode == ModeInteractive {
		return mcp.WithString("expectedRevision", mcp.Description(token), mcp.Required())
	}
	return mcp.WithString("expectedRevision", mcp.Description(token+" Optional unless an editor is attached."))
}

func webFuzzerFocusOption(mode ServerMode, focus bool) mcp.ToolOption {
	description := "Focus the affected tab in Yakit. Turning this off preserves the current selection when possible and still synchronizes the workspace."
	if mode == ModeHeadless {
		description = "Ignored in headless mode. This edit never requests editor focus."
		focus = false
	}
	return mcp.WithBool("openFlag", mcp.Description(description), mcp.Default(focus))
}
