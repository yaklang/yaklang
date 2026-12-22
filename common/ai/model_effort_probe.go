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
	// thinking cost. Empty with Probed=true means the model works without
	// thinking params but rejects all thinking effort parameters.
	SupportedEfforts []string
	// EffortErrors stores diagnostic error messages keyed by rejected effort.
	EffortErrors map[string]string
	// AbortError records the terminal reason when probing aborted early or
	// pruned remaining levels (e.g. unknown parameter or transient failure).
	AbortError string
	// Transient is true if probing aborted because the upstream was unreachable,
	// rate-limited, unauthorized, or unable to answer even a baseline request.
	Transient bool
}

type preRejectedEffort struct {
	kind aispec.ThinkingEffortErrorKind
	msg  string
}

type effortProbeConfig struct {
	preRejected map[string]preRejectedEffort
}

// EffortProbeOption customizes ProbeModelReasoningEfforts behavior.
type EffortProbeOption func(*effortProbeConfig)

// WithPreRejectedEffort seeds an effort level already observed to fail on the
// triggering call (such as LiteCall Attempt 1 rejecting "none"), avoiding a
// redundant probe round-trip for that level.
func WithPreRejectedEffort(effort string, kind aispec.ThinkingEffortErrorKind, msg string) EffortProbeOption {
	return func(c *effortProbeConfig) {
		effort = strings.ToLower(strings.TrimSpace(effort))
		if effort == "" {
			return
		}
		if c.preRejected == nil {
			c.preRejected = make(map[string]preRejectedEffort, 1)
		}
		c.preRejected[effort] = preRejectedEffort{kind: kind, msg: msg}
	}
}

