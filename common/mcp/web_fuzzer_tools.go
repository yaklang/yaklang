package mcp

import "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"

type webFuzzerToolKind uint8

const (
	webFuzzerStandaloneHTTP webFuzzerToolKind = iota
	webFuzzerWorkspaceRead
	webFuzzerWorkspaceEdit
	webFuzzerSequenceRead
	webFuzzerSequenceEdit
	webFuzzerSequenceFocus
	webFuzzerTabExecution
	webFuzzerSequenceExecution
	webFuzzerTaskHistory
)

type webFuzzerFocus struct {
	byDefault bool
	target    string
}

type webFuzzerToolSpec struct {
	name    string
	kind    webFuzzerToolKind
	options func() []mcp.ToolOption
	handler ToolHandlerWrapperFunc // resolve supplies the engine handlers.
	focus   *webFuzzerFocus
}

// Registration and initialize.instructions share this order. Each binding
// builds fresh options so the neutral catalog and both modes stay independent.
var webFuzzerCatalog = []webFuzzerToolSpec{
	{
		name: "http_fuzzer", kind: webFuzzerStandaloneHTTP,
		options: httpFuzzerOptions,
		handler: handleHTTPFuzzer,
	},

	{
		name: "get_web_fuzzer_workspace", kind: webFuzzerWorkspaceRead,
		options: getWebFuzzerWorkspaceOptions,
		handler: handleReadWebFuzzerWorkspace(getWebFuzzerWorkspace),
	},
	{
		name: webFuzzerTabListName, kind: webFuzzerWorkspaceRead,
		options: listWebFuzzerTabsOptions,
		handler: handleReadWebFuzzerWorkspace(listWebFuzzerTabs),
	},
	{
		name: "get_web_fuzzer_tab", kind: webFuzzerWorkspaceRead,
		options: getWebFuzzerTabOptions,
		handler: handleReadWebFuzzerWorkspace(getWebFuzzerTab),
	},
	{
		name: webFuzzerGroupListName, kind: webFuzzerWorkspaceRead,
		options: listWebFuzzerGroupsOptions,
		handler: handleReadWebFuzzerWorkspace(listWebFuzzerGroups),
	},
	{
		name: "get_web_fuzzer_group", kind: webFuzzerWorkspaceRead,
		options: getWebFuzzerGroupOptions,
		handler: handleReadWebFuzzerWorkspace(getWebFuzzerGroup),
	},

	{
		name: "list_web_fuzzer_sequences", kind: webFuzzerSequenceRead,
		options: listWebFuzzerSequencesOptions,
		handler: handleReadWebFuzzerSequences(false),
	},
	{
		name: "get_web_fuzzer_sequence", kind: webFuzzerSequenceRead,
		options: getWebFuzzerSequenceOptions,
		handler: handleReadWebFuzzerSequences(true),
	},

	{
		name: "create_web_fuzzer_tabs", kind: webFuzzerWorkspaceEdit,
		options: createWebFuzzerTabsOptions,
		handler: handleCreateWebFuzzerTabs,
		focus:   &webFuzzerFocus{byDefault: true, target: "the first new tab"},
	},
	{
		name: "create_web_fuzzer_group", kind: webFuzzerWorkspaceEdit,
		options: createWebFuzzerGroupOptions,
		handler: handleCreateWebFuzzerGroup,
		focus:   &webFuzzerFocus{byDefault: true, target: "the first group member"},
	},
	{
		name: "update_web_fuzzer_tab", kind: webFuzzerWorkspaceEdit,
		options: updateWebFuzzerTabOptions,
		handler: handleUpdateWebFuzzerTab,
		focus:   &webFuzzerFocus{byDefault: false, target: "the updated tab"},
	},
	{
		name: "update_web_fuzzer_group", kind: webFuzzerWorkspaceEdit,
		options: updateWebFuzzerGroupOptions,
		handler: handleUpdateWebFuzzerGroup,
		focus:   &webFuzzerFocus{byDefault: false, target: "the group, keeping its current member or view when possible"},
	},
	{
		name: "set_web_fuzzer_group_tabs", kind: webFuzzerWorkspaceEdit,
		options: setWebFuzzerGroupTabsOptions,
		handler: handleSetWebFuzzerGroupTabs,
		focus:   &webFuzzerFocus{byDefault: false, target: "the first requested member"},
	},
	{
		name: "move_web_fuzzer_tabs", kind: webFuzzerWorkspaceEdit,
		options: moveWebFuzzerTabsOptions,
		handler: handleMoveWebFuzzerTabs,
		focus:   &webFuzzerFocus{byDefault: false, target: "the first tab that actually moved"},
	},
	{
		name: "close_web_fuzzer_tabs", kind: webFuzzerWorkspaceEdit,
		options: closeWebFuzzerTabsOptions,
		handler: handleCloseWebFuzzerTabs,
	},
	{
		name: "delete_web_fuzzer_group", kind: webFuzzerWorkspaceEdit,
		options: deleteWebFuzzerGroupOptions,
		handler: handleDeleteWebFuzzerGroup,
		focus:   &webFuzzerFocus{byDefault: false, target: "the first ungrouped tab, if any"},
	},

	{
		name: "create_web_fuzzer_sequence_draft", kind: webFuzzerSequenceEdit,
		options: createWebFuzzerSequenceDraftOptions,
		handler: handleNewSequenceDraft(true),
	},
	{
		name: "add_web_fuzzer_sequence_draft_step", kind: webFuzzerSequenceEdit,
		options: addWebFuzzerSequenceDraftStepOptions,
		handler: handleNewSequenceDraft(false),
	},
	{
		name: "move_web_fuzzer_sequence_draft_step", kind: webFuzzerSequenceEdit,
		options: moveWebFuzzerSequenceDraftStepOptions,
		handler: handleMoveSequenceDraft,
	},
	{
		name: "remove_web_fuzzer_sequence_step", kind: webFuzzerSequenceEdit,
		options: removeWebFuzzerSequenceStepOptions,
		handler: handleRemoveSequenceStep,
	},
	{
		name: "rename_web_fuzzer_sequence_step", kind: webFuzzerSequenceEdit,
		options: renameWebFuzzerSequenceStepOptions,
		handler: handleRenameWebFuzzerSequenceStep,
	},
	{
		name: "clear_web_fuzzer_sequence", kind: webFuzzerSequenceEdit,
		options: clearWebFuzzerSequenceOptions,
		handler: handleClearWebFuzzerSequence,
	},
	{
		name: "set_web_fuzzer_sequence", kind: webFuzzerSequenceEdit,
		options: setWebFuzzerSequenceOptions,
		handler: handleSetWebFuzzerSequence,
	},

	{
		name: "focus_web_fuzzer_sequence", kind: webFuzzerSequenceFocus,
		options: focusWebFuzzerSequenceOptions,
		handler: handleFocusWebFuzzerSequence,
	},

	{
		name: "execute_web_fuzzer_tab", kind: webFuzzerTabExecution,
		options: executeWebFuzzerTabOptions,
		handler: handleExecuteWebFuzzerTab,
	},

	{
		name: "execute_web_fuzzer_sequence", kind: webFuzzerSequenceExecution,
		options: executeWebFuzzerSequenceOptions,
	},

	{
		name: "query_web_fuzzer_execution_result", kind: webFuzzerTaskHistory,
		options: queryWebFuzzerExecutionResultOptions,
		handler: handleQueryWebFuzzerExecutionResult,
	},
}

