package mcp

import (
	"strconv"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

// A headless endpoint can share an engine with an interactive endpoint. Editor
// presence controls the handoff, while server mode controls focus and execution.
func webFuzzerWriteContract(mode ServerMode) string {
	var editor string
	switch mode {
	case ModeInteractive:
		editor = "A connected Yakit editor and expectedRevision are required. Yakit locks editing, saves " +
			"pending changes and reloads after commit. "
	case ModeHeadless:
		editor = "Standalone edits allow omitting expectedRevision and return uiSync=not_attached. A shared " +
			"editor requires expectedRevision and participates in locking, saving and reloading. Headless " +
			"edits never request focus. Writes are blocked while an Interactive server requires a " +
			"disconnected editor. "
	default:
		return ""
	}
	return editor + "Use workspaceRevision as expectedRevision. WORKSPACE_EDITOR_UNAVAILABLE means a required " +
		"editor is missing. " +
		"WORKSPACE_CHANGED rejects the edit. Re-read the snapshot and review changes (changedBy=user " +
		"or mcp). " +
		"If persisted=true, the edit is committed. Report uiSync=timeout or failed separately and do not repeat the edit."
}

// Clients without resource support still need the mode contract in tools/list.
func (spec webFuzzerToolSpec) description(mode ServerMode, description string, includeRevision bool) string {
	prefix := ""
	switch mode {
	case ModeInteractive:
		prefix = "Interactive mode. "
	case ModeHeadless:
		prefix = "Headless mode. "
	}
	switch spec.kind {
	case webFuzzerStandaloneHTTP:
		prefix += "Standalone HTTP. No tab or editor is needed. "
	case webFuzzerSequenceFocus:
		if mode == ModeHeadless {
			return prefix + "Sequence focus. Unavailable in this mode (INTERACTIVE_MODE_REQUIRED). No request is sent."
		}
		prefix += "Sequence focus. Requires a connected editor and expectedRevision. A missing editor returns " +
			"WORKSPACE_EDITOR_UNAVAILABLE. Unconfirmed selection returns SEQUENCE_FOCUS_FAILED. "
	case webFuzzerTabExecution:
		prefix += "Tab execution. "
		switch mode {
		case ModeHeadless:
			prefix += "Runs in the engine using saved tab settings. "
			description += " " + webFuzzerExecutionContract(mode)
		case ModeInteractive:
			prefix += "Activates the tab in Yakit and uses live editor settings without a revision check. No " +
				"expectedRevision argument. Without a connected editor, the server returns " +
				"WORKSPACE_EDITOR_UNAVAILABLE. Timeout stops waiting and the UI task may continue. "
		}
	case webFuzzerSequenceExecution:
		prefix += "Sequence execution. Runs in the engine. "
		description += " " + webFuzzerExecutionContract(mode)
	case webFuzzerTaskHistory:
		prefix += "Task history. No editor is needed. Reading a task leaves the active tab unchanged. "
	case webFuzzerWorkspaceEdit, webFuzzerSequenceEdit:
		prefix += "Workspace edit. "
		description += " Returns persisted, workspaceRevision and uiSync. No HTTP request is sent."
		if mode != "" {
			description += "\n" + spec.focusNote(mode) + webFuzzerWriteContract(mode)
		}
	case webFuzzerWorkspaceRead, webFuzzerSequenceRead:
		prefix += "Workspace read. No editor is needed. Reads use the saved project snapshot without flushing " +
			"pending edits or changing focus. "
	}
	if spec.kind == webFuzzerTabExecution || spec.kind == webFuzzerSequenceExecution {
		description += " " + webFuzzerTaskProjectNote
	}
	return prefix + description + webFuzzerExampleDescription(spec.name, includeRevision)
}

const webFuzzerTaskProjectNote = "Task IDs belong to the original project. If projectChanged=true, return to that project " +
	"before reading task history."

func webFuzzerExecutionContract(mode ServerMode) string {
	var requirement string
	switch mode {
	case ModeHeadless:
		requirement = "expectedRevision is optional without an editor and required with a shared editor. "
	case ModeInteractive:
		requirement = "A connected editor and expectedRevision are required. A missing editor returns " +
			"WORKSPACE_EDITOR_UNAVAILABLE. "
	}
	return requirement + "A connected editor flushes pending changes and releases the edit lock before execution. Only " +
		"saved settings are captured. " +
		"WORKSPACE_CHANGED rejects stale state before sending. Re-read workspaceRevision and check " +
		"changedBy=user or mcp. WORKSPACE_SYNC_FAILED means execution did not start. " +
		"Execution does not request focus or stream results into Yakit. Timeout cancels the engine " +
		"stream. A client cancellation notification alone does not stop it."
}

func webFuzzerRevisionOption(mode ServerMode) mcp.ToolOption {
	const token = "Opaque workspaceRevision from the latest workspace read or successful edit. A stale value " +
		"rejects the operation."
	if mode == ModeInteractive {
		return mcp.WithString("expectedRevision", mcp.Description(token), mcp.Required())
	}
	return mcp.WithString("expectedRevision", mcp.Description(token+" Optional unless an editor is attached."))
}

func (spec webFuzzerToolSpec) focusNote(mode ServerMode) string {
	focus := spec.focus
	if focus == nil {
		return "No focus request. "
	}
	if mode == ModeHeadless {
		return "openFlag is ignored. "
	}
	return "openFlag defaults to " + strconv.FormatBool(focus.byDefault) + ". True requests focus on " + focus.target + ". False preserves selection when possible. "
}
