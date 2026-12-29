package aicommon

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils"
)

// waitForHeadersAndCheck429 may block until headers arrive or ctx is cancelled.
// Use only where the callback is expected to signal HTTP header readiness.
func waitForHeadersAndCheck429(ctx context.Context, rsp *AIResponse) bool {
	if rsp == nil {
		return false
	}
	rsp.WaitForHTTPHeaders(ctx)
	return rsp.GetHTTPStatusCode() == 429
}

func normalizeTransactionPostHandlerError(rsp *AIResponse, err error) error {
	if err == nil || rsp == nil {
		return err
	}
	if rsp.GetHTTPStatusCode() >= 400 || rsp.GetError() != nil {
		return err
	}
	lower := strings.ToLower(err.Error())
	if rsp.GetTotalOutputBytes() != 0 {
		return err
	}
	if strings.Contains(lower, "action type is empty") ||
		strings.Contains(lower, "action @action not found or invalid") ||
		strings.Contains(lower, `action resolution failed: requested="<missing>"`) {
		provider := strings.TrimSpace(rsp.GetProviderName())
		model := strings.TrimSpace(rsp.GetModelName())
		if provider != "" || model != "" {
			return utils.Wrapf(err, "ai model returned empty response (provider=%s model=%s)", provider, model)
		}
		return utils.Wrapf(err, "ai model returned empty response")
	}
	return err
}

func isNonRetryableAIHTTPResponse(rsp *AIResponse) bool {
	status := rsp.GetHTTPStatusCode()
	// Request/authentication errors cannot be repaired by replaying the same
	// request. Keep transient timeout, conflict, early-data and rate limits.
	return status >= 400 && status < 500 && status != 408 && status != 409 && status != 425 && status != 429
}

func CallAITransaction(
	c AICallerConfigIf,
	prompt string,
	callAi func(*AIRequest) (*AIResponse, error),
	postHandler func(rsp *AIResponse) error,
	requestOpts ...AIRequestOption,
) error {
	return callAITransaction(c, prompt, callAi, postHandler, nil, requestOpts...)
}

func CallAITransactionWithFailureExtra(
	c AICallerConfigIf,
	prompt string,
	callAi func(*AIRequest) (*AIResponse, error),
	postHandler func(rsp *AIResponse) error,
	failureExtra map[string]any,
	requestOpts ...AIRequestOption,
) error {
	return callAITransaction(c, prompt, callAi, postHandler, failureExtra, requestOpts...)
}

