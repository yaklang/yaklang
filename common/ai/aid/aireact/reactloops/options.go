package reactloops

import (
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiskillloader"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/omap"
)

// Deprecated: retained as a no-op. Prompt construction uses the loop's
// registered context providers and protocol templates.
func WithLoopPromptGenerator(generator ReActLoopCoreGenerateCode) ReActLoopOption {
	return func(*ReActLoop) {}
}

// Deprecated: retained as a no-op. Knowledge retrieval uses Skill-guided tools.
func WithAllowRAGGetter(allowRAG func() bool) ReActLoopOption {
	return func(*ReActLoop) {}
}

func WithAllowAIForgeGetter(allowAIForge func() bool) ReActLoopOption {
	return func(r *ReActLoop) {
		r.allowAIForge = allowAIForge
	}
}

func WithOnLoopInstanceCreated(fn func(loop *ReActLoop)) ReActLoopOption {
	return func(r *ReActLoop) {
		r.onLoopInstanceCreated = fn
	}
}

func WithAllowPlanAndExecGetter(allowPlanAndExec func() bool) ReActLoopOption {
	return func(r *ReActLoop) {
		r.allowPlanAndExec = allowPlanAndExec
	}
}

func WithAllowPlanAndExec(b ...bool) ReActLoopOption {
	if len(b) > 0 {
		return WithAllowPlanAndExecGetter(func() bool {
			return b[0]
		})
	}
	return WithAllowPlanAndExecGetter(func() bool {
		return true
	})
}

func WithPlanExecActionType(actionType string) ReActLoopOption {
	return func(r *ReActLoop) {
		r.planExecActionType = actionType
	}
}

func WithAllowAIForge(b ...bool) ReActLoopOption {
	if len(b) > 0 {
		return WithAllowAIForgeGetter(func() bool {
			return b[0]
		})
	}
	return WithAllowAIForgeGetter(func() bool {
		return true
	})
}

func WithAllowRAG(b ...bool) ReActLoopOption {
	if len(b) > 0 {
		return WithAllowRAGGetter(func() bool {
			return b[0]
		})
	}
	return WithAllowRAGGetter(func() bool {
		return true
	})
}

func WithAllowToolCallGetter(allowToolCall func() bool) ReActLoopOption {
	return func(r *ReActLoop) {
		r.allowToolCall = allowToolCall
	}
}

func WithActionFilter(filter func(action *LoopAction) bool) ReActLoopOption {
	return func(r *ReActLoop) {
		r.actionFilters = append(r.actionFilters, filter)
	}
}

func WithAllowToolCall(b ...bool) ReActLoopOption {
	if len(b) > 0 {
		return WithAllowToolCallGetter(func() bool {
			return b[0]
		})
	}
	return WithAllowToolCallGetter(func() bool {
		return true
	})
}

// WithFunctionCallMode toggles native functioncall (tool_calls) mode for the
// ReAct loop. When enabled, each LoopAction is converted to an aispec.Tool and
// injected via aispec.WithTools; the model responds with tool_calls deltas
// instead of text-based @action JSON. This lets the model service set
// stop_reason="tool_calls" and naturally reduce thinking on subsequent calls.
//
// Mutually exclusive with the text-based action JSON contract: when enabled,
// the model will ONLY output tool_calls, not @action JSON.
//
// This mode is enabled by default in NewReActLoop. Pass false to disable it:
//
//	reactloops.WithFunctionCallMode(false)
func WithFunctionCallMode(b ...bool) ReActLoopOption {
	return func(r *ReActLoop) {
		if len(b) > 0 {
			r.functionCallMode = b[0]
		} else {
			r.functionCallMode = true
		}
	}
}

func WithToolsGetter(getter func() []*aitool.Tool) ReActLoopOption {
	return func(r *ReActLoop) {
		r.toolsGetter = getter
	}
}

