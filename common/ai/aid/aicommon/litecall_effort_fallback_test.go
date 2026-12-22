package aicommon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiconfig"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type liteCallMockGateway struct {
	aispec.AIClient
	config *aispec.AIConfig
	handle func(cfg *aispec.AIConfig, prompt string) (string, error)
}

func (g *liteCallMockGateway) LoadOption(opts ...aispec.AIConfigOption) {
	g.config = aispec.NewDefaultAIConfig(opts...)
}
func (g *liteCallMockGateway) GetConfig() *aispec.AIConfig { return g.config }
func (g *liteCallMockGateway) CheckValid() error           { return nil }
func (g *liteCallMockGateway) Chat(prompt string, _ ...any) (string, error) {
	return g.handle(g.config, prompt)
}

func liteCallHTTPHeader(status int) []byte {
	return []byte(fmt.Sprintf("HTTP/1.1 %d %s\r\n\r\n", status, http.StatusText(status)))
}

func setupLiteCallEffortTest(t *testing.T, providerType string, handle func(*aispec.AIConfig, string) (string, error)) {
	t.Helper()
	yakit.GuardConfigurationForTest(t)
	aiconfig.EnsureConfigLoaded()
	prevTiered := consts.GetTieredAIConfig()
	prevProber := liteCallEffortProber
	yakit.ClearModelEffortCapabilityCache()
	resetLiteCallEffortProbeStateForTest()
	t.Cleanup(func() {
		consts.SetTieredAIConfig(prevTiered)
		liteCallEffortProber = prevProber
		yakit.ClearModelEffortCapabilityCache()
		resetLiteCallEffortProbeStateForTest()
	})
	aispec.Register(providerType, func() aispec.AIClient {
		return &liteCallMockGateway{handle: handle}
	})
}

func invokeSpeedText(t *testing.T, cfg *Config, prompt string) (string, string, error) {
	t.Helper()
	resp, err := cfg.CallSpeedPriorityAI(NewAIRequest(prompt))
	if err != nil {
		return "", "", err
	}
	raw, readErr := io.ReadAll(resp.GetOutputStreamReader("test", true, cfg.GetEmitter()))
	if readErr != nil {
		return string(raw), resp.GetThinkingLevel(), readErr
	}
	return string(raw), resp.GetThinkingLevel(), resp.GetError()
}

func invokeQualityText(t *testing.T, cfg *Config, prompt string) (string, string, error) {
	t.Helper()
	resp, err := cfg.CallQualityPriorityAI(NewAIRequest(prompt))
	if err != nil {
		return "", "", err
	}
	raw, readErr := io.ReadAll(resp.GetOutputStreamReader("test", true, cfg.GetEmitter()))
	if readErr != nil {
		return string(raw), resp.GetThinkingLevel(), readErr
	}
	return string(raw), resp.GetThinkingLevel(), resp.GetError()
}

func TestLiteCall_UsesStoredLowestSupportedEffortWithoutProbing(t *testing.T) {
	const providerType = "litecall-stored-lowest-test"
	var observedLevels []string
	var probeCalls atomic.Int32

	setupLiteCallEffortTest(t, providerType, func(cfg *aispec.AIConfig, prompt string) (string, error) {
		observedLevels = append(observedLevels, cfg.ThinkingLevel)
		if cfg.StreamHandler != nil {
			cfg.StreamHandler(strings.NewReader("ok"))
		}
		return "ok", nil
	})
	liteCallEffortProber = func(ctx context.Context, model *ypb.AIModelConfig, _ ...ai.EffortProbeOption) ai.EffortProbeResult {
		probeCalls.Add(1)
		return ai.EffortProbeResult{}
	}

	high := "high"
	provider := &ypb.ThirdPartyApplicationConfig{
		Type:            providerType,
		BaseURL:         "http://10.0.1.1:8000/v1",
		ReasoningEffort: &high,
	}
	require.NoError(t, yakit.SaveModelEffortCapability(consts.GetGormProfileDatabase(), provider, "self-hosted-o3", []string{"low", "medium", "high"}))

	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled:         true,
		SingleModelMode: true,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			ModelName: "self-hosted-o3",
			Provider:  provider,
		}},
	})

	cfg := NewConfig(context.Background(),
		WithSingleAIModelMode(true),
		WithTieredAICallback(true),
		WithDisableAutoSkills(true),
		WithDisableCreateDBRuntime(true),
	)
	out, thinking, err := invokeSpeedText(t, cfg, "classify")
	require.NoError(t, err)
	assert.Equal(t, "ok", out)
	assert.Equal(t, "low", thinking)
	assert.Equal(t, []string{"low"}, observedLevels)
	assert.Equal(t, int32(0), probeCalls.Load(), "already-probed model must never probe again")

	// Also verify explicit primary-model clamping when user manually set "none" on Quality.
	none := "none"
	providerNone := &ypb.ThirdPartyApplicationConfig{
		Type:            providerType,
		BaseURL:         "http://10.0.1.1:8000/v1",
		ReasoningEffort: &none,
	}
	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled:         true,
		SingleModelMode: true,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			ModelName: "self-hosted-o3",
			Provider:  providerNone,
		}},
	})
	_, qThinking, qErr := invokeQualityText(t, cfg, "main-task")
	require.NoError(t, qErr)
	assert.Equal(t, "low", qThinking, "Quality path must also clamp unsupported 'none' using stored metadata")
}

