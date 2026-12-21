package ai

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

const (
	defaultEffortProbeTotalTimeout   = 30 * time.Second
	defaultEffortProbePerCallTimeout = 12 * time.Second
)

// EffortProbeResult captures the outcome of probing which reasoning effort
// levels a configured model/provider accepts.
type EffortProbeResult struct {
	// Probed is true only when probing completed with authoritative upstream
	// responses (never on network/timeout/auth/rate-limit/broken-model failures).
	Probed bool
	// SupportedEfforts lists accepted efforts ordered from lowest to highest
	// thinking cost (subset of CanonicalReasoningEfforts). Empty with Probed=true
	// means the upstream model works without thinking params but rejects all
	// thinking effort parameters.
	SupportedEfforts []string
	// EffortErrors stores diagnostic error messages keyed by rejected effort.
	EffortErrors map[string]string
	// Transient is true if probing aborted because the upstream was unreachable,
	// rate-limited, unauthorized, or unable to answer even a baseline request.
	Transient bool
}

// ProbeModelReasoningEfforts probes which reasoning effort levels are supported
// by model using the live ai.Chat client.
func ProbeModelReasoningEfforts(ctx context.Context, model *ypb.AIModelConfig) EffortProbeResult {
	return ProbeModelReasoningEffortsWithChat(ctx, model, Chat)
}

type singleEffortOutcome int

const (
	effortOutcomeSupported singleEffortOutcome = iota
	effortOutcomeUnsupportedParam
	effortOutcomeUnsupportedValue
	effortOutcomeOpaqueClientError
	effortOutcomeOtherClientError
	effortOutcomeTransient
)