// WithScenarioToolWhitelist 声明这个 loop 对 VisibilityScenario 工具的拉回
// 名单. 命中名单的 scenario 工具会重新出现在默认 Tool Inventory 中, 并被
// 视为高优先级 (置顶展示). 主要使用方:
//   - yak focus mode 的 __SCENARIO_TOOLS__ dunder, 由 CollectFocusModeStaticOptions
//     emit 出来.
//   - 代码侧 (Go 内嵌 ReAct loop) 直接调用, 给特定 loop 默认带上某些 ssa-* 工具.
//
// 多次调用按 last-write-wins 覆盖 (保持与其他 With* 选项一致). 传入 nil /
// 空 slice 等价于"不拉回任何 scenario 工具", 即与默认行为一致.
//
// 该选项不会让 VisibilityHidden 工具复活 (hidden 在 aicommon.FilterToolsByVisibility
// 中永远丢弃, whitelist 不参与 hidden 决策).
//
// 关键词: WithScenarioToolWhitelist, focus mode pull back, scenario tools,
//
//	last-write-wins, hidden never returns
func WithScenarioToolWhitelist(names []string) ReActLoopOption {
	return func(r *ReActLoop) {
		if r == nil {
			return
		}
		if len(names) == 0 {
			r.scenarioToolWhitelist = nil
			return
		}
		copied := make([]string, 0, len(names))
		for _, n := range names {
			copied = append(copied, n)
		}
		r.scenarioToolWhitelist = copied
	}
}

func WithUserInteractGetter(allowUserInteract func() bool) ReActLoopOption {
	return func(r *ReActLoop) {
		r.allowUserInteract = allowUserInteract
	}
}

func WithAllowUserInteract(b ...bool) ReActLoopOption {
	if len(b) > 0 {
		return WithUserInteractGetter(func() bool {
			return b[0]
		})
	}
	return WithUserInteractGetter(func() bool {
		return true
	})
}

func WithRegisterLoopAction(actionName string, desc string, opts []aitool.ToolOption, verifier LoopActionVerifierFunc, handler LoopActionHandlerFunc) ReActLoopOption {
	return WithRegisterLoopActionWithStreamField(actionName, desc, opts, nil, verifier, handler)
}

// WithRegisterLoopActionFromTool converts an aitool.Tool to a LoopAction and registers it.
// This is a convenience wrapper around ConvertAIToolToLoopAction.
func WithRegisterLoopActionFromTool(tool *aitool.Tool) ReActLoopOption {
	return WithRegisterLoopActionFromToolCustomized(tool, nil)
}

// WithRegisterLoopActionFromToolCustomized converts an aitool.Tool to a LoopAction,
// optionally customizes it (e.g. replace ActionHandler), then registers TOOL_PARAM AITAG fields.
func WithRegisterLoopActionFromToolCustomized(tool *aitool.Tool, customize func(*LoopAction)) ReActLoopOption {
	return func(r *ReActLoop) {
		if tool == nil {
			return
		}
		name := tool.GetName()
		if r.actions.Have(name) {
			r.actionRegistrationErr = utils.Errorf("loop action %q already registered; use WithOverrideLoopAction for an intentional replacement", name)
			return
		}
		action := ConvertAIToolToLoopAction(tool)
		if customize != nil {
			customize(action)
		}
		r.actions.Set(name, withNativeActionDescription(action))
		if aitagParamNames := ToolParamAITagNames(tool); len(aitagParamNames) > 0 {
			r.syncRecentToolParamAITagFields(aitagParamNames)
		}
	}
}