func init() {
	AddGlobalToolSet(webFuzzerToolSetName, WithModeTools(webFuzzerTools),
		func(set *ToolSet) { set.instructions = webFuzzerInstructions })
}

func webFuzzerTools(mode ServerMode) ToolSetOption {
	return func(set *ToolSet) {
		for _, spec := range webFuzzerCatalog {
			spec.bind(mode)(set)
		}
	}
}

// Choose the handler and revision contract together. Only interactive
// tab execution uses live settings instead of a saved snapshot.
func (spec webFuzzerToolSpec) resolve(mode ServerMode) (handler ToolHandlerWrapperFunc, acceptsRevision bool) {
	switch spec.kind {
	case webFuzzerWorkspaceEdit, webFuzzerSequenceEdit:
		return withWebFuzzerWrite(mode, spec.handler), true
	case webFuzzerSequenceFocus:
		if mode != ModeInteractive {
			return handleWebFuzzerEditorRequired, false
		}
		return withWebFuzzerWrite(mode, spec.handler), true
	case webFuzzerTabExecution:
		if mode != ModeInteractive {
			return handleEngineWebFuzzerExecution(mode, false), true
		}
	case webFuzzerSequenceExecution:
		return handleEngineWebFuzzerExecution(mode, true), true
	}
	return spec.handler, false
}

func (spec webFuzzerToolSpec) bind(mode ServerMode) ToolSetOption {
	handler, acceptsRevision := spec.resolve(mode)
	options := spec.options()
	if acceptsRevision {
		options = append(options, webFuzzerRevisionOption(mode))
	}
	if spec.focus != nil {
		options = append(options, mcp.WithBool("openFlag",
			mcp.Description(spec.focusNote(mode)),
			mcp.Default(mode != ModeHeadless && spec.focus.byDefault)))
	}
	tool := mcp.NewTool(spec.name, options...)
	tool.Description = spec.description(mode, tool.Description, mode == ModeInteractive && acceptsRevision)
	return WithTool(tool, handler)
}
