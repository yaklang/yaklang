package aicommon

import (
	"bytes"
	"context"
	"fmt"
	"github.com/yaklang/yaklang/common/ai/aid/aiprojection"
	"io"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aiddb"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/ai/ytoken"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

type tierAwareConsumptionCaller struct {
	*Config
	tier consts.ModelTier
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

func (c *Config) requestContextTokenLimit(tier consts.ModelTier, request *AIRequest) int64 {
	if c == nil {
		return 0
	}
	base := c.GetTimelineContentSizeLimit()
	if base <= 0 {
		return 0
	}
	if tier == consts.TierIntelligent {
		if request != nil && request.qualityModelConfig != nil && request.qualityModelConfig.GetProvider() != nil {
			modelConfig := request.qualityModelConfig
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
		Config: owner,
		tier:   tier,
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

func (c *Config) wrapper(i AICallbackType, tier consts.ModelTier) AICallbackType {
	outConfig := c
	return func(config AICallerConfigIf, request *AIRequest) (rsp *AIResponse, err error) {
		requestCtx, stopRequestCtx := combineAIRequestAndConfigContext(c.Ctx, request.GetContext())
		defer stopRequestCtx()
		// check if callback is nil before calling
		if i == nil {
			return nil, utils.Error("AI callback is not set, please configure AI service first")
		}

		defer func() {
			// set rsp start time
			if rsp != nil && !utils.IsNil(rsp) {
				rsp.SetResponseStartTime(time.Now())
				rsp.SetRequestStartTime(request.GetStartTime())
			}
		}()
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
			return nil, err
		}
		tokenSize := requestInputTokenCount(request)
		if request.imageBudget == nil && request.GetCallerLabel() != CallerLabelContextCompress {
			// ReAct compresses its Timeline before this point. This final check also
			// covers prompt hooks, presets, helper calls, and native tool schemas,
			// while allowing context-compress itself to exceed the trigger budget
			// with its headroom so compression can shrink the timeline.
			limit := c.requestContextTokenLimit(tier, request)
			if limit > 0 && tokenSize > limit {
				return nil, newLocalPromptOverflowError(tokenSize, limit)
			}
		}

		maxAttempts := int(c.AiAutoRetry)
		if maxAttempts <= 0 {
			maxAttempts = 1
		}
		// 不需要 checkpoint 的请求直接执行就好
		if request.IsDetachedCheckpoint() {
			for _idx := 0; _idx < maxAttempts; {
				rsp, err = i(wrapCallerWithTierConsumption(outConfig, tier), request)
				if is429, shouldRetry, done := c.handle429RateLimitContext(requestCtx, rsp); is429 {
					err = ensure429CallbackError(rsp, err)
					if done {
						return nil, requestCtx.Err()
					}
					if !shouldRetry {
						_idx++
					}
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
					_idx++
					if waitErr := c.waitBeforeNextAIRequestRetry(requestCtx, err, _idx, maxAttempts); waitErr != nil {
						return nil, waitErr
					}
					continue
				}
				rsp.SetTaskIndex(request.GetTaskIndex())
				origRsp := rsp
				rsp = TeeAIResponse(config, rsp, nil, func() {
					c.finalizeTierConsumption(tier, int64(tokenSize), origRsp)
				})
				if !waitOrigAIResponseCallbackContext(requestCtx, origRsp) {
					return nil, requestCtx.Err()
				}
				if overflowErr := ClassifyPromptTooLong(rsp, err); overflowErr != nil {
					return rsp, overflowErr
				}
				return rsp, err
			}
			if rsp != nil {
				rsp.SetTaskIndex(request.GetTaskIndex())
			}
			return rsp, utils.Errorf("ai request err with max retry: %w", err)
		}

		var seq = request.GetSeqId()
		if seq <= 0 {
			seq = outConfig.AcquireId()
			request.CallOnAcquireSeq(seq)
			//aidConfig.EmitInfo("prepare to call ai, create new seq is %v", seq)
		} else {
			outConfig.EmitInfo("prepare to retry call ai, with an existed seq: %v", seq)
		}
		//log.Infof("start to check uuid:%v seq:%v", c.id, seq)
		if ret, ok := yakit.GetAIInteractiveCheckpoint(c.GetDB(), c.id, seq); ok && ret.Finished {
			// checkpoint is finished, return the result
			var rsp *AIResponse
			if config != nil {
				rsp = NewAIResponse(config)
			} else {
				rsp = NewUnboundAIResponse()
			}
			rsp.SetTaskIndex(request.GetTaskIndex())
			rspParams := aiddb.AiCheckPointGetResponseParams(ret)
			rsp.EmitReasonStream(bytes.NewBufferString(rspParams.GetString("reason")))
			rsp.EmitOutputStream(bytes.NewBufferString(rspParams.GetString("output")))
			rsp.Close()
			return rsp, nil
		}

		// create or update a new checkpoint
		cp := c.CreateAIInteractiveCheckpoint(seq)
		err = c.SubmitCheckpointRequest(cp, request.GetPrompt())
		if err != nil {
			c.EmitWarning("ai request save request checkpoint failed err: %v", err)
		}

		callerLabel := request.GetCallerLabel()
		if callerLabel == "" {
			callerLabel = "unknown"
			log.Warn("untracked AI communication detected (no callerLabel set), caller should use WithAIRequest_CallerLabel")
		}

		start := time.Now()
		for _idx := 0; _idx < maxAttempts; {
			rsp, err = i(wrapCallerWithTierConsumption(outConfig, tier), request)
			if is429, shouldRetry, done := c.handle429RateLimitContext(requestCtx, rsp); is429 {
				err = ensure429CallbackError(rsp, err)
				if done {
					return nil, requestCtx.Err()
				}
				if !shouldRetry {
					_idx++
				}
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
				_idx++
				if waitErr := c.waitBeforeNextAIRequestRetry(requestCtx, err, _idx, maxAttempts); waitErr != nil {
					return nil, waitErr
				}
				continue
			}
			rsp.SetTaskIndex(request.GetTaskIndex())

			saveHandler := func(tee *AIResponse) {
				reasonReader, outputReader := tee.GetUnboundStreamReaderEx(nil, nil, nil)
				reason, _ := io.ReadAll(reasonReader)
				output, _ := io.ReadAll(outputReader)
				if !request.HaveSaveCheckpointCallback() {

					err := c.SubmitCheckpointResponse(cp, &AIResponseSimple{
						Reason: string(reason),
						Output: string(output),
					})
					if err != nil {
						outConfig.EmitError("ai request save response checkpoint failed err: %v", err)
					}
				} else {
					request.CallSaveCheckpointCallback(func() (*schema.AiCheckpoint, error) {
						return cp, c.SubmitCheckpointResponse(cp, &AIResponseSimple{
							Reason: string(reason),
							Output: string(output),
						})
					})
				}

			}

			origRsp := rsp
			rsp = TeeAIResponse(config, rsp, func(teeResp *AIResponse) {
				now := time.Now()
				du := now.Sub(start)
				origRsp.SetFirstOutputByteTime(now)
				c.EmitInfo("[%s] ai response from %v:%v first byte cost: %v",
					callerLabel, origRsp.GetProviderName(), origRsp.GetModelName(), du.String())

				outConfig.Add(1)
				go func() {
					defer outConfig.Done()
					saveHandler(teeResp)
				}()

				c.EmitJSON(schema.EVENT_TYPE_AI_FIRST_BYTE_COST_MS, "system", map[string]any{
					"ms":            du.Milliseconds(),
					"second":        du.Seconds(),
					"model_name":    origRsp.GetModelName(),
					"provider_name": origRsp.GetProviderName(),
					"model_tier":    string(tier),
					"caller_label":  callerLabel,
				})
			}, func() {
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
			})
			if !waitOrigAIResponseCallbackContext(requestCtx, origRsp) {
				return nil, requestCtx.Err()
			}
			if overflowErr := ClassifyPromptTooLong(rsp, err); overflowErr != nil {
				return rsp, overflowErr
			}
			if c.DebugPrompt {
				rsp.Debug(true)
			}
			return rsp, err
		}
		if rsp != nil {
			rsp.SetTaskIndex(request.GetTaskIndex())
		}
		return rsp, utils.Errorf("ai request err with max retry: %w", err)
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

type AIResponseSimple struct {
	Reason string `json:"reason"`
	Output string `json:"output"`
}