func WithRegisterLoopActionWithStreamField(actionName string, desc string, opts []aitool.ToolOption, fields []*LoopStreamField, verifier LoopActionVerifierFunc, handler LoopActionHandlerFunc, customize ...func(*LoopAction)) ReActLoopOption {
	return func(r *ReActLoop) {
		if r.actions.Have(actionName) {
			r.actionRegistrationErr = utils.Errorf("loop action %q already registered; use WithOverrideLoopAction for an intentional replacement", actionName)
			return
		}
		action := &LoopAction{
			AsyncMode:         false,
			ActionType:        actionName,
			Description:       desc,
			NativeDescription: desc,
			Options:           opts,
			ActionVerifier:    verifier,
			ActionHandler:     handler,
			StreamFields:      fields,
		}
		for _, apply := range customize {
			if apply != nil {
				apply(action)
			}
		}
		r.actions.Set(actionName, withNativeActionDescription(action))
	}
}

// WithOverrideLoopAction replaces an existing loop action (e.g. to add custom validation).
// Use when a loop needs to override a built-in action like directly_answer.
func WithOverrideLoopAction(action *LoopAction) ReActLoopOption {
	return func(r *ReActLoop) {
		if action != nil {
			r.actions.Set(action.ActionType, withNativeActionDescription(action))
		}
	}
}

func WithMaxIterations(maxIterations int) ReActLoopOption {
	return func(r *ReActLoop) {
		r.maxIterations = maxIterations
	}
}

func WithDisableIncreaseIteration(disable bool) ReActLoopOption {
	return func(r *ReActLoop) {
		r.disableIncreaseIterationCount = disable
	}
}

// WithAITagField 行为变化！！！：现在VariableName 不仅仅是在loop中get数据的key，也是tag set到action的field的key
func WithAITagField(tagName, variableName string) ReActLoopOption {
	return func(r *ReActLoop) {
		if r.aiTagFields == nil {
			r.aiTagFields = omap.NewEmptyOrderedMap[string, *LoopAITagField]()
		}
		r.aiTagFields.Set(tagName, &LoopAITagField{
			TagName:      tagName,
			VariableName: variableName,
		})
	}
}

func WithAITagFieldWithAINodeId(tagName, variableName, nodeId string, contentType ...string) ReActLoopOption {
	return func(r *ReActLoop) {
		if r.aiTagFields == nil {
			r.aiTagFields = omap.NewEmptyOrderedMap[string, *LoopAITagField]()
		}
		ct := ""
		if len(contentType) > 0 {
			ct = contentType[0]
		}
		if ct != "" {
			log.Infof("Register AITagField [%v/%v] with content type: %s", tagName, variableName, ct)
		}
		r.aiTagFields.Set(tagName, &LoopAITagField{
			TagName:      tagName,
			VariableName: variableName,
			AINodeId:     nodeId,
			ContentType:  ct,
		})
	}
}

func WithOutputExampleContextProvider(provider ContextProviderFunc) ReActLoopOption {
	return func(r *ReActLoop) {
		r.outputExampleProvider = provider
	}
}

func WithPersistentContextProvider(provider ContextProviderFunc) ReActLoopOption {
	return func(r *ReActLoop) {
		r.persistentInstructionProvider = provider
		r.functionCallInstructionProvider = nil
		r.mcpOnlyInstruction = ""
	}
}

// WithPlanStatusProvider places live plan state after Timeline Open and before TODO.
func WithPlanStatusProvider(provider func() string) ReActLoopOption {
	return func(r *ReActLoop) { r.planStatusProvider = provider }
}

func WithOutputExample(example string) ReActLoopOption {
	return WithOutputExampleContextProvider(func(loop *ReActLoop, nonce string) (string, error) {
		_, result, err := loop.getRenderValues()
		if err != nil {
			return "", utils.Errorf("get basic prompt info failed: %v", err)
		}
		result["Nonce"] = nonce
		baseExample, err := utils.RenderTemplate(example, result)
		if err != nil {
			return "", err
		}

		// Append loop-specific output examples from registered loops and actions
		var loopExamples string
		for _, actionName := range loop.loopActions.Keys() {
			// First, try to get OutputExamples from the registered LoopAction
			if action, ok := GetLoopAction(actionName); ok && action.OutputExamples != "" {
				rendered, err := utils.RenderTemplate(action.OutputExamples, result)
				if err == nil && rendered != "" {
					loopExamples += "\n" + rendered
				}
			} else if meta, ok := GetLoopMetadata(actionName); ok && meta.OutputExamplePrompt != "" {
				// Fallback to LoopMetadata if LoopAction doesn't have OutputExamples
				rendered, err := utils.RenderTemplate(meta.OutputExamplePrompt, result)
				if err == nil && rendered != "" {
					loopExamples += "\n" + rendered
				}
			}
		}

		if loopExamples != "" {
			return baseExample + loopExamples, nil
		}
		return baseExample, nil
	})
}

