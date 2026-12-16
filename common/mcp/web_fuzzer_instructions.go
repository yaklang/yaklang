package mcp

import "strings"

// initialize describes only tools exposed by this server. Keep the groups in a
// stable order even when the client enables a single tool or a legacy alias.
func webFuzzerInstructions(mode ServerMode, active map[string]bool) string {
	var reads, edits []string
	enabled := make(map[webFuzzerToolKind]bool)
	for _, spec := range webFuzzerCatalog {
		if !active[spec.name] {
			continue
		}
		enabled[spec.kind] = true
		switch spec.kind {
		case webFuzzerWorkspaceRead, webFuzzerSequenceRead:
			reads = append(reads, spec.name)
		case webFuzzerWorkspaceEdit, webFuzzerSequenceEdit:
			edits = append(edits, spec.name)
		}
	}

	lines := []string{"Web Fuzzer (" + string(mode) + ")"}
	if enabled[webFuzzerStandaloneHTTP] {
		lines = append(lines, "Standalone HTTP — http_fuzzer sends the supplied request and returns individual responses. It "+
			"needs no editor and leaves workspace tabs unchanged.")
	}
	var workspace []string
	if len(reads) > 0 {
		workspace = append(workspace, "Read saved project data and workspaceRevision without flushing or focusing an editor — "+strings.Join(reads, ", "))
	}
	if len(edits) > 0 {
		workspace = append(workspace, "Edit saved data without sending HTTP requests — "+strings.Join(edits, ", "), webFuzzerWriteContract(mode))
	}
	if enabled[webFuzzerSequenceRead] || enabled[webFuzzerSequenceEdit] || enabled[webFuzzerSequenceFocus] || enabled[webFuzzerSequenceExecution] {
		workspace = append(workspace, "A group can have one saved Sequence. Each stepId identifies one occurrence of a tab. Tab "+
			"order and Sequence order are independent. Draft steps are unbound. Sequence edits never "+
			"execute steps or request focus.")
	}
	if enabled[webFuzzerSequenceFocus] {
		if mode == ModeInteractive {
			workspace = append(workspace, "focus_web_fuzzer_sequence requires an online editor and expectedRevision. It waits for the "+
				"selected step to be confirmed without executing it.")
		} else {
			workspace = append(workspace, "focus_web_fuzzer_sequence is unavailable in headless mode (INTERACTIVE_MODE_REQUIRED).")
		}
	}
	if enabled[webFuzzerTabExecution] {
		if mode == ModeInteractive {
			workspace = append(workspace, "execute_web_fuzzer_tab visibly activates one existing tab in Yakit and uses its live editor "+
				"settings. It returns taskId and counts and accepts no expectedRevision. Timeout stops waiting "+
				"and the UI task may continue.")
		} else {
			workspace = append(workspace, "execute_web_fuzzer_tab executes saved settings directly in the engine and returns taskId and "+
				"counts.")
		}
	}
	if enabled[webFuzzerSequenceExecution] {
		workspace = append(workspace, "execute_web_fuzzer_sequence runs saved steps in the engine. Check each stepId's status and "+
			"reason. Only operation=completed confirms every step completed. completed_with_skips includes "+
			"intentionally skipped steps. Missing results or failures return ok=false.")
	}
	if enabled[webFuzzerSequenceExecution] || (mode == ModeHeadless && enabled[webFuzzerTabExecution]) {
		workspace = append(workspace, "Engine execution — "+webFuzzerExecutionContract(mode))
	}
	if enabled[webFuzzerTabExecution] || enabled[webFuzzerSequenceExecution] {
		workspace = append(workspace, webFuzzerTaskProjectNote)
	}
	if len(workspace) > 0 {
		lines = append(lines, "Saved workspace", "- "+strings.Join(workspace, "\n- "))
	}
	if enabled[webFuzzerTaskHistory] {
		lines = append(lines, "Task history — query_web_fuzzer_execution_result reads a completed task by taskId without "+
			"bodies. It needs no editor, sends no requests and preserves focus.")
	}
	return strings.Join(lines, "\n")
}
