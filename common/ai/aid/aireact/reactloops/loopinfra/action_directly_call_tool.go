package loopinfra

import (
	"encoding/json"
	"fmt"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/go-funk"
	"sort"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

const directlyCallToolParamsNodeID = "directly_call_tool_params"

func getDirectlyCallToolParamNames(loop *reactloops.ReActLoop, toolName string) []string {
	if loop == nil || loop.GetConfig() == nil || loop.GetConfig().GetAiToolManager() == nil {
		return nil
	}
	paramNames := loop.GetConfig().GetAiToolManager().GetRecentToolParamNamesByTool(toolName)
	if len(paramNames) > 0 {
		return paramNames
	}
	return loop.GetConfig().GetAiToolManager().GetRecentToolParamNames()
}

func buildDirectlyCallParamFeedbackItems(params aitool.InvokeParams, blockParamNames []string) []string {
	blockSet := make(map[string]struct{}, len(blockParamNames))
	for _, name := range blockParamNames {
		blockSet[name] = struct{}{}
	}

	items := make([]string, 0, len(params))
	for _, key := range directlyCallParamKeys(params) {
		if key == aicommon.ReservedKeyIdentifier || key == aicommon.ReservedKeyCallExpectations {
			continue
		}
		if _, ok := blockSet[key]; ok {
			items = append(items, fmt.Sprintf("%s(BLOCK)", key))
			continue
		}
		items = append(items, key)
	}
	return items
}

func formatDirectlyCallToolParamsTimeline(toolName string, params aitool.InvokeParams, blockParamNames []string) string {
	blockSet := make(map[string]struct{}, len(blockParamNames))
	for _, name := range blockParamNames {
		blockSet[name] = struct{}{}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("ToolName %s Parameter:", toolName))
	for _, key := range directlyCallParamKeys(params) {
		if key == aicommon.ReservedKeyIdentifier || key == aicommon.ReservedKeyCallExpectations || funk.IsEmpty(params[key]) {
			continue
		}
		displayKey := key
		if _, ok := blockSet[key]; ok {
			displayKey = key + "(BLOCK)"
		}
		value := strings.TrimRight(utils.InterfaceToString(params[key]), "\r\n")
		sb.WriteString("\n")
		if strings.Contains(value, "\n") {
			sb.WriteString(fmt.Sprintf("[%s]:", displayKey))
			sb.WriteString("\n")
			sb.WriteString(value)
		} else {
			sb.WriteString(fmt.Sprintf("%s: %s", displayKey, value))
		}
	}
	return sb.String()
}

func emitDirectlyCallParamProgress(emit func(string), params aitool.InvokeParams, blockParamNames []string) {
	blockSet := make(map[string]struct{}, len(blockParamNames))
	for _, name := range blockParamNames {
		blockSet[name] = struct{}{}
	}

	for _, key := range directlyCallParamKeys(params) {
		if key == aicommon.ReservedKeyIdentifier || key == aicommon.ReservedKeyCallExpectations {
			continue
		}
		if _, ok := blockSet[key]; ok {
			emit(fmt.Sprintf("%s(BLOCK): %s", key, utils.InterfaceToString(params[key])))
			continue
		}
		emit(fmt.Sprintf("%s: %s", key, utils.ShrinkString(strings.ReplaceAll(utils.InterfaceToString(params[key]), "\n", `\\n`), 80)))
	}
}

func getDirectlyCallToolParamPayload(action *aicommon.Action) (string, aitool.InvokeParams) {
	raw := action.GetString("directly_call_tool_params")
	obj := action.GetInvokeParams("directly_call_tool_params")
	if raw != "" || len(obj) > 0 {
		return raw, obj
	}
	nextAction := action.GetInvokeParams("next_action")
	return nextAction.GetString("directly_call_tool_params"), nextAction.GetObject("directly_call_tool_params")
}

func normalizeDirectlyCallToolParams(raw string, obj aitool.InvokeParams) (aitool.InvokeParams, []string) {
	var notes []string
	if strings.TrimSpace(raw) != "" {
		params, parseNotes := unwrapDirectlyCallToolParamsValue(raw, 0)
		notes = append(notes, parseNotes...)
		if len(params) > 0 {
			return params, notes
		}
		notes = append(notes, "directly_call_tool_params string parse did not yield a usable params object; falling back to structured extraction")
	}
	if len(obj) > 0 {
		params, parseNotes := unwrapDirectlyCallToolParamsValue(obj, 0)
		notes = append(notes, parseNotes...)
		if len(params) > 0 {
			return params, notes
		}
	}
	return nil, notes
}

func unwrapDirectlyCallToolParamsValue(value any, depth int) (aitool.InvokeParams, []string) {
	if depth > 4 || value == nil {
		return nil, nil
	}

	switch typed := value.(type) {
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil, nil
		}
		parsed := make(aitool.InvokeParams)
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
			return nil, []string{fmt.Sprintf("invalid JSON string for directly_call_tool_params: %v", err)}
		}
		params, notes := unwrapDirectlyCallToolParamsMap(parsed, depth+1)
		return params, append([]string{"parsed directly_call_tool_params from JSON string"}, notes...)
	default:
		obj := aitool.InvokeParams(utils.InterfaceToGeneralMap(value))
		if len(obj) == 0 {
			return nil, nil
		}
		return unwrapDirectlyCallToolParamsMap(obj, depth+1)
	}
}