func TestLiteCall_StoredEmptySupportedEffortsOmitsThinkingParam(t *testing.T) {
	const providerType = "litecall-stored-empty-test"
	var observedLevels []string

	setupLiteCallEffortTest(t, providerType, func(cfg *aispec.AIConfig, prompt string) (string, error) {
		observedLevels = append(observedLevels, cfg.ThinkingLevel)
		if cfg.StreamHandler != nil {
			cfg.StreamHandler(strings.NewReader("ok"))
		}
		return "ok", nil
	})

	high := "high"
	provider := &ypb.ThirdPartyApplicationConfig{
		Type:            providerType,
		BaseURL:         "http://10.0.1.2:8000/v1",
		ReasoningEffort: &high,
	}
	require.NoError(t, yakit.SaveModelEffortCapability(consts.GetGormProfileDatabase(), provider, "self-hosted-plain", nil))

	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled:         true,
		SingleModelMode: true,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			ModelName: "self-hosted-plain",
			Provider:  provider,
		}},
	})

	cfg := NewConfig(context.Background(),
		WithSingleAIModelMode(true),
		WithTieredAICallback(true),
		WithDisableAutoSkills(true),
		WithDisableCreateDBRuntime(true),
	)
	out, thinking, err := invokeSpeedText(t, cfg, "summarize")
	require.NoError(t, err)
	assert.Equal(t, "ok", out)
	assert.Equal(t, "", thinking)
	assert.Equal(t, []string{""}, observedLevels)
}

