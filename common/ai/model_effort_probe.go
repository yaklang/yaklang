package ai

import (
	"bytes"
	"context"
	"encoding/json"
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
	defaultEffortProbeTotalTimeout   = 45 * time.Second
	defaultEffortProbePerCallTimeout = 20 * time.Second
	effortSilentIgnoreNoneMsg        = "model still emitted reasoning tokens when effort=none"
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
	preRejected    map[string]preRejectedEffort
	parallelStages bool
}

// EffortProbeOption customizes ProbeModelReasoningEfforts behavior.
type EffortProbeOption func(*effortProbeConfig)

// WithParallelStages enables single-wave concurrent probing across all
// deduplicated reasoning effort groups. Callers must supply a thread-safe chat
// function (such as ai.Chat).
func WithParallelStages() EffortProbeOption {
	return func(c *effortProbeConfig) {
		c.parallelStages = true
	}
}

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
	liveOpts := make([]EffortProbeOption, 0, len(opts)+1)
	liveOpts = append(liveOpts, WithParallelStages())
	liveOpts = append(liveOpts, opts...)
	return ProbeModelReasoningEffortsWithChat(ctx, model, Chat, liveOpts...)
}

type probeOutcomeMsg struct {
	outcome singleEffortOutcome
	msg     string
}

func thinkingPayloadSignature(baseCfg *aispec.AIConfig, effort string) string {
	if baseCfg == nil || effort == "" || effort == "none" || strings.EqualFold(baseCfg.Type, "gemini") {
		return ""
	}
	apiType := baseCfg.APIType
	if strings.Contains(strings.ToLower(baseCfg.BaseURL), "/responses") {
		apiType = "responses"
	}
	extra := aispec.ThinkingExtraBodyForProvider(baseCfg.Type, baseCfg.Model, baseCfg.BaseURL, baseCfg.Domain, apiType, effort)
	if len(extra) == 0 {
		return ""
	}
	raw, err := json.Marshal(extra)
	if err != nil {
		return ""
	}
	return string(raw)
}

