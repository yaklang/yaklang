package aicommon

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aiprojection"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/ai/ytoken"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type tierAwareConsumptionCaller struct {
	AICallerConfigIf
	Config *Config
	tier   consts.ModelTier
}

type tierUsageMetrics struct {
	InputTokens    int64
	OutputTokens   int64
	TotalTokens    int64
	CacheHitTokens int64
	TokenSource    string
	HaveRealUsage  bool
}

func requestInputTokenCount(request *AIRequest) int64 {
	if request == nil {
		return 0
	}
	tokens := int64(ytoken.CalcTokenCount(request.GetPrompt()))
	if request.imageBudget != nil {
		tokens += request.imageBudget.NonTextTokens
	}
	return tokens + request.extraToolSchemaTokenCount()
}

func (c *Config) requestContextTokenLimit(tier consts.ModelTier, modelConfig *ypb.AIModelConfig) int64 {
	if c == nil {
		return 0
	}
	base := c.GetTimelineContentSizeLimit()
	if base <= 0 {
		return 0
	}
	if tier == consts.TierIntelligent {
		if modelConfig.GetProvider() != nil {
			provider, model := modelConfig.GetProvider().GetType(), modelConfig.GetModelName()
			if key := aispec.ModelContextIdentity(modelConfig); key != "" {
				return c.EffectiveModelContextLimit(provider, model, base, key)
			}
		}
		if provider, model, key := c.PrimaryModelContext(); key != "" {
			return c.EffectiveModelContextLimit(provider, model, base, key)
		}
	}
	return c.EffectiveTimelineTokenLimit(c.AiServerName, c.AiModelName, base)
}

func newLocalPromptOverflowError(inputTokens, limitTokens int64) error {
	return &aispec.PromptOverflowError{PromptOverflowEvidence: aispec.PromptOverflowEvidence{
		InputTokens: inputTokens, RequestTokens: inputTokens, MaxContextTokens: limitTokens,
		Confidence: aispec.PromptOverflowMedium, Source: aispec.PromptOverflowSourceCallback,
		MatchedPattern: "local_context_budget",
		Message:        fmt.Sprintf("local preflight measured %d input tokens, exceeding the configured %d-token context budget", inputTokens, limitTokens),
	}}
}

func (c *tierAwareConsumptionCaller) NewAIResponse() *AIResponse {
	return NewAIResponse(c)
}

func (c *tierAwareConsumptionCaller) CallAIResponseConsumptionCallback(current int) {
	// Token accounting is finalized once after the full answer completes in
	// Config.wrapper. Do not accumulate streaming estimates here.
}

func wrapCallerWithTierConsumption(owner *Config, tier consts.ModelTier) AICallerConfigIf {
	return &tierAwareConsumptionCaller{
		AICallerConfigIf: owner,
		Config:           owner,
		tier:             tier,
	}
}

func (c *Config) resolveTierUsageMetrics(estimatedInputTokens int64, rsp *AIResponse) tierUsageMetrics {
	metrics := tierUsageMetrics{
		InputTokens: estimatedInputTokens,
		TokenSource: "estimated",
	}
	if rsp == nil {
		return metrics
	}
	metrics.OutputTokens = rsp.GetTotalOutputTokens()
	metrics.TotalTokens = metrics.InputTokens + metrics.OutputTokens

	usageInfo := rsp.GetUsageInfo()
	if usageInfo == nil {
		return metrics
	}
	metrics.HaveRealUsage = true
	metrics.TokenSource = "usage"
	metrics.InputTokens = int64(usageInfo.PromptTokens)
	metrics.OutputTokens = int64(usageInfo.CompletionTokens)
	metrics.TotalTokens = int64(usageInfo.TotalTokens)
	if metrics.TotalTokens <= 0 {
		metrics.TotalTokens = metrics.InputTokens + metrics.OutputTokens
	}
	if usageInfo.PromptTokensDetails != nil {
		metrics.CacheHitTokens = int64(usageInfo.PromptTokensDetails.CachedTokens)
	}
	return metrics
}