func TestLiteCall_UnprobedNoneRejectedProbesOnceCachesAndRetries(t *testing.T) {
	const providerType = "litecall-lazy-probe-test"
	var mu sync.Mutex
	var observedLevels []string
	var probeCalls atomic.Int32

	setupLiteCallEffortTest(t, providerType, func(cfg *aispec.AIConfig, prompt string) (string, error) {
		mu.Lock()
		observedLevels = append(observedLevels, cfg.ThinkingLevel)
		mu.Unlock()
		if cfg.ThinkingLevel == "none" {
			// Simulate ChatBase invoking StreamHandler with an empty closed reader on HTTP 400.
			if cfg.StreamHandler != nil {
				cfg.StreamHandler(strings.NewReader(""))
			}
			body := `{"error":{"message":"Invalid value: 'none'. Supported values are: 'low', 'medium', 'high'"}}`
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, liteCallHTTPHeader(400), []byte(body), nil)
			}
			if cfg.UsageCallback != nil {
				cfg.UsageCallback(&aispec.ChatUsage{PromptTokens: 999})
			}
			return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
		}
		if cfg.RawHTTPResponseHeaderCallback != nil {
			cfg.RawHTTPResponseHeaderCallback(liteCallHTTPHeader(200))
		}
		if cfg.StreamHandler != nil {
			cfg.StreamHandler(strings.NewReader("recovered-ok"))
		}
		if cfg.UsageCallback != nil {
			cfg.UsageCallback(&aispec.ChatUsage{PromptTokens: 42})
		}
		return "recovered-ok", nil
	})
	liteCallEffortProber = func(ctx context.Context, model *ypb.AIModelConfig, _ ...ai.EffortProbeOption) ai.EffortProbeResult {
		probeCalls.Add(1)
		return ai.EffortProbeResult{
			Probed:           true,
			SupportedEfforts: []string{"low", "medium", "high"},
		}
	}

	high := "high"
	provider := &ypb.ThirdPartyApplicationConfig{
		Type:            providerType,
		BaseURL:         "http://10.0.1.3:8000/v1",
		ReasoningEffort: &high,
	}
	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled:         true,
		SingleModelMode: true,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			ModelName: "internal-reasoning-lazy",
			Provider:  provider,
		}},
	})

	var usageCount atomic.Int32
	var lastPromptTokens atomic.Int32
	cfg := NewConfig(context.Background(),
		WithSingleAIModelMode(true),
		WithTieredAICallback(true),
		WithUserUsageCallback(func(u *aispec.ChatUsage) {
			usageCount.Add(1)
			if u != nil {
				lastPromptTokens.Store(int32(u.PromptTokens))
			}
		}),
		WithDisableAutoSkills(true),
		WithDisableCreateDBRuntime(true),
	)

	// 1st LiteCall: tries "none" -> 400 -> probes once -> saves ["low","medium","high"] -> retries with "low".
	out1, thinking1, err1 := invokeSpeedText(t, cfg, "first")
	require.NoError(t, err1)
	assert.Equal(t, "recovered-ok", out1)
	assert.Equal(t, "low", thinking1)
	assert.Equal(t, int32(1), probeCalls.Load())
	assert.Equal(t, []string{"none", "low"}, observedLevels)
	assert.Equal(t, int32(1), usageCount.Load(), "failed Attempt 1 UsageCallback must be suppressed; only Attempt 2 fires")
	assert.Equal(t, int32(42), lastPromptTokens.Load())

	// Persisted metadata store must now carry the probed supported efforts.
	stored, ok := yakit.GetModelEffortCapability(consts.GetGormProfileDatabase(), provider, "internal-reasoning-lazy")
	require.True(t, ok)
	assert.Equal(t, []string{"low", "medium", "high"}, stored.SupportedEfforts)

	// 2nd LiteCall: directly sends "low" with zero probes and zero 400s!
	out2, thinking2, err2 := invokeSpeedText(t, cfg, "second")
	require.NoError(t, err2)
	assert.Equal(t, "recovered-ok", out2)
	assert.Equal(t, "low", thinking2)
	assert.Equal(t, int32(1), probeCalls.Load(), "subsequent calls must never probe again")
	assert.Equal(t, []string{"none", "low", "low"}, observedLevels)
}

func TestLiteCall_ConcurrentFailuresDeduplicateProbeViaSingleflight(t *testing.T) {
	const providerType = "litecall-singleflight-test"
	var probeCalls atomic.Int32
	probeStarted := make(chan struct{}, 1)
	releaseProbe := make(chan struct{})

	setupLiteCallEffortTest(t, providerType, func(cfg *aispec.AIConfig, prompt string) (string, error) {
		if cfg.ThinkingLevel == "none" {
			body := `{"error":{"message":"Unknown parameter: 'reasoning_effort'"}}`
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, liteCallHTTPHeader(400), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
		}
		if cfg.StreamHandler != nil {
			cfg.StreamHandler(strings.NewReader("ok:" + cfg.ThinkingLevel))
		}
		return "ok:" + cfg.ThinkingLevel, nil
	})
	liteCallEffortProber = func(ctx context.Context, model *ypb.AIModelConfig, _ ...ai.EffortProbeOption) ai.EffortProbeResult {
		probeCalls.Add(1)
		select {
		case probeStarted <- struct{}{}:
		default:
		}
		<-releaseProbe
		return ai.EffortProbeResult{
			Probed:           true,
			SupportedEfforts: nil, // rejects all thinking params
		}
	}

	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled:         true,
		SingleModelMode: true,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			ModelName: "internal-plain-concurrent",
			Provider: &ypb.ThirdPartyApplicationConfig{
				Type:    providerType,
				BaseURL: "http://10.0.1.4:8000/v1",
			},
		}},
	})

	cfg := NewConfig(context.Background(),
		WithSingleAIModelMode(true),
		WithTieredAICallback(true),
		WithDisableAutoSkills(true),
		WithDisableCreateDBRuntime(true),
	)

	const workers = 5
	var wg sync.WaitGroup
	errs := make([]error, workers)
	outs := make([]string, workers)
	thinkings := make([]string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			outs[idx], thinkings[idx], errs[idx] = invokeSpeedText(t, cfg, fmt.Sprintf("task-%d", idx))
		}(i)
	}
	<-probeStarted
	close(releaseProbe)
	wg.Wait()

	assert.Equal(t, int32(1), probeCalls.Load(), "concurrent LiteCall failures must share a single probe")
	for i := 0; i < workers; i++ {
		require.NoError(t, errs[i])
		assert.Equal(t, "ok:", outs[i])
		assert.Equal(t, "", thinkings[i], "fallback to empty supported list must report empty ThinkingLevel")
	}
}