func WithPersistentInstruction(instruction string) ReActLoopOption {
	return WithScopedMCPInstruction(instruction, "")
}

// WithScopedMCPInstruction opts the default loop into a short alternative.
// A later custom instruction or context provider always replaces both.
func WithScopedMCPInstruction(instruction, mcpOnly string) ReActLoopOption {
	render := func(loop *ReActLoop, nonce string, functionCallMode bool) (string, error) {
		_, result, err := loop.getRenderValues()
		if err != nil {
			return "", utils.Errorf("get basic prompt info failed: %v", err)
		}
		result["Nonce"] = nonce
		result["FunctionCallMode"] = functionCallMode
		result["FunctionCallActionVariants"] = functionCallMode && loop.useFunctionCallActionVariants
		return utils.RenderTemplate(instruction, result)
	}
	return func(r *ReActLoop) {
		r.mcpOnlyInstruction = mcpOnly
		r.persistentInstructionProvider = func(loop *ReActLoop, nonce string) (string, error) {
			return render(loop, nonce, false)
		}
		r.functionCallInstructionProvider = func(loop *ReActLoop, nonce string) (string, error) {
			return render(loop, nonce, true)
		}
	}
}

func WithReactiveDataBuilder(provider FeedbackProviderFunc) ReActLoopOption {
	return func(r *ReActLoop) {
		r.reactiveDataBuilder = provider
	}
}

func WithOnTaskCreated(fn func(task aicommon.AIStatefulTask)) ReActLoopOption {
	return func(r *ReActLoop) {
		r.onTaskCreated = fn
	}
}

func WithOnAsyncTaskTrigger(fn func(i *LoopAction, task aicommon.AIStatefulTask)) ReActLoopOption {
	return func(r *ReActLoop) {
		r.onAsyncTaskTrigger = fn
	}
}

func WithActionFactoryFromLoop(name string) ReActLoopOption {
	return func(r *ReActLoop) {
		factory, ok := GetLoopFactory(name)
		if !ok {
			log.Errorf("reactloop[%v] not found", name)
			return
		}
		actionFac := ConvertReActLoopFactoryToActionFactory(name, factory)
		r.loopActions.Set(name, actionFac)
	}
}

func WithOnAsyncTaskFinished(fn func(task aicommon.AIStatefulTask)) ReActLoopOption {
	return func(r *ReActLoop) {
		r.onAsyncTaskFinished = fn
	}
}

// WithOnLoopRelease 注册一个 loop 释放阶段的清理回调，用于回收
// 由 With* 选项注入的外部资源（例如 yak focus mode 的 caller 引擎）。
// 多次调用会累积，按注册顺序执行。
//
// 关键词: loop release hook option, resource cleanup option
func WithOnLoopRelease(fn func()) ReActLoopOption {
	return func(r *ReActLoop) {
		if fn == nil {
			return
		}
		r.AddOnReleaseHook(fn)
	}
}

// WithLoopEmitterProcesser pushes an event processor onto this loop's emitter only.
// Returning nil from the processor drops the event before it reaches the global handler.
func WithLoopEmitterProcesser(fn aicommon.EventProcesser) ReActLoopOption {
	return func(r *ReActLoop) {
		if r == nil || r.emitter == nil || fn == nil {
			return
		}
		r.emitter = r.emitter.PushEventProcesser(fn)
	}
}