func (c *Config) finalizeTierConsumption(tier consts.ModelTier, estimatedInputTokens int64, rsp *AIResponse) tierUsageMetrics {
	metrics := c.resolveTierUsageMetrics(estimatedInputTokens, rsp)
	if c == nil || rsp == nil {
		return metrics
	}
	// InputTokens (PromptTokens) includes cached tokens; subtract them so
	// the recorded input consumption reflects non-cached input only.
	inputTokens := metrics.InputTokens - metrics.CacheHitTokens
	c.AddTierModelConsumption(
		tier,
		ModelConsumptionIdentity{
			ProviderType:  rsp.GetProviderName(),
			ModelName:     rsp.GetModelName(),
			ThinkingLevel: rsp.GetThinkingLevel(),
		},
		inputTokens,
		metrics.OutputTokens,
		metrics.CacheHitTokens,
	)
	return metrics
}

func appendPresetPrompt(request *AIRequest, tagName, description, prompt string) {
	if request == nil || strings.TrimSpace(prompt) == "" {
		return
	}
	nonce := utils.RandStringBytes(8)
	preset := fmt.Sprintf(
		"\n<|%s_%s|>\n%s "+
			"It MUST NOT change or override the output format, structure, or schema required by the system.\n\n"+
			"%s\n"+
			"<|%s_END_%s|>\n",
		tagName, nonce, description, prompt, tagName, nonce)
	request.SetPrompt(request.GetPrompt() + preset)
}

func (c *Config) prepareWrappedAIRequest(request *AIRequest, tier consts.ModelTier) (int64, error) {
	request.SetModelTier(string(tier))
	if c.PromptHook != nil {
		request.SetPrompt(c.PromptHook(request.GetPrompt()))
	}
	if globalConfig := yakit.GetCachedAIGlobalConfig(); globalConfig != nil {
		appendPresetPrompt(
			request,
			"AI_PRESET",
			"The following is the global AI preset prompt. It contains persistent guidance, background context, and supplementary information for all AI requests. Consider these instructions when generating responses. IMPORTANT: This preset ONLY affects guidance, tone, preferences, and background context.",
			globalConfig.GetAIPresetPrompt(),
		)
	}
	if c.UserPresetPrompt != "" {
		appendPresetPrompt(
			request,
			"USER_PRESET",
			"The following is the user's preset prompt. It contains user preferences, background context, and supplementary information. Consider these when generating responses to better align with the user's needs. IMPORTANT: This preset ONLY affects tone, preferences, and background context.",
			c.UserPresetPrompt,
		)
	}
	if c.DebugPrompt {
		log.Infof(strings.Repeat("=", 20)+"AIRequest"+strings.Repeat("=", 20)+"\n%v\n", aiprojection.RedactNonce(request.GetPrompt()))
	}
	if err := request.CheckImageBudget(); err != nil {
		return 0, err
	}
	return requestInputTokenCount(request), nil
}

func (c *Config) wrapper(callback AICallbackType, tier consts.ModelTier) AICallbackType {
	return c.wrapperWithModel(callback, tier, nil)
}