func TestLiteCall_HotSwappedBackendSelfHealsAndUpdatesStoredEfforts(t *testing.T) {
	const providerType = "litecall-hotswap-test"
	var probeCalls atomic.Int32

	setupLiteCallEffortTest(t, providerType, func(cfg *aispec.AIConfig, prompt string) (string, error) {
		if cfg.ThinkingLevel == "none" {
			body := `{"error":{"message":"Invalid value: 'none'. Supported values are: 'low', 'medium', 'high'"}}`
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, liteCallHTTPHeader(400), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
		}
		if cfg.StreamHandler != nil {
			cfg.StreamHandler(strings.NewReader("healed"))
		}
		return "healed", nil
	})
	liteCallEffortProber = func(ctx context.Context, model *ypb.AIModelConfig, _ ...ai.EffortProbeOption) ai.EffortProbeResult {
		probeCalls.Add(1)
		return ai.EffortProbeResult{
			Probed:           true,
			SupportedEfforts: []string{"low", "medium", "high"},
		}
	}

	provider := &ypb.ThirdPartyApplicationConfig{
		Type:    providerType,
		BaseURL: "http://10.0.1.5:8000/v1",
	}
	// Previously probed as supporting "none", now internal ops replaced the backend.
	require.NoError(t, yakit.SaveModelEffortCapability(consts.GetGormProfileDatabase(), provider, "internal-alias", []string{"none", "low", "medium", "high"}))

	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled:         true,
		SingleModelMode: true,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			ModelName: "internal-alias",
			Provider:  provider,
		}},
	})

	cfg := NewConfig(context.Background(),
		WithSingleAIModelMode(true),
		WithTieredAICallback(true),
		WithDisableAutoSkills(true),
		WithDisableCreateDBRuntime(true),
	)

	out, thinking, err := invokeSpeedText(t, cfg, "check")
	require.NoError(t, err)
	assert.Equal(t, "healed", out)
	assert.Equal(t, "low", thinking)
	assert.Equal(t, int32(1), probeCalls.Load())

	stored, ok := yakit.GetModelEffortCapability(consts.GetGormProfileDatabase(), provider, "internal-alias")
	require.True(t, ok)
	assert.Equal(t, []string{"low", "medium", "high"}, stored.SupportedEfforts)
}

