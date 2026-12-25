package reactloops

import (
	"regexp"
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
)

// Only an explicit restriction at the start of the original request selects
// this projection. A page, a skill or a previous turn cannot select it.
var mcpOnlyRequest = regexp.MustCompile(`(?i)^(?:请\s*)?(?:只用|只使用|只能用|只允许使用|仅用|仅使用|限用|only use\s+|use only\s+)\s*([^\r\n，,。:：]{1,80}?)\s+MCP(?:[，,。.:：\s]|$)`)

func (r *ReActLoop) mcpOnlyPromptTools(input *loopPromptBuildInput, tools []*aitool.Tool, actions []*LoopAction) []*aitool.Tool {
	if r.mcpOnlyInstruction == "" || r.loopName != schema.AI_REACT_LOOP_NAME_DEFAULT ||
		!r.functionCallMode || r.useSpeedPriorityAI || len(r.GetScenarioToolWhitelist()) != 0 ||
		(!r.initActionApplied && len(r.initActionMustUse) > 0) ||
		(input.operator != nil && len(input.operator.GetNextActionMustUse()) > 0) {
		return nil
	}
	task := r.GetCurrentTask()
	if task == nil || task.IsSubAgent() || r.IsSubAgent() {
		return nil
	}
	match := mcpOnlyRequest.FindStringSubmatch(strings.TrimSpace(task.GetOriginUserInput()))
	if match == nil {
		return nil
	}
	if plan, ok := r.invoker.(interface {
		GetCurrentPlanExecutionTask() aicommon.AIStatefulTask
	}); ok && plan.GetCurrentPlanExecutionTask() != nil {
		return nil
	}
	cfg, ok := r.config.(*aicommon.Config)
	if !ok || cfg == nil || !aicommon.IsMCPServersAllowedConfig(cfg) || cfg.GetForgeName() != "" || cfg.GetEnableGoalMode() ||
		cfg.GetPreferDispatchSubReactAgents() || len(loopBrowserAttachments(r)) > 0 ||
		!slices.ContainsFunc(actions, func(a *LoopAction) bool {
			return a.ActionType == schema.AI_REACT_LOOP_ACTION_DIRECTLY_CALL_TOOL
		}) {
		return nil
	}
	visible := aicommon.FilterToolsByVisibility(aicommon.ResolvePromptCandidateTools(cfg, tools), nil)
	return aitool.NamedMCPTools(visible, strings.TrimSpace(match[1]))
}

// Prefer a small working set in the server's tools/list order. The existing
// cache budget still applies and missing definitions remain loadable on demand.
func (r *ReActLoop) preloadMCPTools(tools []*aitool.Tool) {
	var names []string
	for _, tool := range tools[:min(len(tools), 4)] {
		names = append(names, tool.Name)
	}
	r.PreloadToolSchemas(r.config.GetContext(), names)
}

// Intersect with the permitted actions before building both the native tools
// and the prompt tags. Never re-enable a disabled action or mutate the loop.
func mcpPromptActions(actions []*LoopAction) []*LoopAction {
	var result []*LoopAction
	for _, a := range actions {
		switch a.ActionType {
		case schema.AI_REACT_LOOP_ACTION_DIRECTLY_CALL_TOOL, schema.AI_REACT_LOOP_ACTION_REQUIRE_TOOL,
			schema.AI_REACT_LOOP_ACTION_DIRECTLY_ANSWER, schema.AI_REACT_LOOP_ACTION_SAVE_EVIDENCE,
			schema.AI_REACT_LOOP_ACTION_ASK_FOR_CLARIFICATION, "ask_for_clarification_async",
			schema.AI_REACT_LOOP_ACTION_MANAGE_ASYNC_EXECUTION_RUNTIME, aicommon.ContextCompressionAction,
			nativeAdjustTodolistActionName, "finish", "inspect_image", "analyze_image", "list_images":
			result = append(result, a)
		}
	}
	return result
}