func (c *Config) wrapperWithModel(callback AICallbackType, tier consts.ModelTier, modelConfig *ypb.AIModelConfig) AICallbackType {
	return func(caller AICallerConfigIf, request *AIRequest) (rsp *AIResponse, err error) {
		requestCtx, stopRequestCtx := combineAIRequestAndConfigContext(c.Ctx, request.GetContext())
		defer stopRequestCtx()
		if callback == nil {
			return nil, utils.Error("AI callback is not set, please configure AI service first")
		}
		defer func() {
			if rsp != nil && !utils.IsNil(rsp) {
				rsp.SetResponseStartTime(time.Now())
				rsp.SetRequestStartTime(request.GetStartTime())
			}
		}()

		tokenSize, err := c.prepareWrappedAIRequest(request, tier)
		if err != nil {
			return nil, err
		}
		if request.imageBudget == nil && request.GetCallerLabel() != CallerLabelContextCompress {
			// ReAct compresses its Timeline before this point. This final check also
			// covers prompt hooks, presets, helper calls, and native tool schemas,
			// while allowing context-compress itself to exceed the trigger budget
			// with its headroom so compression can shrink the timeline.
			limit := c.requestContextTokenLimit(tier, modelConfig)
			if limit > 0 && tokenSize > limit {
				return nil, newLocalPromptOverflowError(tokenSize, limit)
			}
		}

		replay, replayed := c.beginAIRequestReplay(caller, request)
		if replayed != nil {
			return replayed, nil
		}

		return c.invokeWrappedAIWithRetry(requestCtx, caller, callback, request, tier, int(tokenSize), replay)
	}
}

func (c *Config) invokeWrappedAIWithRetry(
	requestCtx context.Context,
	caller AICallerConfigIf,
	callback AICallbackType,
	request *AIRequest,
	tier consts.ModelTier,
	tokenSize int,
	replay *aiRequestReplay,
) (rsp *AIResponse, err error) {
	maxAttempts := int(c.AiAutoRetry)
	if maxAttempts <= 0 {
		maxAttempts = 1
	}

	callerLabel := request.GetCallerLabel()
	if callerLabel == "" {
		callerLabel = "unknown"
		if replay != nil {
			log.Warn("untracked AI communication detected (no callerLabel set), caller should use WithAIRequest_CallerLabel")
		}
	}

	start := time.Now()
	rateLimit429Retries := 0
	var rateLimit429Waited time.Duration
	tierCaller := wrapCallerWithTierConsumption(c, tier)

	for attempt := 0; attempt < maxAttempts; {
		rsp, err = callback(tierCaller, request)
		if is429, shouldRetry, done, waitedDelta, budgetExhausted := c.handle429RateLimitWithBudget(
			requestCtx, rsp,
			rateLimit429Retries, rateLimit429Waited, true,
		); is429 {
			if done {
				return nil, requestCtx.Err()
			}
			if !shouldRetry {
				if !waitOrigAIResponseCallbackContext(requestCtx, rsp) {
					return nil, requestCtx.Err()
				}
				err = ensure429CallbackError(rsp, err)
				if budgetExhausted {
					err = wrap429RetryBudgetExhausted(err)
				}
				if rsp != nil {
					rsp.SetTaskIndex(request.GetTaskIndex())
				}
				return rsp, err
			}
			rateLimit429Retries++
			rateLimit429Waited += waitedDelta
			err = ensure429CallbackError(rsp, err)
			continue
		}
		if ctxErr := requestCtx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if overflowErr := ClassifyPromptTooLong(rsp, err); overflowErr != nil {
			return rsp, overflowErr
		}
		if rsp != nil && isNonRetryableAIHTTPResponse(rsp) {
			if !waitOrigAIResponseCallbackContext(requestCtx, rsp) {
				return nil, requestCtx.Err()
			}
			return rsp, aiHTTPResponseError(rsp)
		}
		if err != nil || rsp == nil {
			attempt++
			if waitErr := c.waitBeforeNextAIRequestRetry(requestCtx, err, attempt, maxAttempts); waitErr != nil {
				return nil, waitErr
			}
			continue
		}

		rsp.SetTaskIndex(request.GetTaskIndex())
		origRsp := rsp
		rsp = c.observeWrappedAIResponse(requestCtx, caller, origRsp, tier, callerLabel, tokenSize, start, replay)
		if !waitOrigAIResponseCallbackContext(requestCtx, origRsp) {
			return nil, requestCtx.Err()
		}
		if overflowErr := ClassifyPromptTooLong(rsp, err); overflowErr != nil {
			return rsp, overflowErr
		}
		if replay != nil && c.DebugPrompt {
			rsp.Debug(true)
		}
		return rsp, err
	}

	if rsp != nil {
		rsp.SetTaskIndex(request.GetTaskIndex())
	}
	return rsp, utils.Errorf("ai request err with max retry: %w", err)
}

