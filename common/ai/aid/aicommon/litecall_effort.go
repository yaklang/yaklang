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
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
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

	liteCallProbeMu       sync.Mutex
	liteCallProbeFlights  = make(map[string]*liteCallProbeFlight)
	liteCallLastReprobeAt = make(map[string]time.Time)
)

func resetLiteCallEffortProbeStateForTest() {
	liteCallProbeMu.Lock()
	liteCallProbeFlights = make(map[string]*liteCallProbeFlight)
	liteCallLastReprobeAt = make(map[string]time.Time)
	liteCallProbeMu.Unlock()
}

func setModelThinkingEffort(config *ypb.AIModelConfig, level string, supported []string) {
	config.ProbedExtendedEfforts = aispec.ExtractExtendedEfforts(supported)
	if level == "" {
		config.Provider.ReasoningEffort = nil
		config.Provider.EnableThinkingOpt = nil
		config.Provider.EnableThinking = false
		return
	}
	config.Provider.ReasoningEffort = &level
}

// applyLiteCallEffort configures a cloned AIModelConfig for a single-model
// LiteCall using stored probed effort capabilities without lazily opening a
// profile DB on disk when none is bound.
func applyLiteCallEffort(config *ypb.AIModelConfig) (appliedLevel string, probed bool) {
	if config == nil || config.GetProvider() == nil {
		return "", false
	}
	if stored, ok := yakit.GetModelEffortCapability(schema.GetGormProfileDatabase(), config.GetProvider(), config.GetModelName()); ok && stored != nil && stored.Probed {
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
	lowest, _ := aispec.LowestSupportedEffort(normalized)
	setModelThinkingEffort(config, lowest, normalized)
	return lowest
}

// clampModelConfigWithStoredEfforts clones config and clamps its requested
// thinking effort against stored local effort capabilities when a probed record
// exists, keeping aispec.BuildOptionsFromConfig pure.
func clampModelConfigWithStoredEfforts(config *ypb.AIModelConfig) *ypb.AIModelConfig {
	if config == nil || config.GetProvider() == nil {
		return config
	}
	capVal, ok := yakit.GetModelEffortCapability(schema.GetGormProfileDatabase(), config.GetProvider(), config.GetModelName())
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
	setModelThinkingEffort(cloned, clamped, capVal.SupportedEfforts)
	return cloned
}

func probeAndSaveLiteCallEfforts(
	ctx context.Context,
	model *ypb.AIModelConfig,
	forceReprobe bool,
	probeOpts ...ai.EffortProbeOption,
) (*yakit.ModelEffortCapability, bool) {
	if model == nil || model.GetProvider() == nil {
		return nil, false
	}
	connKey := yakit.ModelEffortConnectionKey(model.GetProvider())
	modelName := strings.TrimSpace(model.GetModelName())
	if connKey == "" || modelName == "" {
		return nil, false
	}
	key := connKey + "\x00" + modelName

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

	db := schema.GetGormProfileDatabase()
	if !forceReprobe {
		if stored, ok := yakit.GetModelEffortCapability(db, model.GetProvider(), modelName); ok && stored != nil && stored.Probed {
			flight.cap, flight.ok = stored, true
			return flight.cap, true
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	res := liteCallEffortProber(probeCtx, model, probeOpts...)
	if !res.Probed {
		return nil, false
	}
	if err := yakit.SaveModelEffortCapability(db, model.GetProvider(), modelName, res.SupportedEfforts); err != nil {
		log.Warnf("save probed model effort capability failed for %q: %v", modelName, err)
	}
	flight.cap = &yakit.ModelEffortCapability{
		Probed:           true,
		SupportedEfforts: aispec.NormalizeSupportedEfforts(res.SupportedEfforts),
	}
	flight.ok = true
	return flight.cap, true
}

// liteCallAttemptCapture intercepts Attempt 1 callbacks so an HTTP 400/422
// before output never leaks an empty stream, premature diagnostics, or duplicate
// usage accounting when LiteCall transparently retries on Attempt 2.
type liteCallAttemptCapture struct {
	emittedOutput atomic.Bool
	mu            sync.Mutex
	statusCode    int
	bodyPreview   string
	deferred      []func()
}

func (c *liteCallAttemptCapture) deferCall(fn func()) {
	c.mu.Lock()
	c.deferred = append(c.deferred, fn)
	c.mu.Unlock()
}

func (c *liteCallAttemptCapture) replay() {
	c.mu.Lock()
	fns := c.deferred
	c.deferred = nil
	c.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

func (c *liteCallAttemptCapture) recordHTTP(header, body []byte) {
	c.mu.Lock()
	if sc := lowhttp.GetStatusCodeFromResponse(header); sc > 0 {
		c.statusCode = sc
	}
	if len(body) > 0 {
		c.bodyPreview = string(body)
	}
	c.mu.Unlock()
}

func (c *liteCallAttemptCapture) snapshot() (int, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.statusCode, c.bodyPreview
}

func (c *liteCallAttemptCapture) wrapStream(downstream func(io.Reader)) func(io.Reader) {
	return func(r io.Reader) {
		var buf [1]byte
		n, err := r.Read(buf[:])
		if n == 0 && err != nil {
			return
		}
		c.emittedOutput.Store(true)
		if n > 0 {
			downstream(io.MultiReader(bytes.NewReader(buf[:n]), r))
			return
		}
		downstream(r)
	}
}

func (c *liteCallAttemptCapture) buildOpts(callerCfg *aispec.AIConfig, callOpts []aispec.AIConfigOption) []aispec.AIConfigOption {
	opts := make([]aispec.AIConfigOption, 0, len(callOpts)+9)
	opts = append(opts, callOpts...)
	opts = append(opts, aispec.WithYieldOnClientError(true))
	if callerCfg.StreamHandler != nil {
		opts = append(opts, aispec.WithStreamHandler(c.wrapStream(callerCfg.StreamHandler)))
	}
	if callerCfg.ReasonStreamHandler != nil {
		opts = append(opts, aispec.WithReasonStreamHandler(c.wrapStream(callerCfg.ReasonStreamHandler)))
	}
	if callerCfg.ToolCallArgumentsStreamHandler != nil {
		opts = append(opts, aispec.WithToolCallArgumentsStreamHandler(c.wrapStream(callerCfg.ToolCallArgumentsStreamHandler)))
	}
	if orig := callerCfg.ToolCallCallback; orig != nil {
		opts = append(opts, aispec.WithToolCallCallback(func(calls []*aispec.ToolCall) {
			if len(calls) > 0 {
				c.emittedOutput.Store(true)
			}
			orig(calls)
		}))
	}
	if orig := callerCfg.UsageCallback; orig != nil {
		opts = append(opts, aispec.WithUsageCallback(func(u *aispec.ChatUsage) { c.deferCall(func() { orig(u) }) }))
	}
	opts = append(opts,
		aispec.WithRawHTTPResponseHeaderCallback(func(h []byte) {
			h = bytes.Clone(h)
			c.recordHTTP(h, nil)
			if orig := callerCfg.RawHTTPResponseHeaderCallback; orig != nil {
				c.deferCall(func() { orig(h) })
			}
		}),
		aispec.WithRawHTTPResponseCallback(func(h, b []byte) {
			h, b = bytes.Clone(h), bytes.Clone(b)
			c.recordHTTP(h, b)
			if orig := callerCfg.RawHTTPResponseCallback; orig != nil {
				c.deferCall(func() { orig(h, b) })
			}
		}),
		aispec.WithRawHTTPRequestResponseCallback(func(q, h, b []byte, u *aispec.ChatUsage) {
			q, h, b = bytes.Clone(q), bytes.Clone(h), bytes.Clone(b)
			c.recordHTTP(h, b)
			if orig := callerCfg.RawHTTPRequestResponseCallback; orig != nil {
				c.deferCall(func() { orig(q, h, b, u) })
			}
		}),
	)
	return opts
}

func createLiteCallCallbackWithExtraOpts(baseModel *ypb.AIModelConfig, extraOpts ...aispec.AIConfigOption) (AICallbackType, error) {
	if baseModel == nil || baseModel.GetProvider() == nil {
		return nil, utils.Error("provider config is nil")
	}
	cleanBase := proto.Clone(baseModel).(*ypb.AIModelConfig)
	attempt1Cfg := proto.Clone(cleanBase).(*ypb.AIModelConfig)
	appliedLevel, wasProbed := applyLiteCallEffort(attempt1Cfg)
	if wasProbed && appliedLevel == "" {
		return CreateCallbackFromConfigWithExtraOpts(attempt1Cfg, extraOpts...)
	}

	buildChatter := func(modelCfg *ypb.AIModelConfig) (aispec.GeneralChatter, error) {
		return ai.LoadChater(modelCfg.GetProvider().GetType(), append(aispec.BuildOptionsFromConfig(modelCfg), extraOpts...)...)
	}
	chatter1, err := buildChatter(attempt1Cfg)
	if err != nil {
		return nil, err
	}

	retryableChatter := func(prompt string, callOpts ...aispec.AIConfigOption) (string, error) {
		// Respect explicit per-request thinking overrides without LiteCall probing.
		if aispec.NewDefaultAIConfig(callOpts...).ThinkingLevel != "" {
			return chatter1(prompt, callOpts...)
		}
		callerCfg := aispec.NewDefaultAIConfig(append(append([]aispec.AIConfigOption{}, extraOpts...), callOpts...)...)
		callerCtx := callerCfg.Context
		if callerCtx == nil {
			callerCtx = context.Background()
		}

		cap1 := &liteCallAttemptCapture{}
		output, callErr := chatter1(prompt, cap1.buildOpts(callerCfg, callOpts)...)
		sc, body := cap1.snapshot()
		if body == "" && aispec.IsLikelyErrorResponseBody(output) {
			body = output
		}

		failed := callErr != nil || sc >= 400 || aispec.IsLikelyErrorResponseBody(output)
		if !failed || cap1.emittedOutput.Load() || callerCtx.Err() != nil {
			cap1.replay()
			return output, callErr
		}

		errKind := aispec.ClassifyThinkingEffortError(sc, body, callErr)
		if errKind != aispec.ThinkingErrUnsupportedParam &&
			errKind != aispec.ThinkingErrUnsupportedValue &&
			errKind != aispec.ThinkingErrOpaqueClientError {
			cap1.replay()
			return output, callErr
		}

		errMsg := strings.TrimSpace(body)
		if errMsg == "" && callErr != nil {
			errMsg = callErr.Error()
		}
		capVal, ok := probeAndSaveLiteCallEfforts(callerCtx, cleanBase, wasProbed,
			ai.WithPreRejectedEffort(appliedLevel, errKind, errMsg))
		if !ok || capVal == nil {
			cap1.replay()
			return output, callErr
		}

		attempt2Cfg := proto.Clone(cleanBase).(*ypb.AIModelConfig)
		nextLevel := applyLiteCallEffortWithCap(attempt2Cfg, capVal)
		if nextLevel == appliedLevel {
			cap1.replay()
			return output, callErr
		}

		log.Warnf("single-model litecall: %s/%s rejected effort %q (status=%d), probed supported=%v, retrying with %q",
			cleanBase.GetProvider().GetType(), cleanBase.GetModelName(), appliedLevel, sc, capVal.SupportedEfforts, nextLevel)

		chatter2, buildErr := buildChatter(attempt2Cfg)
		if buildErr != nil {
			cap1.replay()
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