// WithOnPostIteraction sets a callback function that is called after each iteration of the ReAct loop.
// The operator parameter allows the callback to control whether the loop should end by calling operator.EndIteration().
func WithOnPostIteraction(fn ...func(loop *ReActLoop, iteration int, task aicommon.AIStatefulTask, isDone bool, reason any, operator *OnPostIterationOperator)) ReActLoopOption {
	return func(r *ReActLoop) {
		r.onPostIteration = append(r.onPostIteration, fn...)
	}
}

// WithInitTask sets a callback function that is called when the loop task initializes.
// The operator parameter allows the callback to control loop behavior:
//   - operator.Done(): Exit the loop immediately (early routing, init handled everything)
//   - operator.Failed(err): Exit the loop with an error
//   - operator.Continue(): Continue with normal loop execution (default)
//   - operator.NextAction(actions...): Require specific actions for next iteration
//   - operator.RemoveNextAction(actions...): Disable specific actions for next iteration
//
// If nothing is called on operator, it defaults to Continue() behavior.
func WithInitTask(initHandler func(loop *ReActLoop, task aicommon.AIStatefulTask, operator *InitTaskOperator)) ReActLoopOption {
	return func(r *ReActLoop) {
		r.initHandler = initHandler
	}
}

func WithMemoryTriage(triage aicommon.MemoryTriage) ReActLoopOption {
	return func(r *ReActLoop) {
		r.memoryTriage = triage
	}
}

func WithMemoryPool(pool *omap.OrderedMap[string, *aicommon.MemoryEntity]) ReActLoopOption {
	return func(r *ReActLoop) {
		if utils.IsNil(pool) {
			return
		}
		r.currentMemories = pool
	}
}

func WithMemorySizeLimit(sizeLimit int) ReActLoopOption {
	return func(r *ReActLoop) {
		r.memorySizeLimit = sizeLimit
		if r.memorySizeLimit <= 0 {
			r.memorySizeLimit = 10 * 1024 // 默认 10 KB
		}
	}
}

// WithUseSpeedPriorityAICallback routes ReAct rounds through Config's auxiliary
// scheduler and LiteForge instead of invoking config.CallAI directly.
func WithUseSpeedPriorityAICallback(b ...bool) ReActLoopOption {
	return func(r *ReActLoop) {
		if len(b) > 0 {
			r.useSpeedPriorityAI = b[0]
		} else {
			r.useSpeedPriorityAI = true
		}
	}
}

// WithToolParamAITagFields registers TOOL_PARAM_* AITAG parsers for loop-action
// tool parameters (e.g. write_file "content"). Required when FS tools are
// registered as loop actions instead of require_tool / directly_call_tool.
func WithToolParamAITagFields(paramNames ...string) ReActLoopOption {
	return func(r *ReActLoop) {
		r.syncRecentToolParamAITagFields(paramNames)
	}
}

func WithVar(key string, value any) ReActLoopOption {
	return func(r *ReActLoop) {
		r.vars.Set(key, value)
	}
}

func WithVars(vars map[string]any) ReActLoopOption {
	return func(r *ReActLoop) {
		for key, value := range vars {
			r.vars.Set(key, value)
		}
	}
}

// WithSkillLoader sets a SkillLoader and creates the SkillsContextManager.
// The allowSkillLoading and allowSkillViewOffset getters are automatically
// configured based on the SkillsContextManager state.
func WithSkillLoader(loader aiskillloader.SkillLoader, managerOpts ...aiskillloader.ManagerOption) ReActLoopOption {
	return func(r *ReActLoop) {
		mgr := aiskillloader.NewSkillsContextManager(loader, managerOpts...)
		r.skillsContextManager = mgr
		r.allowSkillLoading = func() bool {
			return mgr.HasRegisteredSkills()
		}
		r.allowSkillViewOffset = func() bool {
			return mgr.HasTruncatedViews()
		}
	}
}