// ProbeModelReasoningEfforts probes which reasoning effort levels are supported
// by model using the live ai.Chat client.
func ProbeModelReasoningEfforts(ctx context.Context, model *ypb.AIModelConfig, opts ...EffortProbeOption) EffortProbeResult {
	return ProbeModelReasoningEffortsWithChat(ctx, model, Chat, opts...)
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

func classifyToOutcome(kind aispec.ThinkingEffortErrorKind, hasErr bool) singleEffortOutcome {
	switch kind {
	case aispec.ThinkingErrUnsupportedParam:
		return effortOutcomeUnsupportedParam
	case aispec.ThinkingErrUnsupportedValue:
		return effortOutcomeUnsupportedValue
	case aispec.ThinkingErrOtherClientError:
		return effortOutcomeOtherClientError
	case aispec.ThinkingErrOpaqueClientError:
		return effortOutcomeOpaqueClientError
	case aispec.ThinkingErrTransient:
		return effortOutcomeTransient
	default:
		if hasErr {
			return effortOutcomeTransient
		}
		return effortOutcomeOpaqueClientError
	}
}

// ProbeModelReasoningEffortsWithChat runs the pruned, streaming-early-cancel
// reasoning effort capability probe using the supplied chat function.
func ProbeModelReasoningEffortsWithChat(
	ctx context.Context,
	model *ypb.AIModelConfig,
	chat func(string, ...aispec.AIConfigOption) (string, error),
	probeOpts ...EffortProbeOption,
) EffortProbeResult {
	if model == nil || model.GetProvider() == nil || chat == nil {
		return EffortProbeResult{}
	}
	providerType := strings.TrimSpace(model.GetProvider().GetType())
	if providerType == "" || providerType == "yak-script" {
		return EffortProbeResult{}
	}
	var cfg effortProbeConfig
	for _, opt := range probeOpts {
		if opt != nil {
			opt(&cfg)
		}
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
		if effort != "" {
			if seeded, ok := cfg.preRejected[effort]; ok {
				return classifyToOutcome(seeded.kind, true), seeded.msg
			}
		}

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
		var errBody, streamErrBody string
		var streamAccepted atomic.Bool

		isOKStatus := func() bool {
			mu.Lock()
			sc := statusCode
			mu.Unlock()
			return sc == 0 || (sc >= 200 && sc < 300)
		}
		inspectStream := func(r io.Reader, checkJSONError bool) {
			defer io.Copy(io.Discard, r)
			buf := make([]byte, 512)
			for {
				n, readErr := r.Read(buf)
				if n > 0 {
					chunk := bytes.TrimSpace(buf[:n])
					if len(chunk) > 0 {
						sample := string(chunk)
						if checkJSONError && chunk[0] == '{' {
							rest, _ := io.ReadAll(io.LimitReader(r, 2048))
							sample = string(append(chunk, rest...))
						}
						if aispec.IsLikelyErrorResponseBody(sample) {
							mu.Lock()
							streamErrBody = sample
							mu.Unlock()
							return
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
		}

		opts := append(aispec.BuildOptionsFromConfig(cloned),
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
			aispec.WithReasonStreamHandler(func(r io.Reader) { inspectStream(r, false) }),
			aispec.WithStreamHandler(func(r io.Reader) { inspectStream(r, true) }),
		)

		result, err := chat("hi", opts...)
		if streamAccepted.Load() {
			return effortOutcomeSupported, ""
		}

		mu.Lock()
		sc, body := statusCode, errBody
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
		return classifyToOutcome(aispec.ClassifyThinkingEffortError(sc, body, err), err != nil), msg
	}

	supported := make([]string, 0, len(aispec.CanonicalReasoningEfforts))
	effortErrors := make(map[string]string)

	var baselineChecked, baselineOK bool
	var baselineErr string
	ensureBaseline := func() bool {
		if !baselineChecked {
			baselineChecked = true
			var outcome singleEffortOutcome
			outcome, baselineErr = probeOne("")
			baselineOK = outcome == effortOutcomeSupported
		}
		return baselineOK
	}
	abortTransient := func(effort, msg string) EffortProbeResult {
		if effort != "" && msg != "" {
			effortErrors[effort] = msg
		}
		return EffortProbeResult{Probed: false, Transient: true, EffortErrors: effortErrors, AbortError: msg}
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
		return abortTransient("none", noneMsg)
	}
	record("none", noneOutcome, noneMsg)
	if noneOutcome == effortOutcomeUnsupportedParam {
		if !ensureBaseline() {
			return abortTransient("", baselineErr)
		}
		return EffortProbeResult{Probed: true, EffortErrors: effortErrors, AbortError: noneMsg}
	}

	// Step 2: Probe "low".
	lowOutcome, lowMsg := probeOne("low")
	if lowOutcome == effortOutcomeTransient {
		return abortTransient("low", lowMsg)
	}
	record("low", lowOutcome, lowMsg)

	if noneOutcome != effortOutcomeSupported && lowOutcome != effortOutcomeSupported {
		if !ensureBaseline() {
			return abortTransient("", baselineErr)
		}
		if lowOutcome == effortOutcomeUnsupportedParam {
			return EffortProbeResult{Probed: true, EffortErrors: effortErrors, AbortError: lowMsg}
		}
	}
	if noneOutcome == effortOutcomeSupported && lowOutcome == effortOutcomeUnsupportedParam {
		return EffortProbeResult{
			Probed:           true,
			SupportedEfforts: aispec.NormalizeSupportedEfforts(supported),
			EffortErrors:     effortErrors,
			AbortError:       lowMsg,
		}
	}

	// Step 3: Probe "medium" and "high". Only probe "xhigh"/"max" if "high" succeeded.
	for _, effort := range []string{"medium", "high"} {
		outcome, msg := probeOne(effort)
		if outcome == effortOutcomeTransient {
			return abortTransient(effort, msg)
		}
		record(effort, outcome, msg)
		if effort == "high" && outcome != effortOutcomeSupported {
			return EffortProbeResult{
				Probed:           true,
				SupportedEfforts: aispec.NormalizeSupportedEfforts(supported),
				EffortErrors:     effortErrors,
				AbortError:       msg,
			}
		}
	}

	for _, effort := range []string{"xhigh", "max"} {
		outcome, msg := probeOne(effort)
		if outcome == effortOutcomeTransient {
			return abortTransient(effort, msg)
		}
		record(effort, outcome, msg)
	}

	return EffortProbeResult{
		Probed:           true,
		SupportedEfforts: aispec.NormalizeSupportedEfforts(supported),
		EffortErrors:     effortErrors,
	}
}