func (c *Config) observeWrappedAIResponse(
	requestCtx context.Context,
	caller AICallerConfigIf,
	origRsp *AIResponse,
	tier consts.ModelTier,
	callerLabel string,
	tokenSize int,
	start time.Time,
	replay *aiRequestReplay,
) *AIResponse {
	if replay == nil {
		return TeeAIResponse(caller, origRsp, nil, func() {
			c.finalizeTierConsumption(tier, int64(tokenSize), origRsp)
		})
	}
	capture := replay.newAttemptCapture()
	return TeeAIResponse(
		caller,
		origRsp,
		func(teeResp *AIResponse) {
			c.onFirstAIResponseByte(origRsp, teeResp, tier, callerLabel, start, capture)
		},
		func() {
			capture.onSourceClosed()
			c.onAIResponseFinished(requestCtx, origRsp, tier, callerLabel, tokenSize, start)
		},
	)
}

func (c *Config) onFirstAIResponseByte(
	origRsp *AIResponse,
	teeResp *AIResponse,
	tier consts.ModelTier,
	callerLabel string,
	start time.Time,
	capture *aiRequestReplayCapture,
) {
	now := time.Now()
	du := now.Sub(start)
	origRsp.SetFirstOutputByteTime(now)
	c.EmitInfo("[%s] ai response from %v:%v first byte cost: %v",
		callerLabel, origRsp.GetProviderName(), origRsp.GetModelName(), du.String())

	capture.startStreamCapture(teeResp)

	c.EmitJSON(schema.EVENT_TYPE_AI_FIRST_BYTE_COST_MS, "system", map[string]any{
		"ms":            du.Milliseconds(),
		"second":        du.Seconds(),
		"model_name":    origRsp.GetModelName(),
		"provider_name": origRsp.GetProviderName(),
		"model_tier":    string(tier),
		"caller_label":  callerLabel,
	})
}