// WithSkillsContextManager sets the SkillsContextManager directly.
func WithSkillsContextManager(mgr *aiskillloader.SkillsContextManager) ReActLoopOption {
	return func(r *ReActLoop) {
		r.skillsContextManager = mgr
		if mgr != nil {
			r.allowSkillLoading = func() bool {
				return mgr.HasRegisteredSkills()
			}
			r.allowSkillViewOffset = func() bool {
				return mgr.HasTruncatedViews()
			}
		}
	}
}

func WithNoEndLoadingStatus(b ...bool) ReActLoopOption {
	return func(r *ReActLoop) {
		if len(b) > 0 {
			r.noEndLoadingStatus = b[0]
		} else {
			r.noEndLoadingStatus = true
		}
	}
}

// WithExtraCapabilities sets a custom ExtraCapabilitiesManager.
// If not set, NewReActLoop creates a default one with MaxExtraTools=50.
func WithExtraCapabilities(ecm *ExtraCapabilitiesManager) ReActLoopOption {
	return func(r *ReActLoop) {
		if ecm != nil {
			r.extraCapabilities = ecm
		}
	}
}

// WithDisableTodoSnapshot disables the global TODO list block in loop prompts
// for this loop instance. Plan and intent sub-loops should opt out so they do
// not inherit the session todo snapshot from the main execution loop.
func WithDisableTodoSnapshot(disable ...bool) ReActLoopOption {
	return func(r *ReActLoop) {
		if len(disable) > 0 && !disable[0] {
			return
		}
		r.disableTodoSnapshot = true
	}
}

// WithDisableLoopPerception disables the perception layer for this specific loop instance.
// This is used by lightweight sub-loops (e.g. loop_intent) that should never run
// perception evaluations regardless of the config-level setting.
// For config-level (global) control, use aicommon.WithDisablePerception instead.
func WithDisableLoopPerception(disable ...bool) ReActLoopOption {
	return func(r *ReActLoop) {
		if len(disable) > 0 && !disable[0] {
			return
		}
		r.perception = nil
	}
}

// WithDisablePeriodicVerification disables periodic verification checkpoints for this loop instance.
func WithDisablePeriodicVerification(disable ...bool) ReActLoopOption {
	return func(r *ReActLoop) {
		if len(disable) > 0 && !disable[0] {
			return
		}
		r.DisablePeriodicVerification = true
	}
}

// WithPeriodicVerificationInterval sets the  iteration interval used by
// loop-level periodic checkpoint behaviors
// auto-verification.
func WithPeriodicVerificationInterval(interval int) ReActLoopOption {
	return func(r *ReActLoop) {
		if r == nil {
			return
		}
		r.periodicVerificationInterval = interval
	}
}

// WithToolCallIntervalReviewExtraPrompt injects extra instructions into the prompt
// used by interval review while tools are running.
func WithToolCallIntervalReviewExtraPrompt(prompt string) ReActLoopOption {
	return func(r *ReActLoop) {
		if r == nil || r.config == nil {
			return
		}
		if cfg, ok := r.config.(*aicommon.Config); ok {
			_ = aicommon.WithToolCallIntervalReviewExtraPrompt(prompt)(cfg)
			return
		}
		r.config.SetConfig(aicommon.ConfigKeyToolCallIntervalReviewExtraPrompt, prompt)
	}
}

func BasicAICommonConfigOption(c *aicommon.Config) []ReActLoopOption {
	basicOptions := []ReActLoopOption{
		WithMemoryTriage(c.MemoryTriage),
		WithMemoryPool(c.MemoryPool),
		WithPeriodicVerificationInterval(int(c.PeriodicVerificationInterval)),
		WithMemorySizeLimit(int(c.MemoryPoolSize)),
	}
	return basicOptions
}
