package aicommon

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/ai"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

const liteCallReprobeCooldown = 2 * time.Minute

type liteCallProbeFlight struct {
	done chan struct{}
	cap  *yakit.ModelEffortCapability
	ok   bool
}

var (
	liteCallEffortProber = ai.ProbeModelReasoningEfforts

	liteCallProbeMu        sync.Mutex
	liteCallProbeFlights   = make(map[string]*liteCallProbeFlight)
	liteCallLastReprobeAt  = make(map[string]time.Time)
)

// resetLiteCallEffortProbeStateForTest resets in-flight and cooldown tracking
// for isolated unit tests.
func resetLiteCallEffortProbeStateForTest() {
	liteCallProbeMu.Lock()
	liteCallProbeFlights = make(map[string]*liteCallProbeFlight)
	liteCallLastReprobeAt = make(map[string]time.Time)
	liteCallProbeMu.Unlock()
}

func liteCallModelFlightKey(model *ypb.AIModelConfig) string {
	if model == nil || model.GetProvider() == nil {
		return ""
	}
	connKey := yakit.ModelEffortConnectionKey(model.GetProvider())
	modelName := strings.TrimSpace(model.GetModelName())
	if connKey == "" || modelName == "" {
		return ""
	}
	return connKey + "\x00" + modelName
}

// applyLiteCallEffort configures a cloned AIModelConfig for a single-model
// LiteCall using stored probed effort capabilities in yakit's metadata store.
//
//   - If the model has already been probed: picks the lowest supported effort
//     (e.g. "none" or "low"), or omits all thinking parameters ("") when the
//     probed supported list is empty.
//   - If the model has not been probed yet: optimistically selects "none" so
//     providers supporting "none" incur zero extra probe requests.
func applyLiteCallEffort(config *ypb.AIModelConfig) (appliedLevel string, probed bool) {
	if config == nil || config.GetProvider() == nil {
		return "", false
	}
	if stored, ok := yakit.GetModelEffortCapability(consts.GetGormProfileDatabase(), config.GetProvider(), config.GetModelName()); ok && stored != nil && stored.Probed {
		return applyLiteCallEffortWithCap(config, stored), true
	}

	level := "none"
	config.Provider.ReasoningEffort = &level
	return level, false
}

func applyLiteCallEffortWithCap(config *ypb.AIModelConfig, capVal *yakit.ModelEffortCapability) string {
	if config == nil || config.GetProvider() == nil || capVal == nil {
		return ""
	}
	normalized := aispec.NormalizeSupportedEfforts(capVal.SupportedEfforts)
	config.ProbedExtendedEfforts = aispec.ExtractExtendedEfforts(normalized)

	if lowest, ok := aispec.LowestSupportedEffort(normalized); ok {
		config.Provider.ReasoningEffort = &lowest
		return lowest
	}

	// Empty supported list: strip all thinking settings so no thinking parameter
	// is injected into the outbound request.
	config.Provider.ReasoningEffort = nil
	config.Provider.EnableThinkingOpt = nil
	config.Provider.EnableThinking = false
	return ""
}

// clampModelConfigWithStoredEfforts returns a shallow/deep clone of config with
// its thinking effort clamped against stored local effort capabilities when a
// probed record exists. It keeps aispec.BuildOptionsFromConfig completely pure.
func clampModelConfigWithStoredEfforts(config *ypb.AIModelConfig) *ypb.AIModelConfig {
	if config == nil || config.GetProvider() == nil {
		return config
	}
	capVal, ok := yakit.GetModelEffortCapability(consts.GetGormProfileDatabase(), config.GetProvider(), config.GetModelName())
	if !ok || capVal == nil || !capVal.Probed {
		return config
	}

	provider := config.GetProvider()
	requested := ""
	if provider.ReasoningEffort != nil {
		requested = strings.TrimSpace(*provider.ReasoningEffort)
	} else if provider.EnableThinkingOpt != nil {
		if *provider.EnableThinkingOpt {
			requested = "high"
		} else {
			requested = "none"
		}
	} else if provider.GetEnableThinking() {
		requested = "high"
	}
	if requested == "" {
		return config
	}

	cloned := proto.Clone(config).(*ypb.AIModelConfig)
	clamped := aispec.ClampThinkingLevelToSupported(requested, capVal.SupportedEfforts, true, cloned.GetProbedExtendedEfforts())
	cloned.ProbedExtendedEfforts = aispec.ExtractExtendedEfforts(capVal.SupportedEfforts)
	if clamped == "" {
		cloned.Provider.ReasoningEffort = nil
		cloned.Provider.EnableThinkingOpt = nil
		cloned.Provider.EnableThinking = false
	} else {
		cloned.Provider.ReasoningEffort = &clamped
	}
	return cloned
}