func hasThinkingTagPrefix(sample string) bool {
	lower := strings.ToLower(strings.TrimSpace(sample))
	return strings.HasPrefix(lower, "<think>") || strings.HasPrefix(lower, "<thought>")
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

	baseCloned := proto.Clone(model).(*ypb.AIModelConfig)
	baseCloned.Provider.ReasoningEffort = nil
	baseCloned.Provider.EnableThinkingOpt = nil
	baseCloned.Provider.EnableThinking = false
	baseCloned.ProbedExtendedEfforts = nil
	baseCloned.EffortProbed = false
	baseAICfg := aispec.NewDefaultAIConfig(aispec.BuildOptionsFromConfig(baseCloned)...)

	var payloadMu sync.Mutex
	payloadCache := make(map[string]probeOutcomeMsg)

	probeAttempt := func(runCtx context.Context, effort string) (outcome singleEffortOutcome, msg string, attemptTimedOut bool) {
		cloned := proto.Clone(baseCloned).(*ypb.AIModelConfig)

		attemptCtx, attemptCancel := context.WithTimeout(runCtx, defaultEffortProbePerCallTimeout)
		defer attemptCancel()

		var mu sync.Mutex
		var statusCode int
		var errBody, streamErrBody string
		var streamAccepted, reasonEmitted atomic.Bool

		isOKStatus := func() bool {
			mu.Lock()
			sc := statusCode
			mu.Unlock()
			return sc == 0 || (sc >= 200 && sc < 300)
		}
		inspectStream := func(r io.Reader, checkJSONError bool, isReasonStream bool) {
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
						} else if effort == "none" && !isReasonStream && chunk[0] == '<' && len(chunk) < 16 {
							rest, _ := io.ReadAll(io.LimitReader(r, 32))
							sample = string(append(chunk, rest...))
						}
						if aispec.IsLikelyErrorResponseBody(sample) {
							mu.Lock()
							streamErrBody = sample
							mu.Unlock()
							return
						}
						if isOKStatus() {
							// When probing effort="none" (thinking OFF), any reasoning token
							// proves the upstream silently ignored the disable parameter.
							if effort == "none" && (isReasonStream || hasThinkingTagPrefix(sample)) {
								reasonEmitted.Store(true)
								attemptCancel()
								return
							}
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
			aispec.WithReasonStreamHandler(func(r io.Reader) { inspectStream(r, false, true) }),
			aispec.WithStreamHandler(func(r io.Reader) { inspectStream(r, true, false) }),
		)

		result, err := chat("hi", opts...)
		if effort == "none" && reasonEmitted.Load() {
			return effortOutcomeUnsupportedValue, effortSilentIgnoreNoneMsg, false
		}
		if streamAccepted.Load() {
			return effortOutcomeSupported, "", false
		}

		mu.Lock()
		sc, body := statusCode, errBody
		if body == "" {
			body = streamErrBody
		}
		mu.Unlock()

		if err == nil && sc >= 200 && sc < 300 {
			if strings.TrimSpace(result) != "" && !aispec.IsLikelyErrorResponseBody(result) {
				if effort == "none" && (hasThinkingTagPrefix(result) || strings.Contains(strings.ToLower(result), "<think>")) {
					return effortOutcomeUnsupportedValue, effortSilentIgnoreNoneMsg, false
				}
				return effortOutcomeSupported, "", false
			}
			if body == "" {
				body = result
			}
		}
		if runCtx.Err() != nil {
			return effortOutcomeTransient, runCtx.Err().Error(), false
		}
		if attemptCtx.Err() == context.DeadlineExceeded {
			return effortOutcomeTransient, attemptCtx.Err().Error(), true
		}
		if body == "" && strings.TrimSpace(result) != "" {
			body = result
		}
		msg = strings.TrimSpace(body)
		if msg == "" && err != nil {
			msg = err.Error()
		}
		if msg == "" {
			msg = "empty response"
		}
		return classifyToOutcome(aispec.ClassifyThinkingEffortError(sc, body, err), err != nil), msg, false
	}

	probeOneWithCtx := func(runCtx context.Context, effort string) (singleEffortOutcome, string) {
		if effort != "" {
			if seeded, ok := cfg.preRejected[effort]; ok {
				return classifyToOutcome(seeded.kind, true), seeded.msg
			}
		}
		sig := thinkingPayloadSignature(baseAICfg, effort)
		if sig != "" {
			payloadMu.Lock()
			cached, ok := payloadCache[sig]
			payloadMu.Unlock()
			if ok {
				return cached.outcome, cached.msg
			}
		}

		outcome, msg, timedOut := probeAttempt(runCtx, effort)
		if timedOut && runCtx.Err() == nil {
			outcome, msg, _ = probeAttempt(runCtx, effort)
		}
		if sig != "" && outcome != effortOutcomeTransient {
			payloadMu.Lock()
			payloadCache[sig] = probeOutcomeMsg{outcome: outcome, msg: msg}
			payloadMu.Unlock()
		}
		return outcome, msg
	}
	probeOne := func(effort string) (singleEffortOutcome, string) {
		return probeOneWithCtx(ctx, effort)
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

	// Parallel 1-wave mode (used by live ProbeModelReasoningEfforts & gRPC):
	// deduplicate identical wire thinking payloads first, then probe all unique
	// levels concurrently in a single wave (~1x TTFT instead of 4 sequential rounds).
	if cfg.parallelStages {
		type probeGroup struct {
			rep     string
			members []string
			res     probeOutcomeMsg
		}
		sigToGroup := make(map[string]int)
		groups := make([]*probeGroup, 0, len(aispec.CanonicalReasoningEfforts))
		seededResults := make(map[string]probeOutcomeMsg)
		for _, effort := range aispec.CanonicalReasoningEfforts {
			if seeded, ok := cfg.preRejected[effort]; ok {
				seededResults[effort] = probeOutcomeMsg{outcome: classifyToOutcome(seeded.kind, true), msg: seeded.msg}
				continue
			}
			sig := thinkingPayloadSignature(baseAICfg, effort)
			if sig != "" {
				if idx, exists := sigToGroup[sig]; exists {
					groups[idx].members = append(groups[idx].members, effort)
					continue
				}
				sigToGroup[sig] = len(groups)
			}
			groups = append(groups, &probeGroup{rep: effort, members: []string{effort}})
		}

		waveCtx, cancelWave := context.WithCancel(ctx)
		defer cancelWave()
		var abortOnce sync.Once
		var abortEffort, abortMsg string
		var wg sync.WaitGroup
		for _, g := range groups {
			wg.Add(1)
			go func(grp *probeGroup) {
				defer wg.Done()
				o, m := probeOneWithCtx(waveCtx, grp.rep)
				grp.res = probeOutcomeMsg{outcome: o, msg: m}
				if o == effortOutcomeTransient || o == effortOutcomeOtherClientError {
					abortOnce.Do(func() {
						abortEffort, abortMsg = grp.rep, m
						cancelWave()
					})
				}
			}(g)
		}
		wg.Wait()

		if abortMsg != "" || abortEffort != "" {
			return abortTransient(abortEffort, abortMsg)
		}

		byEffort := make(map[string]probeOutcomeMsg, len(aispec.CanonicalReasoningEfforts))
		for k, v := range seededResults {
			byEffort[k] = v
		}
		for _, g := range groups {
			for _, member := range g.members {
				byEffort[member] = g.res
			}
		}
		for _, effort := range aispec.CanonicalReasoningEfforts {
			r := byEffort[effort]
			record(effort, r.outcome, r.msg)
		}
		if len(supported) == 0 && !ensureBaseline() {
			return abortTransient("", baselineErr)
		}
		return EffortProbeResult{
			Probed:           true,
			SupportedEfforts: aispec.NormalizeSupportedEfforts(supported),
			EffortErrors:     effortErrors,
		}
	}

	// Sequential pruned mode (default for deterministic mock chat unit tests).
	// Step 1: Probe "none".
	noneOutcome, noneMsg := probeOne("none")
	if noneOutcome == effortOutcomeTransient || noneOutcome == effortOutcomeOtherClientError {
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