func TestLiteCall_TransientErrorDoesNotTriggerProbeOrPoisonCache(t *testing.T) {
	const providerType = "litecall-transient-test"
	var probeCalls atomic.Int32

	setupLiteCallEffortTest(t, providerType, func(cfg *aispec.AIConfig, prompt string) (string, error) {
		if cfg.RawHTTPRequestResponseCallback != nil {
			cfg.RawHTTPRequestResponseCallback(nil, liteCallHTTPHeader(502), []byte("bad gateway"), nil)
		}
		return "", fmt.Errorf("AI provider returned HTTP 502: bad gateway")
	})
	liteCallEffortProber = func(ctx context.Context, model *ypb.AIModelConfig, _ ...ai.EffortProbeOption) ai.EffortProbeResult {
		probeCalls.Add(1)
		return ai.EffortProbeResult{}
	}

	provider := &ypb.ThirdPartyApplicationConfig{
		Type:    providerType,
		BaseURL: "http://10.0.1.6:8000/v1",
	}
	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled:         true,
		SingleModelMode: true,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			ModelName: "internal-502",
			Provider:  provider,
		}},
	})

	cfg := NewConfig(context.Background(),
		WithSingleAIModelMode(true),
		WithTieredAICallback(true),
		WithDisableAutoSkills(true),
		WithDisableCreateDBRuntime(true),
	)

	_, _, err := invokeSpeedText(t, cfg, "check")
	require.Error(t, err)
	assert.Equal(t, int32(0), probeCalls.Load(), "502 transient error must not trigger effort probing")
	_, found := yakit.GetModelEffortCapability(consts.GetGormProfileDatabase(), provider, "internal-502")
	assert.False(t, found)
}

func TestLiteCall_RealHTTPEndToEndProbePersistAndReuse(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	aiconfig.EnsureConfigLoaded()

	prevTiered := consts.GetTieredAIConfig()
	yakit.ClearModelEffortCapabilityCache()
	resetLiteCallEffortProbeStateForTest()
	db := consts.GetGormProfileDatabase()

	t.Cleanup(func() {
		consts.SetTieredAIConfig(prevTiered)
		yakit.ClearModelEffortCapabilityCache()
		resetLiteCallEffortProbeStateForTest()
	})

	var mu sync.Mutex
	var recordedRequests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(raw, &payload)
		effort, _ := payload["reasoning_effort"].(string)

		mu.Lock()
		recordedRequests = append(recordedRequests, effort)
		mu.Unlock()

		// Simulate an internal self-hosted service that returns an opaque Chinese
		// HTTP 400 for "none", "xhigh", and "max", while accepting "", "low",
		// "medium", and "high".
		switch effort {
		case "", "low", "medium", "high":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok-%s\"},\"finish_reason\":null}]}\n\n", effort)
			_, _ = fmt.Fprint(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2,\"total_tokens\":12}}\n\n")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprint(w, `{"code":400,"msg":"参数错误"}`)
		}
	}))
	defer server.Close()

	high := "high"
	provider := &ypb.ThirdPartyApplicationConfig{
		Type:            "openai",
		APIKey:          "internal-e2e-key",
		Domain:          strings.TrimPrefix(server.URL, "http://"),
		NoHttps:         true,
		ReasoningEffort: &high,
	}
	model := &ypb.AIModelConfig{
		ModelName: "self-hosted-e2e-model",
		Provider:  provider,
	}
	// Enable RetryForever=true to prove opaque 400 on Attempt 1 yields immediately
	// to LiteCall capability probing instead of hanging in ChatWithGlobalRetry.
	saved, err := yakit.SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		SingleModelMode:   true,
		RetryForever:      true,
		IntelligentModels: []*ypb.AIModelConfig{model},
	})
	require.NoError(t, err)
	require.NoError(t, yakit.ApplyAIGlobalConfig(db, saved))

	cfg := NewConfig(context.Background(),
		WithSingleAIModelMode(true),
		WithTieredAICallback(true),
		WithDisableAutoSkills(true),
		WithDisableCreateDBRuntime(true),
	)

	// 1st LiteCall: optimistically sends "none" -> opaque 400 -> runs real HTTP probe
	// WITHOUT re-sending "none" -> discovers ["low","medium","high"] -> persists to DB ->
	// retries with "low".
	out1, thinking1, err1 := invokeSpeedText(t, cfg, "first auxiliary task")
	require.NoError(t, err1)
	assert.Equal(t, "ok-low", out1)
	assert.Equal(t, "low", thinking1)

	mu.Lock()
	firstRunEfforts := append([]string{}, recordedRequests...)
	mu.Unlock()
	noneCount := 0
	for _, e := range firstRunEfforts {
		if e == "none" {
			noneCount++
		}
	}
	assert.Equal(t, 1, noneCount, "pre-rejected 'none' from Attempt 1 must not be probed a second time")

	// Explicit per-request ThinkingLevel override must pass through untouched.
	respOverride, err := cfg.CallSpeedPriorityAI(NewAIRequest(
		"explicit-high",
		WithAIRequest_ExtraSpecOpts(aispec.WithThinkingLevel("high")),
	))
	require.NoError(t, err)
	rawOverride, err := io.ReadAll(respOverride.GetOutputStreamReader("test", true, cfg.GetEmitter()))
	require.NoError(t, err)
	require.NoError(t, respOverride.GetError())
	assert.Equal(t, "ok-high", string(rawOverride))
	assert.Equal(t, "high", respOverride.GetThinkingLevel())

	// Verify persistence across simulated restart (clear memory cache, lookup using original Domain-only provider).
	yakit.ClearModelEffortCapabilityCache()
	persistedCap, ok := yakit.GetModelEffortCapability(db, provider, "self-hosted-e2e-model")
	require.True(t, ok, "Domain-only provider and migrated BaseURL provider must hit the same stored record")
	assert.Equal(t, []string{"low", "medium", "high"}, persistedCap.SupportedEfforts)

	// Clear memory cache again and issue a 2nd LiteCall after "restart": must read from DB and send ONLY ONE "low" request!
	yakit.ClearModelEffortCapabilityCache()
	mu.Lock()
	recordedRequests = nil
	mu.Unlock()

	out2, thinking2, err2 := invokeSpeedText(t, cfg, "second auxiliary task")
	require.NoError(t, err2)
	assert.Equal(t, "ok-low", out2)
	assert.Equal(t, "low", thinking2)

	mu.Lock()
	afterRestart := append([]string{}, recordedRequests...)
	mu.Unlock()
	assert.Equal(t, []string{"low"}, afterRestart, "after restart, stored capability must pick lowest effort directly with zero probes and zero 400s")
}