func callAITransaction(
	c AICallerConfigIf,
	prompt string,
	callAi func(*AIRequest) (*AIResponse, error),
	postHandler func(rsp *AIResponse) error,
	failureExtra map[string]any,
	requestOpts ...AIRequestOption,
) error {
	// Honour a caller-reserved sequence. Batch parameter generation allocates
	// sequences in model order before launching goroutines.
	seedRequest := NewAIRequest("", requestOpts...)
	callerOnAcquireSeq := seedRequest.onAcquireSeq
	transactionCtx, stopTransactionCtx := combineAIRequestAndConfigContext(c.GetContext(), seedRequest.GetContext())
	defer stopTransactionCtx()
	seq := seedRequest.GetSeqId()
	var replayCommitter AIRequestReplayCommitFunc
	var transactionStateMu sync.Mutex
	getSeq := func() int64 {
		transactionStateMu.Lock()
		defer transactionStateMu.Unlock()
		return seq
	}
	var trcRetry int64 = 3
	if c != nil {
		trcRetry = c.GetAITransactionAutoRetryCount()
	}
	if trcRetry <= 0 {
		trcRetry = 3
	}
	var postHandlerErr error
	var retryCorrectionErr error
	var outputRecoveryAttempts int
	var lastErr error
	var lastCallAiErr error // 保留 API 调用错误，防止被 postHandler 错误覆盖
	var lastRsp *AIResponse
	var lastReq *AIRequest
	var nonRetryableHTTPFailure bool
	var promptOverflowFailure bool
	var unrecoverableInputFailure bool
	rateLimit429Retries := 0
	var rateLimit429Waited time.Duration

	// attemptHistory records every attempt (including 429 rate-limit retries) so
	// that the final failure message can expose the full retry history to the
	// caller instead of only the last attempt.
	var attemptHistory []transactionAttemptRecord

	emitter := c.GetEmitter()
	bindEmitter := func(rsp *AIResponse) *Emitter {
		if rsp == nil {
			return emitter
		}
		return rsp.BindEmitter(emitter)
	}

	requestOpts = append(requestOpts,
		WithAIRequest_OnAcquireSeq(func(i int64) {
			transactionStateMu.Lock()
			seq = i
			transactionStateMu.Unlock()
			if callerOnAcquireSeq != nil {
				callerOnAcquireSeq(i)
			}
		}),
		WithAIRequest_DeferReplayCommit(func(commitFn AIRequestReplayCommitFunc) {
			transactionStateMu.Lock()
			defer transactionStateMu.Unlock()
			replayCommitter = commitFn
		}),
	)

	for i := int64(0); i < trcRetry; {
		if err := transactionCtx.Err(); err != nil {
			return err
		}
		if c.IsCtxDone() {
			return c.GetContext().Err()
		}
		finalPrompt := c.RetryPromptBuilder(prompt, retryCorrectionErr)

		utils.Debug(func() {
			if i == 0 {
				emitter.EmitInfo("[DEBUG] AI Transaction Prompt (seq=%d, attempt=%d):\n%s", getSeq(), i+1, finalPrompt)
			} else {
				emitter.EmitInfo("[DEBUG] AI Transaction Prompt Retry (seq=%d, attempt=%d):\n%s", getSeq(), i+1, utils.ShrinkString(finalPrompt, 512))
			}
		})

		aiReq := NewAIRequest(
			finalPrompt,
			append(requestOpts, WithAIRequest_SeqId(getSeq()))...,
		)
		lastReq = aiReq
		aiReq.retryTrace = &retryResponseTrace{}
		recordAttempt := func(attempt int64, callErr error, response *AIResponse) transactionAttemptRecord {
			rec := buildAttemptRecord(attempt, finalPrompt, callErr, response)
			aiReq.retryTrace.fillRecord(&rec)
			return rec
		}
		transactionStateMu.Lock()
		replayCommitter = nil
		transactionStateMu.Unlock()
		rsp, err := callAi(aiReq)
		// Observe asynchronous provider errors before classifying a nil callback error.
		if err == nil && rsp != nil && !rsp.WaitForCallbackDone(transactionCtx) {
			return transactionCtx.Err()
		}
		err = ensure429CallbackError(rsp, err)
		// A request-scoped cancellation is a terminal control signal, not an AI
		// failure. Check it before classifying callAi errors so a task finishing
		// while the provider is in flight cannot emit a misleading model-error
		// event or enter the retry loop.
		if ctxErr := transactionCtx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			if isNonRetryableAIHTTPResponse(rsp) && !rsp.WaitForCallbackDone(transactionCtx) {
				return transactionCtx.Err()
			}
			if overflowErr := classifyTransactionPromptOverflow(transactionCtx, c, rsp, err); overflowErr != nil {
				err = overflowErr
			}
			// Transport failures do not reject model output. Never recycle an
			// older validation failure or provider/authentication body as advice.
			retryCorrectionErr = nil
			lastErr = err
			lastCallAiErr = err
			lastRsp = rsp
			rspEmitter := bindEmitter(rsp)

			if waitForHeadersAndCheck429(transactionCtx, rsp) {
				if is429RetryBudgetExhausted(err) {
					// wrapper 层已经耗尽 429 重试预算，事务层不再二次放大重试。
					rspEmitter.EmitWarning("429 rate limit retry budget exhausted in wrapper layer (seq=%d), stopping transaction retries", getSeq())
					nonRetryableHTTPFailure = true
				} else if is429Retryable(transactionCtx, rsp) {
					// 频率限流/过载类或无 Retry-After 的普通 429：走有总次数和总时长上限的退避重试。
					waitDuration, maxRetries, maxTotalWait := resolve429RetryPlan(rsp)
					if rateLimit429Retries < maxRetries && rateLimit429Waited < maxTotalWait {
						remaining := maxTotalWait - rateLimit429Waited
						if remaining >= time.Second {
							if waitDuration > remaining {
								waitDuration = remaining
							}
							rspEmitter.EmitWarning("429 rate limit detected in transaction layer (seq=%d), will retry without counting attempt (retry %d/%d, wait %s)", getSeq(), rateLimit429Retries+1, maxRetries, waitDuration)
							attemptHistory = append(attemptHistory, recordAttempt(i+1, err, rsp))
							if waitErr := waitBeforeAIRetry(transactionCtx, c, waitDuration); waitErr != nil {
								return waitErr
							}
							rateLimit429Retries++
							rateLimit429Waited += waitDuration
							continue
						}
					}
					rspEmitter.EmitWarning("429 rate limit retry budget exhausted in transaction layer (seq=%d), stopping transaction retries", getSeq())
					nonRetryableHTTPFailure = true
				} else {
					// 额度耗尽类 429：不可重试，立即结束事务让上层暴露错误。
					rspEmitter.EmitWarning("429 quota exceeded in transaction layer (seq=%d), not retryable", getSeq())
					nonRetryableHTTPFailure = true
				}
			}

			i++
			attemptHistory = append(attemptHistory, recordAttempt(i, err, rsp))
			rspEmitter.EmitError("call ai api error (attempt %d/%d): %v", i, trcRetry, err)
			if IsPromptTooLong(err) {
				promptOverflowFailure = true
				break
			}
			if aispec.IsUnrecoverableInput(err) {
				unrecoverableInputFailure = true
				break
			}
			if nonRetryableHTTPFailure || isNonRetryableAIHTTPResponse(rsp) {
				nonRetryableHTTPFailure = true
				break
			}
			if i < trcRetry {
				if waitErr := waitBeforeTransactionRetry(transactionCtx, c, rspEmitter, i, trcRetry, attemptHistory); waitErr != nil {
					return waitErr
				}
			}
			continue
		}
		if err := transactionCtx.Err(); err != nil {
			return err
		}
		if c.IsCtxDone() {
			return c.GetContext().Err()
		}
		lastRsp = rsp
		// The plain AI output / reason text is captured automatically by
		// AIResponse as the stream is consumed (GetOutputStreamReader /
		// reason-stream goroutine). We can read it directly via
		// GetPlainOutput / GetPlainReason after postHandler finishes — no
		// custom capture hooks needed.
		if ctxErr := transactionCtx.Err(); ctxErr != nil {
			return ctxErr
		}
		if overflowErr := classifyTransactionPromptOverflow(transactionCtx, c, rsp, nil); overflowErr != nil {
			// A stream error is a provider failure, not malformed action output.
			postHandlerErr = overflowErr
		} else if rsp.GetHTTPStatusCode() >= 400 && rsp.GetHTTPStatusCode() != 429 {
			// An HTTP error body is not model output. Do not send it through
			// action parsing and generate secondary "missing @action" errors.
			postHandlerErr = aiHTTPResponseError(rsp)
		} else {
			postHandlerErr = postHandler(rsp)
		}
		// The post-handler may consume a stream with the same request context.
		// If that context was cancelled while parsing, do not reinterpret the
		// cancellation as malformed model output and retry it.
		if ctxErr := transactionCtx.Err(); ctxErr != nil {
			return ctxErr
		}
		// 归一化空响应错误，再与 rsp 的回调错误（由 AIChatToAICallbackType 等设置）合并
		postHandlerErr = normalizeTransactionPostHandlerError(rsp, postHandlerErr)
		postHandlerErr = mergePostHandlerAndCallbackError(postHandlerErr, rsp.GetError())
		if postHandlerErr != nil && consts.IsAIRetryForeverEnabled() && rsp.GetError() == nil &&
			rsp.GetHTTPStatusCode() < 400 && IsRecoverableError(postHandlerErr) {
			// This path rejects model protocol output before action execution.
			// Retain only the latest bounded correction, not an unbounded history.
			rec := recordAttempt(i+1, nil, rsp)
			rec.PostHandlerErr = postHandlerErr
			retryCorrectionErr = &retryCorrectionError{cause: postHandlerErr, attempt: rec}
			bindEmitter(rsp).EmitInfo("模型响应格式不符合要求，等待重新生成；任务仍在运行，可随时停止")
			outputRecoveryAttempts++
			if err := waitBeforeAIRetry(transactionCtx, c, aispec.RetryDelay(outputRecoveryAttempts, "", time.Now())); err != nil {
				return err
			}
			continue
		}
		if postHandlerErr != nil {
			lastErr = postHandlerErr
			i++
			rec := recordAttempt(i, nil, rsp)
			rec.PostHandlerErr = postHandlerErr
			attemptHistory = append(attemptHistory, rec)
			retryCorrectionErr = nil
			if rsp.GetHTTPStatusCode() < 400 &&
				!(rsp.GetError() != nil && rec.PlainOutput == "" && len(rec.ToolCalls) == 0) {
				retryCorrectionErr = &retryCorrectionError{cause: postHandlerErr, attempt: rec}
			}
			rspEmitter := bindEmitter(rsp)
			rspEmitter.EmitError("ai transaction postHandler error (attempt %d/%d): %v", i, trcRetry, postHandlerErr)
			if IsPromptTooLong(postHandlerErr) {
				promptOverflowFailure = true
				// A newer overflow must not be hidden by an earlier transient
				// call error retained for ordinary transaction failures.
				lastCallAiErr = postHandlerErr
				break
			}
			if aispec.IsUnrecoverableInput(postHandlerErr) {
				unrecoverableInputFailure = true
				lastCallAiErr = postHandlerErr
				break
			}
			if isNonRetryableAIHTTPResponse(rsp) {
				nonRetryableHTTPFailure = true
				break
			}
			if i < trcRetry {
				if waitErr := waitBeforeTransactionRetry(transactionCtx, c, rspEmitter, i, trcRetry, attemptHistory); waitErr != nil {
					return waitErr
				}
			}
			continue
		}
		transactionStateMu.Lock()
		commitReplay := replayCommitter
		transactionStateMu.Unlock()
		if commitReplay != nil {
			cp, err := commitReplay()
			if err != nil || cp == nil {
				if ctxErr := transactionCtx.Err(); ctxErr != nil {
					return ctxErr
				}
				emitter.EmitWarning("cannot save ai request replay checkpoint: %v", err)
			}
		}
		return nil
	}

	// 确定最终错误：优先使用 API 调用错误，保留错误链
	finalErr := lastErr
	if lastCallAiErr != nil {
		finalErr = lastCallAiErr
	}

	var modelInfo string
	if lastRsp != nil {
		provider := lastRsp.GetProviderName()
		model := lastRsp.GetModelName()
		if provider != "" || model != "" {
			modelInfo = fmt.Sprintf(" (model: %s:%s)", provider, model)
		}
	}
	finalErrMsg := fmt.Sprintf(
		"[AI Transaction Failed] After %d attempts%s, the AI interaction could not complete.\n"+
			"Last error: %v\n\n"+
			"Suggested actions:\n"+
			"1. Check if the current AI model is working properly\n"+
			"2. Try switching to a different AI model\n"+
			"3. Simplify the task or reduce the prompt complexity\n"+
			"4. Check network connectivity and API rate limits",
		len(attemptHistory), modelInfo, finalErr,
	)
	var tier consts.ModelTier
	if lastReq != nil {
		tier = consts.ModelTier(lastReq.GetModelTier())
	}
	// Attach the full attempt history to the structured failure payload so clients
	// can inspect every retry's error / response. Copy the map to avoid mutating
	// the caller-supplied failureExtra.
	structuredExtra := failureExtra
	if len(attemptHistory) > 0 {
		structuredExtra = make(map[string]any, len(failureExtra)+1)
		for k, v := range failureExtra {
			structuredExtra[k] = v
		}
		attempts := make([]map[string]any, 0, len(attemptHistory))
		for _, r := range attemptHistory {
			attempts = append(attempts, r.ToMap())
		}
		structuredExtra["attempts"] = attempts
	}
	emittedStructuredFailure := EmitAICallFailureIfApplicable(c, tier, lastRsp, finalErr, structuredExtra)
	if lastCallAiErr != nil || nonRetryableHTTPFailure || promptOverflowFailure ||
		(lastRsp != nil && (lastRsp.GetHTTPStatusCode() >= 400 || lastRsp.GetError() != nil)) {
		emitAITransactionFailureNotify(c, lastRsp, finalErr)
	}
	if !emittedStructuredFailure {
		finalErrMsg += formatAttemptHistory(attemptHistory)
		bindEmitter(lastRsp).EmitDefaultStreamEvent("ai-error", strings.NewReader(finalErrMsg), "")
	}

	// The full attempt history is emitted via EmitAICallFailureIfApplicable
	// (structured event) or the fallback stream event above. The returned
	// error stays concise — callers that need the full retry history should
	// consume the emitted events rather than parsing the error string.
	if finalErr != nil {
		if unrecoverableInputFailure {
			return utils.Wrap(finalErr, "non-retryable AI input")
		}
		if promptOverflowFailure {
			return utils.Wrap(finalErr, "non-retryable AI prompt overflow")
		}
		if nonRetryableHTTPFailure {
			return utils.Wrap(finalErr, "non-retryable AI HTTP request failure")
		}
		return utils.Wrap(finalErr, fmt.Sprintf("max retry count[%v] reached in transaction", trcRetry))
	}
	return utils.Errorf("max retry count[%v] reached in transaction", trcRetry)
}

func waitBeforeTransactionRetry(
	ctx context.Context,
	c AICallerConfigIf,
	emitter *Emitter,
	failedAttempt int64,
	maxAttempts int64,
	attemptHistory []transactionAttemptRecord,
) error {
	retryDelay := aiRetryBackoff(failedAttempt)
	nextAttempt := failedAttempt + 1
	if len(attemptHistory) > 0 {
		if failedOutput := attemptHistory[len(attemptHistory)-1].FailedAIOutput(); failedOutput != "" {
			emitter.EmitWarning("call ai transaction retry (next attempt %d/%d in %s, previous AI output: %s)", nextAttempt, maxAttempts, retryDelay, failedOutput)
		} else {
			emitter.EmitWarning("call ai transaction retry (next attempt %d/%d in %s)", nextAttempt, maxAttempts, retryDelay)
		}
	} else {
		emitter.EmitWarning("call ai transaction retry (next attempt %d/%d in %s)", nextAttempt, maxAttempts, retryDelay)
	}
	return waitBeforeAIRetry(ctx, c, retryDelay)
}
