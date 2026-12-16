package mcp

import (
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

func init() {
	AddGlobalToolSet(webFuzzerToolSetName, WithModeTools(httpFuzzerTool), WithModeTools(webFuzzerTools),
		func(set *ToolSet) { set.instructions = webFuzzerInstructions })
}

func webFuzzerTools(mode ServerMode) ToolSetOption {
	return func(set *ToolSet) {
		register := func(name string, handler ToolHandlerWrapperFunc, options []mcp.ToolOption, write bool) {
			tool := mcp.NewTool(name, options...)
			tool.Description = webFuzzerDescription(mode, name, tool.Description, write)
			WithTool(tool, handler)(set)
		}
		add := func(name string, handler ToolHandlerWrapperFunc, options []mcp.ToolOption) {
			register(name, handler, options, false)
		}
		mutate := func(name string, handler ToolHandlerWrapperFunc, options []mcp.ToolOption) {
			options = append(options, webFuzzerRevisionOption(mode))
			if focus, ok := webFuzzerFocusOptions[name]; ok {
				options = append(options, mcp.WithBool("openFlag",
					mcp.Description(webFuzzerFocusNote(mode, name)),
					mcp.Default(mode != ModeHeadless && focus.byDefault)))
			}
			register(name, withWebFuzzerWrite(mode, handler), options, true)
		}
		add("get_web_fuzzer_workspace", handleReadWebFuzzerWorkspace(getWebFuzzerWorkspace), getWebFuzzerWorkspaceOptions())
		add(webFuzzerTabListName, handleReadWebFuzzerWorkspace(listWebFuzzerTabs), listWebFuzzerTabsOptions())
		add("get_web_fuzzer_tab", handleReadWebFuzzerWorkspace(getWebFuzzerTab), getWebFuzzerTabOptions())
		add(webFuzzerGroupListName, handleReadWebFuzzerWorkspace(listWebFuzzerGroups), listWebFuzzerGroupsOptions())
		add("get_web_fuzzer_group", handleReadWebFuzzerWorkspace(getWebFuzzerGroup), getWebFuzzerGroupOptions())

		add("list_web_fuzzer_sequences", handleReadWebFuzzerSequences(false), listWebFuzzerSequencesOptions())
		add("get_web_fuzzer_sequence", handleReadWebFuzzerSequences(true), getWebFuzzerSequenceOptions())

		mutate("create_web_fuzzer_tabs", handleCreateWebFuzzerTabs, createWebFuzzerTabsOptions())
		mutate("create_web_fuzzer_group", handleCreateWebFuzzerGroup, createWebFuzzerGroupOptions())
		mutate("update_web_fuzzer_tab", handleUpdateWebFuzzerTab, updateWebFuzzerTabOptions())
		mutate("update_web_fuzzer_group", handleUpdateWebFuzzerGroup, updateWebFuzzerGroupOptions())
		mutate("set_web_fuzzer_group_tabs", handleSetWebFuzzerGroupTabs, setWebFuzzerGroupTabsOptions())
		mutate("move_web_fuzzer_tabs", handleMoveWebFuzzerTabs, moveWebFuzzerTabsOptions())
		mutate("close_web_fuzzer_tabs", handleCloseWebFuzzerTabs, closeWebFuzzerTabsOptions())
		mutate("delete_web_fuzzer_group", handleDeleteWebFuzzerGroup, deleteWebFuzzerGroupOptions())

		mutate("create_web_fuzzer_sequence_draft", handleNewSequenceDraft(true), createWebFuzzerSequenceDraftOptions())
		mutate("add_web_fuzzer_sequence_draft_step", handleNewSequenceDraft(false), addWebFuzzerSequenceDraftStepOptions())
		mutate("move_web_fuzzer_sequence_draft_step", handleMoveSequenceDraft, moveWebFuzzerSequenceDraftStepOptions())
		mutate("remove_web_fuzzer_sequence_step", handleRemoveSequenceStep, removeWebFuzzerSequenceStepOptions())
		mutate("rename_web_fuzzer_sequence_step", handleRenameWebFuzzerSequenceStep, renameWebFuzzerSequenceStepOptions())
		mutate("clear_web_fuzzer_sequence", handleClearWebFuzzerSequence, clearWebFuzzerSequenceOptions())
		mutate("set_web_fuzzer_sequence", handleSetWebFuzzerSequence, setWebFuzzerSequenceOptions())

		focus := handleWebFuzzerEditorRequired
		focusOptions := focusWebFuzzerSequenceOptions()
		if mode == ModeInteractive {
			focus = withWebFuzzerWrite(mode, handleFocusWebFuzzerSequence)
			focusOptions = append(focusOptions, webFuzzerRevisionOption(mode))
		}
		add("focus_web_fuzzer_sequence", focus, focusOptions)

		tabOptions := executeWebFuzzerTabOptions()
		execute := handleEngineWebFuzzerExecution(mode, false)
		if mode == ModeInteractive {
			execute = handleExecuteWebFuzzerTab
		} else {
			tabOptions = append(tabOptions, webFuzzerRevisionOption(mode))
		}
		add("execute_web_fuzzer_tab", execute, tabOptions)

		add("execute_web_fuzzer_sequence", handleEngineWebFuzzerExecution(mode, true), append(executeWebFuzzerSequenceOptions(), webFuzzerRevisionOption(mode)))

		add("query_web_fuzzer_execution_result", handleQueryWebFuzzerExecutionResult, queryWebFuzzerExecutionResultOptions())
	}
}