func unwrapDirectlyCallToolParamsMap(obj aitool.InvokeParams, depth int) (aitool.InvokeParams, []string) {
	if depth > 4 || len(obj) == 0 {
		return nil, nil
	}

	if nextAction := obj.GetObject("next_action"); len(nextAction) > 0 {
		params, notes := unwrapDirectlyCallToolParamsMap(nextAction, depth+1)
		if len(params) > 0 {
			return params, append([]string{"unwrapped next_action wrapper"}, notes...)
		}
	}

	if nested := obj.GetObject("directly_call_tool_params"); len(nested) > 0 {
		params, notes := unwrapDirectlyCallToolParamsMap(nested, depth+1)
		if len(params) > 0 {
			return params, append([]string{"unwrapped nested directly_call_tool_params object"}, notes...)
		}
	}
	if nestedRaw := obj.GetString("directly_call_tool_params"); strings.TrimSpace(nestedRaw) != "" {
		params, notes := unwrapDirectlyCallToolParamsValue(nestedRaw, depth+1)
		if len(params) > 0 {
			return params, append([]string{"unwrapped nested directly_call_tool_params string"}, notes...)
		}
	}

	if nestedTool := obj.GetObject("tool"); len(nestedTool) > 0 {
		if nestedParams := nestedTool.GetObject("params"); len(nestedParams) > 0 {
			params, notes := unwrapDirectlyCallToolParamsMap(nestedParams, depth+1)
			if len(params) > 0 {
				return params, append([]string{"unwrapped legacy tool.params wrapper"}, notes...)
			}
		}
	}

	if nestedParams := obj.GetObject("params"); len(nestedParams) > 0 && looksLikeWrappedDirectlyCallPayload(obj) {
		params, notes := unwrapDirectlyCallToolParamsMap(nestedParams, depth+1)
		if len(params) > 0 {
			return params, append([]string{"unwrapped legacy params wrapper"}, notes...)
		}
	}

	dropWrapperKeys := looksLikeWrappedDirectlyCallPayload(obj)
	cleaned := cleanDirectlyCallToolParams(obj, dropWrapperKeys)
	if len(cleaned) == 0 {
		return nil, nil
	}
	if dropWrapperKeys {
		return cleaned, []string{"discarded legacy directly_call_tool wrapper fields"}
	}
	return cleaned, []string{"using directly_call_tool_params object as-is"}
}