// ProbeModelReasoningEffortsWithChat runs the pruned, streaming-early-cancel
// reasoning effort capability probe using the supplied chat function.
func ProbeModelReasoningEffortsWithChat(
	ctx context.Context,
	model *ypb.AIModelConfig,
	chat func(string, ...aispec.AIConfigOption) (string, error),
) EffortProbeResult {
	if model == nil || model.GetProvider() == nil || chat == nil {
		return EffortProbeResult{}
	}
	providerType := strings.TrimSpace(model.GetProvider().GetType())
	if providerType == "" || providerType == "yak-script" {
		return EffortProbeResult{}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultEffortProbeTotalTimeout)
		defer cancel()
	}

	probeOne := func(effort string) (singleEffortOutcome, string) {
		cloned := proto.Clone(model).(*ypb.AIModelConfig)
		cloned.Provider.ReasoningEffort = nil
		cloned.Provider.EnableThinkingOpt = nil
		cloned.Provider.EnableThinking = false
		cloned.ProbedExtendedEfforts = nil
		cloned.EffortProbed = false

		attemptCtx, attemptCancel := context.WithTimeout(ctx, defaultEffortProbePerCallTimeout)
		defer attemptCancel()

		var mu sync.Mutex
		var statusCode int
		var errBody string
		var streamErrBody string
		var streamAccepted atomic.Bool

		isOKStatus := func() bool {
			mu.Lock()
			sc := statusCode
			mu.Unlock()
			return sc == 0 || (sc >= 200 && sc < 300)
		}

		opts := aispec.BuildOptionsFromConfig(cloned)
		opts = append(opts,
			aispec.WithThinkingLevel(effort),
			aispec.WithContext(attemptCtx),
			aispec.WithDisableProviderFallback(true),
			aispec.WithDisableGlobalRetry(true),
			aispec.WithRawHTTPResponseHeaderCallback(func(headerBytes []byte) {
				if sc := lowhttp.GetStatusCodeFromResponse(headerBytes); sc > 0 {
					mu.Lock()
					statusCode = sc
					mu.Unlock()
				}
			}),
			aispec.WithRawHTTPRequestResponseCallback(func(_ []byte, headerBytes []byte, bodyPreview []byte, _ *aispec.ChatUsage) {
				sc := lowhttp.GetStatusCodeFromResponse(headerBytes)
				mu.Lock()
				if sc > 0 {
					statusCode = sc
				}
				if statusCode >= 400 || aispec.IsLikelyErrorResponseBody(string(bodyPreview)) {
					errBody = string(bodyPreview)
				}
				mu.Unlock()
			}),
			aispec.WithReasonStreamHandler(func(r io.Reader) {
				defer io.Copy(io.Discard, r)
				buf := make([]byte, 256)
				for {
					n, readErr := r.Read(buf)
					if n > 0 && len(bytes.TrimSpace(buf[:n])) > 0 {
						if isOKStatus() && !aispec.IsLikelyErrorResponseBody(string(buf[:n])) {
							streamAccepted.Store(true)
							attemptCancel()
						}
						return
					}
					if readErr != nil {
						return
					}
				}
			}),
			aispec.WithStreamHandler(func(r io.Reader) {
				defer io.Copy(io.Discard, r)
				buf := make([]byte, 512)
				for {
					n, readErr := r.Read(buf)
					if n > 0 {
						chunk := bytes.TrimSpace(buf[:n])
						if len(chunk) > 0 {
							// If the body starts with '{', read enough bytes to check for
							// HTTP-200 wrapped API error JSON before declaring success.
							if chunk[0] == '{' {
								rest, _ := io.ReadAll(io.LimitReader(r, 2048))
								full := string(append(chunk, rest...))
								if aispec.IsLikelyErrorResponseBody(full) {
									mu.Lock()
									streamErrBody = full
									mu.Unlock()
									return
								}
							}
							if isOKStatus() {
								streamAccepted.Store(true)
								attemptCancel()
							}
							return
						}
					}
					if readErr != nil {
						return
					}
				}
			}),
		)

		result, err := chat("hi", opts...)
		if streamAccepted.Load() {
			return effortOutcomeSupported, ""
		}

		mu.Lock()
		sc := statusCode
		body := errBody
		if body == "" {
			body = streamErrBody
		}
		mu.Unlock()

		if err == nil && sc >= 200 && sc < 300 {
			if strings.TrimSpace(result) != "" && !aispec.IsLikelyErrorResponseBody(result) {
				return effortOutcomeSupported, ""
			}
			if body == "" {
				body = result
			}
		}

		// Parent context expired/canceled means probe was interrupted, not unsupported.
		if ctx.Err() != nil {
			return effortOutcomeTransient, ctx.Err().Error()
		}

		if body == "" && strings.TrimSpace(result) != "" {
			body = result
		}
		msg := strings.TrimSpace(body)
		if msg == "" && err != nil {
			msg = err.Error()
		}
		if msg == "" {
			msg = "empty response"
		}

		switch aispec.ClassifyThinkingEffortError(sc, body, err) {
		case aispec.ThinkingErrUnsupportedParam:
			return effortOutcomeUnsupportedParam, msg
		case aispec.ThinkingErrUnsupportedValue:
			return effortOutcomeUnsupportedValue, msg
		case aispec.ThinkingErrOtherClientError:
			return effortOutcomeOtherClientError, msg
		case aispec.ThinkingErrOpaqueClientError:
			return effortOutcomeOpaqueClientError, msg
		case aispec.ThinkingErrTransient:
			return effortOutcomeTransient, msg
		default:
			if err != nil {
				return effortOutcomeTransient, msg
			}
			return effortOutcomeOpaqueClientError, msg
		}
	}

	supported := make([]string, 0, len(aispec.CanonicalReasoningEfforts))
	effortErrors := make(map[string]string)

	baselineChecked := false
	baselineOK := false
	ensureBaseline := func() bool {
		if !baselineChecked {
			baselineChecked = true
			outcome, _ := probeOne("")
			baselineOK = outcome == effortOutcomeSupported
		}
		return baselineOK
	}

	record := func(effort string, outcome singleEffortOutcome, msg string) {
		if outcome == effortOutcomeSupported {
			supported = append(supported, effort)
		} else if msg != "" {
			effortErrors[effort] = msg
		}
	}

	// Step 1: Probe "none".
	noneOutcome, noneMsg := probeOne("none")
	if noneOutcome == effortOutcomeTransient {
		if noneMsg != "" {
			effortErrors["none"] = noneMsg
		}
		return EffortProbeResult{Probed: false, Transient: true, EffortErrors: effortErrors}
	}
	record("none", noneOutcome, noneMsg)

	// Fast prune: if the upstream explicitly rejects the thinking parameter itself
	// (e.g. "unknown parameter: reasoning_effort"), verify a bare baseline request.
	// If baseline succeeds, we know the model is healthy and rejects thinking params.
	if noneOutcome == effortOutcomeUnsupportedParam {
		if !ensureBaseline() {
			return EffortProbeResult{Probed: false, Transient: true, EffortErrors: effortErrors}
		}
		return EffortProbeResult{
			Probed:           true,
			SupportedEfforts: nil,
			EffortErrors:     effortErrors,
		}
	}

	// Step 2: Probe "low".
	lowOutcome, lowMsg := probeOne("low")
	if lowOutcome == effortOutcomeTransient {
		if lowMsg != "" {
			effortErrors["low"] = lowMsg
		}
		return EffortProbeResult{Probed: false, Transient: true, EffortErrors: effortErrors}
	}
	record("low", lowOutcome, lowMsg)

	// If both "none" and "low" failed, verify baseline "" before concluding that
	// thinking parameters are unsupported (guards against bad model name / auth).
	if noneOutcome != effortOutcomeSupported && lowOutcome != effortOutcomeSupported {
		if !ensureBaseline() {
			return EffortProbeResult{Probed: false, Transient: true, EffortErrors: effortErrors}
		}
		if lowOutcome == effortOutcomeUnsupportedParam {
			return EffortProbeResult{
				Probed:           true,
				SupportedEfforts: nil,
				EffortErrors:     effortErrors,
			}
		}
	}

	// If "none" worked (e.g. toggle-only thinking.type=disabled) but "low" hit an
	// explicit unknown-parameter error (e.g. unknown reasoning_effort), skip the
	// remaining graded levels that share the same field.
	if noneOutcome == effortOutcomeSupported && lowOutcome == effortOutcomeUnsupportedParam {
		return EffortProbeResult{
			Probed:           true,
			SupportedEfforts: aispec.NormalizeSupportedEfforts(supported),
			EffortErrors:     effortErrors,
		}
	}

	// Step 3: Probe remaining graded levels.
	for _, effort := range []string{"medium", "high", "xhigh", "max"} {
		outcome, msg := probeOne(effort)
		if outcome == effortOutcomeTransient {
			if msg != "" {
				effortErrors[effort] = msg
			}
			return EffortProbeResult{Probed: false, Transient: true, EffortErrors: effortErrors}
		}
		record(effort, outcome, msg)
	}

	return EffortProbeResult{
		Probed:           true,
		SupportedEfforts: aispec.NormalizeSupportedEfforts(supported),
		EffortErrors:     effortErrors,
	}
}