func TestLiteCall_DBLessMemoryCacheFallbackWithoutOpeningDiskDB(t *testing.T) {
	const providerType = "litecall-dbless-test"
	var observedLevels []string
	var probeCalls atomic.Int32

	setupLiteCallEffortTest(t, providerType, func(cfg *aispec.AIConfig, prompt string) (string, error) {
		observedLevels = append(observedLevels, cfg.ThinkingLevel)
		if cfg.ThinkingLevel == "none" {
			body := `{"error":{"message":"Invalid value: 'none'"}}`
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, liteCallHTTPHeader(400), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
		}
		if cfg.StreamHandler != nil {
			cfg.StreamHandler(strings.NewReader("dbless-ok"))
		}
		return "dbless-ok", nil
	})

	prevDB := schema.GetGormProfileDatabase()
	schema.SetGormProfileDatabase(nil)
	t.Cleanup(func() { schema.SetGormProfileDatabase(prevDB) })

	liteCallEffortProber = func(ctx context.Context, model *ypb.AIModelConfig, _ ...ai.EffortProbeOption) ai.EffortProbeResult {
		probeCalls.Add(1)
		return ai.EffortProbeResult{Probed: true, SupportedEfforts: []string{"low", "medium"}}
	}

	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled:         true,
		SingleModelMode: true,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			ModelName: "dbless-model",
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: providerType, BaseURL: "http://10.0.1.9:8000/v1"},
		}},
	})

	cfg := NewConfig(context.Background(),
		WithSingleAIModelMode(true),
		WithTieredAICallback(true),
		WithDisableAutoSkills(true),
		WithDisableCreateDBRuntime(true),
	)

	out1, thinking1, err1 := invokeSpeedText(t, cfg, "one")
	require.NoError(t, err1)
	assert.Equal(t, "dbless-ok", out1)
	assert.Equal(t, "low", thinking1)
	assert.Nil(t, schema.GetGormProfileDatabase(), "LiteCall must not lazily initialize a disk profile DB when none was bound")

	out2, thinking2, err2 := invokeSpeedText(t, cfg, "two")
	require.NoError(t, err2)
	assert.Equal(t, "dbless-ok", out2)
	assert.Equal(t, "low", thinking2)
	assert.Equal(t, int32(1), probeCalls.Load())
	assert.Equal(t, []string{"none", "low", "low"}, observedLevels)
}