func looksLikeWrappedDirectlyCallPayload(params aitool.InvokeParams) bool {
	if len(params) == 0 {
		return false
	}
	if params.GetString("@action") != "" || params.GetString("tool") != "" || params.GetString("tool_name") != "" {
		return true
	}
	if params.GetString("type") == schema.AI_REACT_LOOP_ACTION_DIRECTLY_CALL_TOOL {
		return true
	}
	// A tool may legitimately define a business parameter named "params"
	// (browser.capability.call does). It is a wrapper only when accompanied by
	// protocol metadata such as tool/@action/type; otherwise keep the complete
	// object so sibling fields are not discarded.
	if len(params.GetObject("tool")) > 0 || len(params.GetObject("next_action")) > 0 {
		return true
	}
	return false
}

func cleanDirectlyCallToolParams(params aitool.InvokeParams, dropWrapperKeys bool) aitool.InvokeParams {
	cleaned := make(aitool.InvokeParams)
	for key, value := range params {
		if isDirectlyCallInternalKey(key) {
			continue
		}
		if dropWrapperKeys && isDirectlyCallWrapperKey(key) {
			continue
		}
		cleaned[key] = value
	}
	return cleaned
}

func isDirectlyCallInternalKey(key string) bool {
	switch key {
	case "__DEFAULT__", "__FALLBACK__", "__[yaklang-raw]__":
		return true
	default:
		return false
	}
}

func isDirectlyCallWrapperKey(key string) bool {
	switch key {
	case "@action", "tool", "tool_name", "params", "type", "next_action", "directly_call_tool_name", "directly_call_tool_params":
		return true
	default:
		return false
	}
}

