package mcp

import "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"

// Mode describes what the client can see. An interactive server can temporarily
// lose its editor, without changing its tools/list contract.
func webFuzzerDescription(mode ServerMode, name, description string, write bool) string {
	prefix := ""
	switch mode {
	case ModeInteractive:
		prefix = "Interactive mode. "
		switch {
		case name == "http_fuzzer":
			prefix += "This backend operation is independent of the shared Yakit editor. "
		case name == "execute_web_fuzzer_tab":
			prefix += "This action is visible to the user and requires a connected Yakit editor. "
		case name == "query_web_fuzzer_execution_result":
			prefix += "This reads saved task history without changing the user's active tab. "
		case write:
			prefix += "You and the user share the same Yakit workspace. Yakit saves pending edits before the change and reloads afterward. expectedRevision is required. A user edit can cause WORKSPACE_CHANGED with changedBy=user. If the editor is unavailable the edit is rejected. uiSync reports synced, timeout or failed. A refresh failure does not undo a committed edit. "
		default:
			prefix += "You and the user share the same Yakit workspace. The user can edit tabs between calls. This snapshot may exclude unsaved drafts. Its workspaceRevision is required for edits. "
		}
	case ModeHeadless:
		prefix = "Headless mode. "
		switch {
		case name == "execute_web_fuzzer_tab":
			return prefix + "Unavailable in this mode. This action requires an interactive Yakit editor."
		case name == "http_fuzzer", name == "query_web_fuzzer_execution_result":
			prefix += "This operation runs without a Yakit window. "
		case write:
			prefix += "Changes are saved in the project database. Without an editor, uiSync is not_attached. expectedRevision is optional for standalone edits and protects against stale writes. A shared editor requires a revision and synchronizes without a focus request. "
		default:
			prefix += "This reads the project database without opening a Yakit window. The returned workspaceRevision can protect a later edit against concurrent changes. "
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