// probeAndSaveLiteCallEfforts runs at most one concurrent full effort probe per
// (provider connection, modelName), persists the result to DB and live tiered
// config, and shares the outcome with all waiting callers.
func probeAndSaveLiteCallEfforts(ctx context.Context, model *ypb.AIModelConfig, forceReprobe bool) (*yakit.ModelEffortCapability, bool) {
	key := liteCallModelFlightKey(model)
	if key == "" {
		return nil, false
	}

	liteCallProbeMu.Lock()
	if flight, exists := liteCallProbeFlights[key]; exists {
		liteCallProbeMu.Unlock()
		select {
		case <-flight.done:
			return flight.cap, flight.ok
		case <-ctx.Done():
			return nil, false
		}
	}
	if forceReprobe {
		if last, ok := liteCallLastReprobeAt[key]; ok && time.Since(last) < liteCallReprobeCooldown {
			liteCallProbeMu.Unlock()
			return nil, false
		}
	}
	flight := &liteCallProbeFlight{done: make(chan struct{})}
	liteCallProbeFlights[key] = flight
	liteCallProbeMu.Unlock()

	defer func() {
		liteCallProbeMu.Lock()
		delete(liteCallProbeFlights, key)
		if forceReprobe && flight.ok {
			liteCallLastReprobeAt[key] = time.Now()
		}
		liteCallProbeMu.Unlock()
		close(flight.done)
	}()

	db := consts.GetGormProfileDatabase()
	if !forceReprobe {
		if stored, ok := yakit.GetModelEffortCapability(db, model.GetProvider(), model.GetModelName()); ok && stored != nil && stored.Probed {
			flight.cap = stored
			flight.ok = true
			return flight.cap, true
		}
	}

	probeCtx := ctx
	if probeCtx == nil {
		probeCtx = context.Background()
	}
	// Detach from caller cancellation only? Keep caller context so user cancel
	// aborts promptly, while enforcing a bounded probe timeout.
	probeCtx, cancel := context.WithTimeout(probeCtx, 30*time.Second)
	defer cancel()

	res := liteCallEffortProber(probeCtx, model)
	if !res.Probed {
		return nil, false
	}

	if err := yakit.SaveModelEffortCapability(db, model.GetProvider(), model.GetModelName(), res.SupportedEfforts); err != nil {
		log.Warnf("save probed model effort capability failed for %q: %v", model.GetModelName(), err)
	}
	flight.cap = &yakit.ModelEffortCapability{
		Probed:           true,
		SupportedEfforts: aispec.NormalizeSupportedEfforts(res.SupportedEfforts),
	}
	flight.ok = true
	return flight.cap, true
}

func shouldProbeOnLiteCallFailure(statusCode int, body string, err error) bool {
	switch aispec.ClassifyThinkingEffortError(statusCode, body, err) {
	case aispec.ThinkingErrUnsupportedParam, aispec.ThinkingErrUnsupportedValue, aispec.ThinkingErrOpaqueClientError:
		return true
	default:
		return false
	}
}