func directlyCallParamKeys(params aitool.InvokeParams) []string {
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

var loopAction_directlyCallTool = &reactloops.LoopAction{
	FunctionCallAction: nativeDirectToolAction,
	ActionType:         schema.AI_REACT_LOOP_ACTION_DIRECTLY_CALL_TOOL,
	Description: "直接使用当前 action 提供的参数调用已启用工具，不额外请求模型生成参数。默认使用 directly_call_tool_name 和 directly_call_tool_params 的单调用形式。" +
		"仅当存在 2-8 个低风险、互不依赖、互不干扰，且每层参数都已从真实 Schema 确定的调用时，才可用 directly_call_tool_params_group 并发；" +
		"优先使用 CACHE_TOOL_CALL 中已展示参数 Schema 的工具；已启用但未缓存的工具仍可解析并产生告警。" +
		"缺少参数 Schema 时先用 require_tool 加载，再构造完整参数显式执行；严禁混用单调用和批量字段，也不要为了凑数量发明调用。",
	Options: []aitool.ToolOption{
		aitool.WithStringParam(
			"directly_call_tool_name",
			aitool.WithParam_Description("选择单调用形式时填写；存在 directly_call_tool_params_group 时必须省略。填写一个已启用工具的准确名称。优先选择 CACHE_TOOL_CALL 中已展示参数 Schema 的工具；未缓存但已启用的工具仍可解析并产生告警。下面是经过 CI 校验且可执行的单调用格式：\n"+directlyCallToolScalarOutputExampleJSON),
		),
		aitool.WithRawParam("directly_call_tool_params", map[string]any{
			"type": []string{"object", "string"},
		}, aitool.WithParam_Description(`选择单调用形式时填写；存在 directly_call_tool_params_group 时必须省略。优先使用 JSON object 提供该工具的完整参数；为兼容旧协议仍接受包含 JSON object 的字符串。参数结构必须符合 CACHE_TOOL_CALL 中该工具的 Params Schema。`)),
		aitool.WithBoolParam("async_directly_call_tool",
			aitool.WithParam_Default(false),
			aitool.WithParam_Description("可选的单调用异步标记，省略时遵循工具默认策略；显式 false 同步等待，true 提交后台执行并返回 execute_id，通过 manage_async_execution_runtime 查看或等待结果。批量调用使用每项 async，可混合同步和异步。")),
		aitool.WithStringParam(
			"directly_call_identifier",
			aitool.WithParam_Description(`可选。描述调用目的的简短 snake_case 标识，例如 "scan_port_443"、"query_large_file"；用于报告文件命名。`),
		),
		aitool.WithStringParam(
			"directly_call_expectations",
			aitool.WithParam_Description(`可选。预计耗时和回退策略，例如 "~3s，超过10s则停止"；用于执行期间的 interval review。`),
		),
		aitool.WithStringParam(
			"directly_call_reason",
			aitool.WithParam_Description(`可选。用简短短语说明这次调用具体做什么，例如“测试 /api/user 的 id 参数是否存在 IDOR”或“用 union 注入探测字段数”。不要写前序总结或过渡语；仅当 human_readable_thought 已说明原因时省略。该内容会显示在工具调用卡片上。`),
		),
		directlyCallToolBatchSchemaOption(),
	},
	OutputExamples: directlyCallToolOutputExamples,
	ActionVerifier: func(loop *reactloops.ReActLoop, action *aicommon.Action) error {
		loop.SetActionExecutionValue(action, actionStateDirectToolBatch, nil)
		loop.SetActionExecutionValue(action, "directly_call_tool_name", nil)
		loop.SetActionExecutionValue(action, actionStateDirectToolAsync, nil)

		// Keep the established scalar streaming contract. The legacy discriminator
		// is readable before the root JSON object closes, so a valid one-call action
		// must not wait for the optional batch array's canonical representation.
		// If a malformed response emits both forms, scalar wins for backward
		// compatibility; the published Schema and prompt still forbid mixing them.
		toolName := action.GetString("directly_call_tool_name")
		if toolName == "" {
			toolName = action.GetInvokeParams("next_action").GetString("directly_call_tool_name")
		}
		if toolName != "" {
			mgr := loop.GetConfig().GetAiToolManager()
			if mgr == nil || !mgr.IsRecentlyUsedTool(toolName) {
				// 工具不在 recently-used cache 中时只记录警告，不报错触发重试。
				// 后续 ActionHandler 会通过 GetToolByName 自行决定：工具存在则继续
				// 直接调用，工具不存在则报告错误，由主循环决定下一步。
				emit := loop.GetEmitter()
				if emit != nil {
					emit.EmitWarning("tool '%s' is not in the recently-used cache; handler will resolve it", toolName)
				}
				loop.GetInvoker().AddToTimeline(
					"directly_call_cache_miss",
					fmt.Sprintf(
						"[DIRECT_CALL_CACHE_MISS] directly_call_tool selected '%s' but it is not in the recently-used cache. "+
							"Letting handler resolve (call if tool exists, otherwise report the lookup failure).",
						toolName,
					),
				)
			}
			reactloops.MaybeWarnBashBeforeEdit(loop, toolName)
			loop.SetActionExecutionValue(action, "directly_call_tool_name", toolName)
			return nil
		}

		batch, hasBatch, batchErr := parseDirectToolBatchAction(loop, action)
		if batchErr != nil {
			return batchErr
		}
		if hasBatch {
			loop.SetActionExecutionValue(action, actionStateDirectToolBatch, batch)
			return nil
		}

		return utils.Error("directly_call_tool requires directly_call_tool_name or directly_call_tool_params_group")
	},
	ActionHandler: func(loop *reactloops.ReActLoop, action *aicommon.Action, operator *reactloops.LoopActionHandlerOperator) {
		if executeVerifiedToolBatch(loop, action, actionStateDirectToolBatch, operator) {
			return
		}
		invoker := loop.GetInvoker()
		reportStatus := func(msg string) {
			invoker.AddToTimeline("DIRECT_CALL_PARAMS", msg)
		}

		toolName, _ := loop.GetActionExecutionValue(action, "directly_call_tool_name").(string)
		if toolName == "" {
			loopInfraStatus(loop, "没有找到要使用的工具", "No suitable tool was found")
			operator.Feedback(directToolRetryFeedback(loop, "", "directly_call_tool_name is missing in verified action state; provide directly_call_tool_name and directly_call_tool_params", false))
			operator.Continue()
			return
		}
		emitToolsPreparingStatus(loop, []string{toolName})

		// Pre-card unrecoverable branch: cached tool lookup failure cannot enter the
		// review-card flow, so it stays here before the blocking review starts.
		_, lookupErr := loop.GetConfig().GetAiToolManager().GetToolByName(toolName)
		if lookupErr != nil {
			reportStatus(fmt.Sprintf("cached tool lookup failed for '%s': %v", toolName, lookupErr))
			loopInfraStatus(loop, "当前工具暂时不可用，正在换一种方式继续", "The current tool is unavailable; trying another approach")
			msg := fmt.Sprintf("directly_call_tool cached tool lookup failed for '%s': %v", toolName, lookupErr)
			operator.Feedback(directToolRetryFeedback(loop, toolName, msg, false))
			invoker.AddToTimeline("DIRECT_CALL_PARAMS", msg)
			operator.Continue()
			return
		}

		ctx := invoker.GetConfig().GetContext()
		if t := loop.GetCurrentTask(); t != nil {
			ctx = t.GetContext()
		}

		resolveTool := func(name string) (*aitool.Tool, error) {
			config := loop.GetConfig()

			if buildinaitools.IsMCPRelatedToolName(name) && !aicommon.IsMCPServersAllowedConfig(config) {
				return nil, utils.Errorf("MCP tools are disabled for this runtime")
			}

			tool, err := config.GetAiToolManager().GetToolByName(name)
			if err != nil {
				return nil, utils.Errorf("tool '%s' not found: %v", name, err)
			}

			// For MCP tools, wait until the background loader replaces the DB stub with a live
			// tool (or timeout). This avoids TOOL_INITIALIZING failures right after engine start.
			if buildinaitools.IsMCPToolName(name) && buildinaitools.IsMCPPendingStub(tool) {
				tool, err = buildinaitools.WaitForMCPLiveTool(
					ctx, config.GetAiToolManager(), name,
					buildinaitools.MCPToolInitWaitTimeout,
					buildinaitools.MCPToolInitPollInterval,
					func(elapsed time.Duration) {
						loop.GetEmitter().EmitInfo("still waiting for MCP tool %q (elapsed %v)...", name, elapsed.Round(time.Second))
					},
				)
				if err != nil {
					return nil, err
				}
			}
			return tool, nil
		}

		// Both scheduling paths use the same normalize/merge/validate callback.
		// The synchronous caller creates its loading card before running prepare;
		// async submission fixes the parameters before creating its resource.
		prepare := func(action *aicommon.Action, name string) (aitool.InvokeParams, bool, *aitool.Tool, error) {
			emitProgress := func(string) {}
			finishProgress := func(string) {}
			if emitter := loop.GetEmitter(); emitter != nil && operator.GetTask() != nil {
				pr, pw := utils.NewPipe()
				_, _ = emitter.EmitDefaultSystemStreamEvent(directlyCallToolParamsNodeID, pr, operator.GetTask().GetId())
				defer pw.Close()
				emitProgress = func(msg string) {
					_, _ = pw.WriteString(msg)
					_, _ = pw.WriteString(" -> ")
				}
				finishProgress = func(msg string) {
					_, _ = pw.WriteString(msg)
					_, _ = pw.WriteString("\n")
				}
			}

			emitProgress("[解析缓存工具]")
			tool, err := resolveTool(name)
			if err != nil {
				finishProgress("[failed] cached tool resolution failed; no tool was executed")
				return nil, false, nil, err
			}

			emitProgress("[开始处理参数]")
			raw, objParams := getDirectlyCallToolParamPayload(action)
			if hasAnyCanonicalActionParam(action, directlyCallToolBatchField, "directly_call_tool_calls", "tool_require_calls") {
				return nil, false, tool, directToolParameterError(loop, name, utils.Error("scalar arguments cannot be combined with parameter groups or retired batch fields"))
			}
			params, _ := normalizeDirectlyCallToolParams(raw, objParams)
			if params == nil {
				params = make(aitool.InvokeParams)
			}
			mergedBlockParams := aicommon.MergeActionAITagParams(action, params, getDirectlyCallToolParamNames(loop, toolName))

			// 采集器取证端点只允许走内置 incident_collector，禁止通用 HTTP 工具手搓协议。
			if err := reactloops.GuardCollectorToolCall(loop, name, params); err != nil {
				reportStatus(err.Error())
				finishProgress("[blocked] collector endpoint requires incident_collector")
				return nil, false, tool, err
			}

			valid, validationErrors := tool.ValidateParams(params)
			if !valid {
				validationSummary := strings.Join(validationErrors, "; ")
				if validationSummary == "" {
					validationSummary = "required params do not match the tool schema"
				}
				err := utils.Errorf("directly_call_tool params invalid for '%s': %s", toolName, validationSummary)
				reportStatus(err.Error())
				finishProgress("[failed] params validation failed; no tool was executed")
				return nil, false, tool, directToolParameterError(loop, name, err)
			}

			feedbackItems := buildDirectlyCallParamFeedbackItems(params, mergedBlockParams)
			operator.Feedback(fmt.Sprintf("Prepared directly_call_tool params for '%s': %d fields [%s]", toolName, len(feedbackItems), strings.Join(feedbackItems, ", ")))
			reportStatus(formatDirectlyCallToolParamsTimeline(toolName, params, mergedBlockParams))
			emitDirectlyCallParamProgress(emitProgress, params, mergedBlockParams)
			if ce := action.GetString("directly_call_expectations"); strings.TrimSpace(ce) != "" {
				emitProgress("[note] " + ce)
			}
			finishProgress("[done]")

			// inject reserved keys from directly_call_ prefixed fields
			if id := action.GetString("directly_call_identifier"); id != "" {
				params[aicommon.ReservedKeyIdentifier] = id
			}
			if ce := action.GetString("directly_call_expectations"); ce != "" {
				params[aicommon.ReservedKeyCallExpectations] = ce
			}
			tools := buildStatusTools(loop, []string{name}, aicommon.StatusStateRunning)
			reactloops.EmitStatusI18n(
				loop,
				fmt.Sprintf("正在调用 %s", statusToolNames(tools, false)),
				fmt.Sprintf("Calling %s", statusToolNames(tools, true)),
				aicommon.WithStatusCode("tool.running"),
				aicommon.WithStatusTools(tools...),
			)
			return params, false, tool, nil
		}

		// Scheduling must use a complete action: the optional flag may follow
		// params, and AI-tag bodies may still be streaming after the JSON object.
		// The scalar verifier remains streaming; no caller starts on a partial action.
		if err := action.WaitParseResult(ctx); err != nil {
			handleToolCallResult(loop, ctx, invoker, toolName, nil, false, err, operator)
			return
		}
		defaultAsync, requireForeground := false, false
		if tool, err := loop.GetConfig().GetAiToolManager().GetToolByName(toolName); err == nil && tool != nil {
			defaultAsync, requireForeground = tool.DefaultAsync, tool.RequireForeground
		}
		async := !requireForeground && directToolActionAsync(action, defaultAsync)
		loop.SetActionExecutionValue(action, actionStateDirectToolAsync, async)
		review, reviewErr := invoker.ReviewDirectToolCall(ctx, toolName, action, prepare,
			aicommon.WithToolCaller_Reason(resolveToolCallReason(action, "directly_call_reason")),
			aicommon.WithToolCaller_OmitResultParamsInTimeline())
		if reviewErr != nil {
			handleToolCallResult(loop, ctx, invoker, toolName, nil, false, reviewErr, operator)
			return
		}
		if review.DirectlyAnswer {
			requestDirectAnswerAfterToolReview(loop, invoker, operator)
			return
		}
		if async {
			submitReviewedAsyncDirectTool(loop, review, operator)
			return
		}
		result, directly, callErr := invoker.ExecuteReviewedToolCall(ctx, review)
		recordSuccessfulToolCache(loop, toolName, result, callErr)

		handleToolCallResult(loop, ctx, invoker, toolName, result, directly, callErr, operator)
	},
}
