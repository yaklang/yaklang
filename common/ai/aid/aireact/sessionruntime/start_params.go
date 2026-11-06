package sessionruntime

import (
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/coordinator"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// currentAIGlobalConfig prefers the applied in-memory copy and falls back to
// the profile DB so global command-security defaults work even before the
// first engine bootstrap.
func currentAIGlobalConfig() *ypb.AIGlobalConfig {
	if cfg := yakit.GetCachedAIGlobalConfig(); cfg != nil {
		return cfg
	}
	cfg, err := yakit.GetAIGlobalConfig(consts.GetGormProfileDatabase())
	if err != nil {
		return nil
	}
	return cfg
}

// ConvertStartParamsToReActConfig converts the shared protobuf input model to
// ReAct config options. The protobuf model is retained because ReAct itself
// still consumes it; this package is independent of the gRPC stream transport.
func ConvertStartParamsToReActConfig(i *ypb.AIStartParams) []aicommon.ConfigOption {
	opts, err := convertStartParamsToReActConfig(i, nil)
	if err != nil {
		return []aicommon.ConfigOption{func(*aicommon.Config) error { return err }}
	}
	return opts
}

func convertStartParamsToReActConfig(i *ypb.AIStartParams, worktree *schema.AICodingWorktree) ([]aicommon.ConfigOption, error) {
	opts := make([]aicommon.ConfigOption, 0)
	if i == nil {
		return opts, nil
	}
	opts = append(opts, aicommon.WithSingleAIModelMode(i.GetSingleModelMode()), aicommon.WithNetworkDebug(i.GetNetworkDebug()))
	opts = append(opts, aicommon.WithClientUI(i.GetClientUI()))
	opts = append(opts, aicommon.WithImageInput(i.GetImageInput()))
	if i.GetWorkSpaceId() > 0 {
		opts = append(opts, aicommon.WithAIWorkSpaceID(i.GetWorkSpaceId()))
	}
	masterDisabled, builtinDisabled := aicommon.ResolveCommandSecuritySwitches(i, currentAIGlobalConfig())
	opts = append(opts,
		aicommon.WithDisableCommandSecurityRules(masterDisabled),
		aicommon.WithDisableBuiltinSyntaxFlowRules(builtinDisabled),
	)
	if i.EnableFunctionCallMode != nil {
		opts = append(opts, aicommon.WithEnableFunctionCallMode(i.GetEnableFunctionCallMode()))
	}
	codingConfig, err := codingConfigFromStartParams(i, worktree)
	if err != nil {
		return nil, err
	}
	opts = append(opts, aicommon.WithAgentMode(i.GetAgentMode()), aicommon.WithCodingConfig(codingConfig))
	enableMultiAgent, goalModeEnabled, goalMinIterations, maxSubAgents := resolveAIExecutionStrategy(i)
	if i.DisallowRequireForUserPrompt {
		opts = append(opts, aicommon.WithAllowRequireForUserInteract(false))
	} else {
		opts = append(opts, aicommon.WithAllowRequireForUserInteract(true))
	}

	if i.ReviewPolicy != "" {
		opts = append(opts, aicommon.WithAgreePolicy(aicommon.AgreePolicyType(i.ReviewPolicy)))
	}

	if i.GetAIReviewRiskControlScore() > 0 {
		opts = append(opts, aicommon.WithAgreeAIRiskCtrlScore(i.GetAIReviewRiskControlScore()))
	}

	if i.ReActMaxIteration > 0 {
		maxIterations := i.GetReActMaxIteration()
		// Goal-mode entry-point normalization: raise a too-small ceiling so the
		// finish gate (GoalMinIterations) can open before iterations run out.
		// loop_default.resolveMaxIterations applies the same bump idempotently
		// as a safety net for programmatic (non-gRPC) entry paths.
		if goalModeEnabled {
			maxIterations = aicommon.EnsureGoalModeMaxIterations(maxIterations, goalMinIterations)
		}
		opts = append(opts, aicommon.WithMaxIterationCount(maxIterations))
	}

	// 运行时上下文阈值: 旧字段会被前端默认值占用, 无法表达“使用服务端默认值”。
	if i.GetRuntimeContextSizeLimit() > 0 {
		opts = append(opts, aicommon.WithTimelineContentLimit(int(i.GetRuntimeContextSizeLimit())))
	}

	opts = append(opts, aicommon.WithAllowPlanUserInteract(i.AllowPlanUserInteract), aicommon.WithPlanUserInteractMaxCount(i.PlanUserInteractMaxCount))
	if i.UserInteractLimit > 0 {
		opts = append(opts, aicommon.WithPerTaskUserInteractiveLimitedTimes(i.UserInteractLimit))
	}

	if i.GetDisableToolUse() {
		opts = append(opts, aicommon.WithDisableToolUse(true))
	}
	if i.GetEnableAISearchTool() {
		opts = append(opts, aid.WithAiToolsSearchTool())
	}
	if enableMultiAgent {
		opts = append(opts,
			aicommon.WithEnableMultiAgentMode(true),
			aicommon.WithMaxSubAgents(maxSubAgents),
		)
	}
	if len(i.GetExcludeToolNames()) > 0 {
		opts = append(opts, aicommon.WithDisableToolsName(i.GetExcludeToolNames()...))
	}
	if len(i.GetIncludeSuggestedToolNames()) > 0 {
		opts = append(opts, aicommon.WithEnableToolsName(i.GetIncludeSuggestedToolNames()...))
	}
	if len(i.GetIncludeSuggestedToolKeywords()) > 0 {
		opts = append(opts, aicommon.WithKeywords(i.GetIncludeSuggestedToolKeywords()...))
	}

	if !i.GetDisableAISearchForge() {
		opts = append(opts, aid.WithAiForgeSearchTool())
	}

	// EnablePlan 晚于 DisableAISearchForge 应用，用于控制 PE / 蓝图动作；与 AI 搜索 Forge 工具独立。
	// StartParams 指定了 Forge（mention 智能体）时强制开启：forge 执行必经 PE，
	// 不能让缺省零值把蓝图动作关掉、导致 AI 看不到 forge 列表而直接作答。
	if i.GetForgeName() != "" {
		opts = append(opts, aicommon.WithEnablePlanAndExec(true))
		if i.GetEnablePlan() {
			opts = append(opts, coordinator.WithNativeHelpers())
		}
	} else {
		opts = append(opts, aicommon.WithEnablePlanAndExec(i.GetEnablePlan()))
		if i.GetEnablePlan() {
			opts = append(opts, coordinator.WithNativeHelpers())
		}
	}
	if i.GetEnableDetachedPlan() {
		opts = append(opts, aicommon.WithEnableDetachedPlan(true))
	}

	if i.GetAICallTokenLimit() > 0 {
		opts = append(opts, aicommon.WithAiCallTokenLimit(int64(i.GetAICallTokenLimit())))
	}

	if i.GetDisableToolIntervalReview() {
		opts = append(opts, aicommon.WithDisableToolCallerIntervalReview(true))
	}
	if i.GetSyncPerceptionTrigger() {
		opts = append(opts, aicommon.WithSyncPerceptionTrigger(true))
	}
	if goalModeEnabled || i.GetStrategy() != nil {
		opts = append(opts,
			aicommon.WithEnableGoalMode(goalModeEnabled),
			aicommon.WithGoalMinIterations(goalMinIterations),
		)
		strategy := i.GetStrategy()
		if strategy != nil {
			opts = append(opts,
				aicommon.WithGoalDurationSeconds(strategy.GetGoalDurationSeconds()),
				aicommon.WithGoalAcceptanceCriteria(strategy.GetGoalAcceptanceCriteria()),
			)
		}
	}

	if i.GetUserPresetPrompt() != "" {
		opts = append(opts, aicommon.WithUserPresetPrompt(i.GetUserPresetPrompt()))
	}

	if i.GetPlanExecTaskConcurrency() > 0 {
		opts = append(opts, aicommon.WithPlanExecTaskConcurrency(int(i.GetPlanExecTaskConcurrency())))
	}

	if i.GetUserPlanPrompt() != "" {
		opts = append(opts, aicommon.WithPlanPrompt(i.GetUserPlanPrompt()))
	}

	if i.GetSource() != "" {
		opts = append(opts, aicommon.WithSessionSource(i.GetSource()))
	}

	if caps := aicommon.ParseEnabledCapabilitiesFromProto(i); len(caps) > 0 {
		opts = append(opts, aicommon.WithEnabledCapabilities(caps...))
	}

	// 记忆 triage 后端强制禁用（本次需求：默认关闭记忆，不构建/入库/检索记忆）。
	// 前端将来如需开启，需显式解除此处强制并恢复按 proto 值传参。
	opts = append(opts, aicommon.WithDisableMemoryTriage(true))

	return opts, nil
}

func resolveAIExecutionStrategy(i *ypb.AIStartParams) (enableMultiAgent bool, enableGoalMode bool, goalMinIterations int64, maxSubAgents int64) {
	if i == nil {
		return false, false, aicommon.DefaultGoalMinIterations, aicommon.DefaultMaxSubAgentConcurrency
	}
	if strategy := i.GetStrategy(); strategy != nil {
		enableMultiAgent = strategy.GetEnableMultiAgent()
		enableGoalMode = strategy.GetEnableGoalMode()
		goalMinIterations = strategy.GetGoalMinIterations()
		maxSubAgents = strategy.GetMaxSubAgents()
	}
	if i.GetStrategy() == nil {
		goalMinIterations = aicommon.DefaultGoalMinIterations
	} else {
		goalMinIterations = aicommon.NormalizeGoalMinIterations(goalMinIterations)
	}
	return
}

// ResolveSessionStartParams optionally overlays request parameters on the
// durable session config. Keeping this in the runtime package gives every
// transport and background caller identical startup semantics.
func ResolveSessionStartParams(db *gorm.DB, sessionID string, request *ypb.AIStartParams, preferCached bool) (*ypb.AIStartParams, error) {
	if request == nil {
		request = &ypb.AIStartParams{}
	}
	if !preferCached || db == nil || strings.TrimSpace(sessionID) == "" {
		return request, nil
	}

	if _, err := yakit.GetAISessionMetaBySessionID(db, sessionID); err != nil {
		if gorm.IsRecordNotFoundError(err) {
			return request, nil
		}
		return nil, err
	}

	cached, err := yakit.GetAISessionMetaStartParamsBySessionID(db, sessionID)
	if err != nil {
		return nil, err
	}
	if cached == nil {
		return request, nil
	}
	return yakit.MergeCachedAISessionStartParams(cached, request), nil
}