// createLiteCallCallbackWithExtraOpts builds a single-model Speed/LiteCall
// callback that:
//  1. Directly picks the stored lowest supported effort when already probed.
//  2. Optimistically tries "none" when unprobed (zero extra calls when "none" works).
//  3. If an attempt fails before any output with a thinking-effort 400/422, runs
//     a singleflight full effort probe, persists the supported list, and
//     transparently retries the call with the lowest supported effort (or none).
func createLiteCallCallbackWithExtraOpts(baseModel *ypb.AIModelConfig, extraOpts ...aispec.AIConfigOption) (AICallbackType, error) {
	if baseModel == nil {
		return nil, utils.Error("config is nil")
	}
	if baseModel.GetProvider() == nil {
		return nil, utils.Error("provider config is nil")
	}

	cleanBase := proto.Clone(baseModel).(*ypb.AIModelConfig)
	attempt1Cfg := proto.Clone(cleanBase).(*ypb.AIModelConfig)
	appliedLevel, wasProbed := applyLiteCallEffort(attempt1Cfg)

	// If already probed and the model supports no thinking parameters at all,
	// no thinking param is sent so no thinking-effort fallback wrapper is needed.
	if wasProbed && appliedLevel == "" {
		return CreateCallbackFromConfigWithExtraOpts(attempt1Cfg, extraOpts...)
	}

	buildChatter := func(modelCfg *ypb.AIModelConfig) (aispec.GeneralChatter, error) {
		opts := aispec.BuildOptionsFromConfig(modelCfg)
		if len(extraOpts) > 0 {
			opts = append(opts, extraOpts...)
		}
		return ai.LoadChater(modelCfg.GetProvider().GetType(), opts...)
	}

	chatter1, err := buildChatter(attempt1Cfg)
	if err != nil {
		return nil, err
	}

	retryableChatter := func(prompt string, callOpts ...aispec.AIConfigOption) (string, error) {
		mergedCallOpts := make([]aispec.AIConfigOption, 0, len(extraOpts)+len(callOpts))
		mergedCallOpts = append(mergedCallOpts, extraOpts...)
		mergedCallOpts = append(mergedCallOpts, callOpts...)
		callerCfg := aispec.NewDefaultAIConfig(mergedCallOpts...)
		callerCtx := callerCfg.Context
		if callerCtx == nil {
			callerCtx = context.Background()
		}

		var emittedOutput atomic.Bool
		var mu sync.Mutex
		var statusCode int
		var bodyPreview string
		var deferredCallbacks []func()

		recordDeferred := func(fn func()) {
			mu.Lock()
			deferredCallbacks = append(deferredCallbacks, fn)
			mu.Unlock()
		}
		replayDeferred := func() {
			mu.Lock()
			cbs := append([]func(){}, deferredCallbacks...)
			deferredCallbacks = nil
			mu.Unlock()
			for _, fn := range cbs {
				fn()
			}
		}

		lazyAttachStream := func(downstream func(io.Reader)) func(io.Reader) {
			if downstream == nil {
				return nil
			}
			return func(r io.Reader) {
				buf := make([]byte, 1)
				n, readErr := r.Read(buf)
				if n == 0 && readErr != nil {
					// Stream closed with 0 bytes (e.g. HTTP 400 before body stream).
					return
				}
				emittedOutput.Store(true)
				if n > 0 {
					downstream(io.MultiReader(bytes.NewReader(buf[:n]), r))
					return
				}
				downstream(r)
			}
		}

		attempt1Opts := make([]aispec.AIConfigOption, 0, len(callOpts)+8)
		attempt1Opts = append(attempt1Opts, callOpts...)
		if callerCfg.StreamHandler != nil {
			attempt1Opts = append(attempt1Opts, aispec.WithStreamHandler(lazyAttachStream(callerCfg.StreamHandler)))
		}
		if callerCfg.ReasonStreamHandler != nil {
			attempt1Opts = append(attempt1Opts, aispec.WithReasonStreamHandler(lazyAttachStream(callerCfg.ReasonStreamHandler)))
		}
		if callerCfg.ToolCallArgumentsStreamHandler != nil {
			attempt1Opts = append(attempt1Opts, aispec.WithToolCallArgumentsStreamHandler(lazyAttachStream(callerCfg.ToolCallArgumentsStreamHandler)))
		}
		if callerCfg.ToolCallCallback != nil {
			origToolCb := callerCfg.ToolCallCallback
			attempt1Opts = append(attempt1Opts, aispec.WithToolCallCallback(func(calls []*aispec.ToolCall) {
				if len(calls) > 0 {
					emittedOutput.Store(true)
				}
				origToolCb(calls)
			}))
		}
		attempt1Opts = append(attempt1Opts,
			aispec.WithRawHTTPResponseHeaderCallback(func(headerBytes []byte) {
				cloned := bytes.Clone(headerBytes)
				if sc := lowhttp.GetStatusCodeFromResponse(cloned); sc > 0 {
					mu.Lock()
					statusCode = sc
					mu.Unlock()
				}
				if callerCfg.RawHTTPResponseHeaderCallback != nil {
					orig := callerCfg.RawHTTPResponseHeaderCallback
					recordDeferred(func() { orig(cloned) })
				}
			}),
			aispec.WithRawHTTPResponseCallback(func(headerBytes []byte, body []byte) {
				h := bytes.Clone(headerBytes)
				b := bytes.Clone(body)
				mu.Lock()
				if sc := lowhttp.GetStatusCodeFromResponse(h); sc > 0 {
					statusCode = sc
				}
				if len(b) > 0 {
					bodyPreview = string(b)
				}
				mu.Unlock()
				if callerCfg.RawHTTPResponseCallback != nil {
					orig := callerCfg.RawHTTPResponseCallback
					recordDeferred(func() { orig(h, b) })
				}
			}),
			aispec.WithRawHTTPRequestResponseCallback(func(reqBytes []byte, respHeader []byte, body []byte, usage *aispec.ChatUsage) {
				q := bytes.Clone(reqBytes)
				h := bytes.Clone(respHeader)
				b := bytes.Clone(body)
				mu.Lock()
				if sc := lowhttp.GetStatusCodeFromResponse(h); sc > 0 {
					statusCode = sc
				}
				if len(b) > 0 {
					bodyPreview = string(b)
				}
				mu.Unlock()
				if callerCfg.RawHTTPRequestResponseCallback != nil {
					orig := callerCfg.RawHTTPRequestResponseCallback
					recordDeferred(func() { orig(q, h, b, usage) })
				}
			}),
		)
		if callerCfg.UsageCallback != nil {
			origUsage := callerCfg.UsageCallback
			attempt1Opts = append(attempt1Opts, aispec.WithUsageCallback(func(usage *aispec.ChatUsage) {
				recordDeferred(func() { origUsage(usage) })
			}))
		}

		output, callErr := chatter1(prompt, attempt1Opts...)

		mu.Lock()
		sc := statusCode
		body := bodyPreview
		mu.Unlock()
		if body == "" && aispec.IsLikelyErrorResponseBody(output) {
			body = output
		}

		failed := callErr != nil || sc >= 400 || aispec.IsLikelyErrorResponseBody(output)
		if !failed || emittedOutput.Load() || callerCtx.Err() != nil {
			replayDeferred()
			return output, callErr
		}

		if !shouldProbeOnLiteCallFailure(sc, body, callErr) {
			replayDeferred()
			return output, callErr
		}

		capVal, ok := probeAndSaveLiteCallEfforts(callerCtx, cleanBase, wasProbed)
		if !ok || capVal == nil {
			replayDeferred()
			return output, callErr
		}

		attempt2Cfg := proto.Clone(cleanBase).(*ypb.AIModelConfig)
		nextLevel := applyLiteCallEffortWithCap(attempt2Cfg, capVal)
		if nextLevel == appliedLevel {
			// Probing confirmed the attempted effort is accepted, so the 400 was
			// not caused by thinking effort incompatibility.
			replayDeferred()
			return output, callErr
		}

		log.Warnf("single-model litecall: %s/%s rejected effort %q (status=%d), probed supported=%v, retrying with %q",
			cleanBase.GetProvider().GetType(), cleanBase.GetModelName(), appliedLevel, sc, capVal.SupportedEfforts, nextLevel)

		chatter2, buildErr := buildChatter(attempt2Cfg)
		if buildErr != nil {
			replayDeferred()
			return output, callErr
		}
		return chatter2(prompt, callOpts...)
	}

	callback := AIChatToAICallbackType(retryableChatter)
	key := aispec.ModelContextIdentity(attempt1Cfg, extraOpts...)
	return func(caller AICallerConfigIf, request *AIRequest) (*AIResponse, error) {
		requestKey := key
		if request != nil && len(request.GetExtraSpecOpts()) > 0 {
			identityOpts := append(append([]aispec.AIConfigOption{}, extraOpts...), request.GetExtraSpecOpts()...)
			requestKey = aispec.ModelContextIdentity(attempt1Cfg, identityOpts...)
		}
		response, err := callback(caller, request)
		response.SetModelContextKey(requestKey)
		return response, err
	}, nil
}