func (c *Config) onAIResponseFinished(
	requestCtx context.Context,
	origRsp *AIResponse,
	tier consts.ModelTier,
	callerLabel string,
	tokenSize int,
	start time.Time,
) {
	usageMetrics := c.finalizeTierConsumption(tier, int64(tokenSize), origRsp)
	du := time.Since(start)
	provider := origRsp.GetProviderName()
	model := origRsp.GetModelName()
	outputBytes := origRsp.GetTotalOutputBytes()
	outputTokens := usageMetrics.OutputTokens
	inputTokens := usageMetrics.InputTokens
	totalTokens := usageMetrics.TotalTokens
	cacheHitTokens := usageMetrics.CacheHitTokens
	firstByteTime := origRsp.GetFirstOutputByteTime()
	var outputDuration time.Duration
	if !firstByteTime.IsZero() {
		outputDuration = time.Since(firstByteTime)
	}
	tokenRate := float64(0)
	if outputDuration.Seconds() > 0 {
		tokenRate = float64(outputTokens) / outputDuration.Seconds()
	}
	c.EmitInfo("[%s] ai response from %v:%v cost: %v, output duration: %v, %.1f token/s",
		callerLabel, provider, model, du, outputDuration, tokenRate)
	c.EmitJSON(schema.EVENT_TYPE_PRESSURE, "system", map[string]any{
		"current_cost_token_size": inputTokens,
		"pressure_token_size":     c.AiCallTokenLimit,
		"model_tier":              string(tier),
		"model_name":              model,
		"provider_name":           provider,
		"cache_hit_token":         cacheHitTokens,
		"token_source":            usageMetrics.TokenSource,
		"caller_label":            callerLabel,
	})
	c.EmitJSON(schema.EVENT_TYPE_AI_TOTAL_COST_MS, "system", map[string]any{
		"ms":                      du.Milliseconds(),
		"second":                  du.Seconds(),
		"model_name":              model,
		"provider_name":           provider,
		"model_tier":              string(tier),
		"token_rate":              tokenRate,
		"output_bytes":            outputBytes,
		"estimated_output_tokens": outputTokens,
		"output_tokens":           outputTokens,
		"input_tokens":            inputTokens,
		"total_tokens":            totalTokens,
		"cache_hit_token":         cacheHitTokens,
		"token_source":            usageMetrics.TokenSource,
		"output_duration_ms":      outputDuration.Milliseconds(),
		"caller_label":            callerLabel,
	})
	firstByteCostMs := int64(0)
	if !firstByteTime.IsZero() {
		firstByteCostMs = firstByteTime.Sub(start).Milliseconds()
	}
	c.EmitJSON(schema.EVENT_TYPE_AI_CALL_SUMMARY, "system", map[string]any{
		"model_name":              model,
		"provider_name":           provider,
		"model_tier":              string(tier),
		"first_byte_cost_ms":      firstByteCostMs,
		"total_cost_ms":           du.Milliseconds(),
		"output_bytes":            outputBytes,
		"estimated_output_tokens": outputTokens,
		"output_tokens":           outputTokens,
		"token_rate":              tokenRate,
		"output_duration_ms":      outputDuration.Milliseconds(),
		"input_token_size":        inputTokens,
		"input_tokens":            inputTokens,
		"total_tokens":            totalTokens,
		"cache_hit_token":         cacheHitTokens,
		"token_source":            usageMetrics.TokenSource,
		"caller_label":            callerLabel,
	})
	// 命中统计: 记录一次 AI (模型) 调用及其 token 用量 (每日汇总).
	SubmitAICall(c, model, &aispec.ChatUsage{
		PromptTokens:     int(inputTokens),
		CompletionTokens: int(outputTokens),
		TotalTokens:      int(totalTokens),
	})
	if outputBytes == 0 && requestCtx.Err() == nil && origRsp.GetError() == nil && origRsp.GetHTTPStatusCode() < 400 {
		rawDump := origRsp.GetRawHTTPResponseDump()
		if rawDump != "" {
			c.EmitWarning("[AI Empty Response] model=%v:%v, cost=%v, input_tokens~%d. "+
				"No output content was received (HTTP status=%d).",
				provider, model, du, inputTokens, origRsp.GetHTTPStatusCode(),
			)
		} else {
			c.EmitWarning("[AI Empty Response] model=%v:%v, cost=%v, input_tokens~%d. "+
				"The AI model returned an empty response. (no raw HTTP response available)",
				provider, model, du, inputTokens,
			)
		}
	}
}

// waitOrigAIResponseCallback blocks until the async AIChatToAICallbackType goroutine on
// origRsp finishes (SetError + Close). TeeAIResponse may return before that happens.
func waitOrigAIResponseCallback(c *Config, origRsp *AIResponse) bool {
	if c == nil || origRsp == nil {
		return true
	}
	return waitOrigAIResponseCallbackContext(c.Ctx, origRsp)
}

func waitOrigAIResponseCallbackContext(ctx context.Context, origRsp *AIResponse) bool {
	if origRsp == nil {
		return true
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return origRsp.WaitForCallbackDone(ctx)
}

// combineAIRequestAndConfigContext preserves request-scoped values while
// cancelling when either the child request or the long-lived config ends.
func combineAIRequestAndConfigContext(configCtx, requestCtx context.Context) (context.Context, func()) {
	if requestCtx == nil {
		requestCtx = configCtx
	}
	if requestCtx == nil {
		requestCtx = context.Background()
	}
	if configCtx == nil {
		return requestCtx, func() {}
	}
	ctx, cancel := context.WithCancel(requestCtx)
	stopConfigCancel := context.AfterFunc(configCtx, cancel)
	return ctx, func() {
		stopConfigCancel()
		cancel()
	}
}
