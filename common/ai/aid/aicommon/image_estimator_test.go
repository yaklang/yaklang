package aicommon

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiconfig"
	"github.com/yaklang/yaklang/common/ai/aid/aimedia"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestModelDeliverySpecKeepsRequestBudgetIndependent(t *testing.T) {
	spec := ModelDeliverySpec(&ypb.AIImageInputConfig{MaxLongEdge: 1024, MaxRequestBytes: 1024})
	require.Equal(t, 1024, spec.MaxLongEdge)
	require.Equal(t, aimedia.DefaultDeliveryMaxBytes, spec.MaxBytes)
	require.Equal(t, aimedia.DefaultDeliveryMinLongEdge, spec.MinLongEdge)
}

func requireResolvedTokenEstimator(t *testing.T, model *ypb.AIModelConfig, estimator aimedia.TokenEstimator, source, vendor string) {
	t.Helper()
	got := ResolveImageTokenEstimator(model)
	require.Equal(t, estimator, got.Estimator)
	require.Equal(t, source, got.Source)
	require.Equal(t, vendor, got.Vendor)
}

func TestResolveImageTokenEstimatorConfigurationWins(t *testing.T) {
	for _, tc := range []struct {
		name      string
		model     *ypb.AIModelConfig
		estimator aimedia.TokenEstimator
		source    string
		vendor    string
	}{
		{
			name:      "explicit config over profile",
			model:     &ypb.AIModelConfig{ModelName: "glm-5.3-flash", ImageTokenEstimator: " GRID32 "},
			estimator: aimedia.EstimatorGrid32,
			source:    "config",
		},
		{
			name:      "explicit conservative",
			model:     &ypb.AIModelConfig{ModelName: "unknown-model", ImageTokenEstimator: "Conservative"},
			estimator: aimedia.EstimatorConservative,
			source:    "config",
		},
		{
			name:      "invalid config falls back to profile",
			model:     &ypb.AIModelConfig{ModelName: "qwen4-max", ImageTokenEstimator: "not-a-grid"},
			estimator: aimedia.EstimatorGrid32,
			source:    "profile",
			vendor:    "qwen",
		},
		{
			name:      "empty config falls back to profile",
			model:     &ypb.AIModelConfig{ModelName: "org/GLM-5.3-Flash", ImageTokenEstimator: ""},
			estimator: aimedia.EstimatorGrid28,
			source:    "profile",
			vendor:    "zhipu",
		},
		{
			name:      "nil model uses default",
			model:     nil,
			estimator: aimedia.EstimatorConservative,
			source:    "default",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireResolvedTokenEstimator(t, tc.model, tc.estimator, tc.source, tc.vendor)
		})
	}
}

func TestResolveImageTokenEstimatorVendorModelNames(t *testing.T) {
	for _, tc := range []struct {
		name      string
		modelName string
		estimator aimedia.TokenEstimator
		vendor    string
	}{
		{"glm dotted version", "glm-4.5v", aimedia.EstimatorGrid28, "zhipu"},
		{"glm compact", "glm4v", aimedia.EstimatorGrid28, "zhipu"},
		{"glm next generation", "glm-6", aimedia.EstimatorGrid28, "zhipu"},
		{"chatglm", "chatglm3-6b", aimedia.EstimatorGrid28, "zhipu"},
		{"z-ai org", "z-ai/mystery-vl", aimedia.EstimatorGrid28, "zhipu"},
		{"multi-segment z-ai org", "openrouter/z-ai/mystery-vl", aimedia.EstimatorGrid28, "zhipu"},
		{"kimi next generation", "kimi-k3", aimedia.EstimatorGrid28, "moonshot"},
		{"moonshot vision", "moonshot-v1-vision", aimedia.EstimatorGrid28, "moonshot"},
		{"moonshotai org", "moonshotai/mystery-vl", aimedia.EstimatorGrid28, "moonshot"},
		{"minimax mixed case", "MiniMax-VL-01", aimedia.EstimatorGrid28, "minimax"},
		{"minimax next generation", "minimax-m4", aimedia.EstimatorGrid28, "minimax"},
		{"memfit minimax", "memfit-minimax-m3", aimedia.EstimatorGrid28, "minimax"},
		{"abab", "abab6.5s-chat", aimedia.EstimatorGrid28, "minimax"},
		{"doubao vision", "doubao-1.5-vision-pro", aimedia.EstimatorGrid28, "volcengine"},
		{"seed exact token", "seed-oss-36b", aimedia.EstimatorGrid28, "volcengine"},
		{"bytedance org", "bytedance/mystery-vl", aimedia.EstimatorGrid28, "volcengine"},
		{"claude", "claude-sonnet-4-5", aimedia.EstimatorGrid28, "anthropic"},
		{"claude compact", "claude3", aimedia.EstimatorGrid28, "anthropic"},
		{"anthropic org", "anthropic/mystery-vl", aimedia.EstimatorGrid28, "anthropic"},
		{"qwen vl", "qwen-vl-max", aimedia.EstimatorGrid32, "qwen"},
		{"qwen3 vl", "qwen3-vl", aimedia.EstimatorGrid32, "qwen"},
		{"qwen four", "qwen4-max", aimedia.EstimatorGrid32, "qwen"},
		{"qwen dotted", "qwen2.5-vl", aimedia.EstimatorGrid32, "qwen"},
		{"qwen org", "Qwen/Qwen2.5-VL", aimedia.EstimatorGrid32, "qwen"},
		{"tongyi", "tongyi-vl-plus", aimedia.EstimatorGrid32, "qwen"},
		{"qwq exact token", "qwq-32b", aimedia.EstimatorGrid32, "qwen"},
		{"qvq exact token", "qvq-max", aimedia.EstimatorGrid32, "qwen"},
		{"gemini", "gemini-2.5-pro", aimedia.EstimatorGrid32, "google"},
		{"google org", "google/mystery-vl", aimedia.EstimatorGrid32, "google"},
		{"deepseek vl2", "deepseek-vl2", aimedia.EstimatorPatch32, "deepseek"},
		{"deepseek five", "deepseek-v5", aimedia.EstimatorPatch32, "deepseek"},
		{"deepseek org", "deepseek-ai/mystery-vl", aimedia.EstimatorPatch32, "deepseek"},
		{"gpt4o compact", "gpt4o", aimedia.EstimatorTile512, "openai"},
		{"gpt four o", "gpt-4o", aimedia.EstimatorTile512, "openai"},
		{"gpt five", "gpt-5", aimedia.EstimatorTile512, "openai"},
		{"o4 mini", "o4-mini", aimedia.EstimatorTile512, "openai"},
		{"o1 preview", "o1-preview", aimedia.EstimatorTile512, "openai"},
		{"openai org", "openai/mystery-vl", aimedia.EstimatorTile512, "openai"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireResolvedTokenEstimator(t, &ypb.AIModelConfig{ModelName: tc.modelName}, tc.estimator, "profile", tc.vendor)
		})
	}
}

func TestResolveImageTokenEstimatorModelNameWinsOverProvider(t *testing.T) {
	for _, tc := range []struct {
		name      string
		model     *ypb.AIModelConfig
		estimator aimedia.TokenEstimator
		vendor    string
	}{
		{
			name:      "tongyi proxy serving minimax",
			model:     &ypb.AIModelConfig{ModelName: "minimax-m3", Provider: &ypb.ThirdPartyApplicationConfig{Type: "tongyi"}},
			estimator: aimedia.EstimatorGrid28, vendor: "minimax",
		},
		{
			name:      "openai proxy serving qwen",
			model:     &ypb.AIModelConfig{ModelName: "qwen4-max", Provider: &ypb.ThirdPartyApplicationConfig{Type: "openai", Domain: "proxy.internal"}},
			estimator: aimedia.EstimatorGrid32, vendor: "qwen",
		},
		{
			name:      "aibalance proxying kimi",
			model:     &ypb.AIModelConfig{ModelName: "kimi-k3", Provider: &ypb.ThirdPartyApplicationConfig{Type: "aibalance"}},
			estimator: aimedia.EstimatorGrid28, vendor: "moonshot",
		},
		{
			name:      "openrouter proxying deepseek",
			model:     &ypb.AIModelConfig{ModelName: "deepseek-v5", Provider: &ypb.ThirdPartyApplicationConfig{Type: "openrouter"}},
			estimator: aimedia.EstimatorPatch32, vendor: "deepseek",
		},
		{
			name:      "siliconflow proxying qwen",
			model:     &ypb.AIModelConfig{ModelName: "Qwen/Qwen2.5-VL", Provider: &ypb.ThirdPartyApplicationConfig{Type: "siliconflow"}},
			estimator: aimedia.EstimatorGrid32, vendor: "qwen",
		},
		{
			name:      "custom proxy serving claude",
			model:     &ypb.AIModelConfig{ModelName: "claude3", Provider: &ypb.ThirdPartyApplicationConfig{Type: "custom"}},
			estimator: aimedia.EstimatorGrid28, vendor: "anthropic",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireResolvedTokenEstimator(t, tc.model, tc.estimator, "profile", tc.vendor)
		})
	}
}

func TestResolveImageTokenEstimatorProviderFallback(t *testing.T) {
	for _, tc := range []struct {
		name      string
		model     *ypb.AIModelConfig
		estimator aimedia.TokenEstimator
		source    string
		vendor    string
	}{
		{
			name:      "volcengine endpoint alias",
			model:     &ypb.AIModelConfig{ModelName: "ep-20260501-abc", Provider: &ypb.ThirdPartyApplicationConfig{Type: "volcengine"}},
			estimator: aimedia.EstimatorGrid28, source: "profile", vendor: "volcengine",
		},
		{
			name:      "anthropic official domain alias",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Domain: "api.anthropic.com"}},
			estimator: aimedia.EstimatorGrid28, source: "profile", vendor: "anthropic",
		},
		{
			name:      "openai empty endpoint alias",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "openai"}},
			estimator: aimedia.EstimatorTile512, source: "profile", vendor: "openai",
		},
		{
			name:      "openai official domain alias",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "openai", Domain: "api.openai.com"}},
			estimator: aimedia.EstimatorTile512, source: "profile", vendor: "openai",
		},
		{
			name:      "openai azure host alias",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "openai", BaseURL: "https://example.openai.azure.com/v1"}},
			estimator: aimedia.EstimatorTile512, source: "profile", vendor: "openai",
		},
		{
			name:      "chatglm provider type",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "chatglm"}},
			estimator: aimedia.EstimatorGrid28, source: "profile", vendor: "zhipu",
		},
		{
			name:      "moonshot provider type",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "moonshot"}},
			estimator: aimedia.EstimatorGrid28, source: "profile", vendor: "moonshot",
		},
		{
			name:      "minimax provider type",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "minimax"}},
			estimator: aimedia.EstimatorGrid28, source: "profile", vendor: "minimax",
		},
		{
			name:      "ark provider type endpoint alias",
			model:     &ypb.AIModelConfig{ModelName: "ep-20260501-abc", Provider: &ypb.ThirdPartyApplicationConfig{Type: "ark"}},
			estimator: aimedia.EstimatorGrid28, source: "profile", vendor: "volcengine",
		},
		{
			name:      "claude provider type",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "claude"}},
			estimator: aimedia.EstimatorGrid28, source: "profile", vendor: "anthropic",
		},
		{
			name:      "dashscope provider type",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "dashscope"}},
			estimator: aimedia.EstimatorGrid32, source: "profile", vendor: "qwen",
		},
		{
			name:      "gemini provider type",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "gemini"}},
			estimator: aimedia.EstimatorGrid32, source: "profile", vendor: "google",
		},
		{
			name:      "deepseek provider type",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "deepseek"}},
			estimator: aimedia.EstimatorPatch32, source: "profile", vendor: "deepseek",
		},
		{
			name:      "bigmodel host",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Domain: "open.bigmodel.cn"}},
			estimator: aimedia.EstimatorGrid28, source: "profile", vendor: "zhipu",
		},
		{
			name:      "moonshot host",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{BaseURL: "https://api.moonshot.ai/v1"}},
			estimator: aimedia.EstimatorGrid28, source: "profile", vendor: "moonshot",
		},
		{
			name:      "minimax host",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{BaseURL: "https://api.minimaxi.com/v1"}},
			estimator: aimedia.EstimatorGrid28, source: "profile", vendor: "minimax",
		},
		{
			name:      "volcengine host",
			model:     &ypb.AIModelConfig{ModelName: "ep-20260501-abc", Provider: &ypb.ThirdPartyApplicationConfig{Endpoint: "https://ark.cn-beijing.volces.com/api/v3"}},
			estimator: aimedia.EstimatorGrid28, source: "profile", vendor: "volcengine",
		},
		{
			name:      "qwen intl host",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1"}},
			estimator: aimedia.EstimatorGrid32, source: "profile", vendor: "qwen",
		},
		{
			name:      "google host",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{BaseURL: "https://generativelanguage.googleapis.com/v1beta"}},
			estimator: aimedia.EstimatorGrid32, source: "profile", vendor: "google",
		},
		{
			name:      "deepseek host",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{BaseURL: "https://api.deepseek.com/v1"}},
			estimator: aimedia.EstimatorPatch32, source: "profile", vendor: "deepseek",
		},
		{
			name:      "openai custom proxy is not openai",
			model:     &ypb.AIModelConfig{ModelName: "my-custom-vlm", Provider: &ypb.ThirdPartyApplicationConfig{Type: "openai", Domain: "proxy.internal"}},
			estimator: aimedia.EstimatorConservative, source: "default",
		},
		{
			name:      "aibalance never falls back by provider",
			model:     &ypb.AIModelConfig{ModelName: "memfit-vision-free", Provider: &ypb.ThirdPartyApplicationConfig{Type: "aibalance", BaseURL: "https://aibalance.yaklang.com/v1"}},
			estimator: aimedia.EstimatorConservative, source: "default",
		},
		{
			name:      "openrouter never falls back by host",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "openrouter", Domain: "api.anthropic.com"}},
			estimator: aimedia.EstimatorConservative, source: "default",
		},
		{
			name:      "siliconflow never falls back by host",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "siliconflow", Domain: "api.deepseek.com"}},
			estimator: aimedia.EstimatorConservative, source: "default",
		},
		{
			name:      "custom gateway never falls back by host",
			model:     &ypb.AIModelConfig{ModelName: "ep-20260501-abc", Provider: &ypb.ThirdPartyApplicationConfig{Type: "custom", BaseURL: "https://ark.cn-beijing.volces.com/api/v3"}},
			estimator: aimedia.EstimatorConservative, source: "default",
		},
		{
			name:      "ollama stays unknown",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "ollama"}},
			estimator: aimedia.EstimatorConservative, source: "default",
		},
		{
			name:      "vllm stays unknown",
			model:     &ypb.AIModelConfig{ModelName: "custom-alias", Provider: &ypb.ThirdPartyApplicationConfig{Type: "vllm"}},
			estimator: aimedia.EstimatorConservative, source: "default",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireResolvedTokenEstimator(t, tc.model, tc.estimator, tc.source, tc.vendor)
		})
	}
}

func TestResolveImageTokenEstimatorRejectsAmbiguousShortTokens(t *testing.T) {
	for _, modelName := range []string{
		"video3-codec",
		"my-seedling-model",
		"unknown-vlm",
		"notminimax-vl",
		"qwqx-32b",
		"o1x-preview",
	} {
		t.Run(modelName, func(t *testing.T) {
			requireResolvedTokenEstimator(t, &ypb.AIModelConfig{ModelName: modelName}, aimedia.EstimatorConservative, "default", "")
		})
	}
}

func estimatorImageFixture(t *testing.T) *aimedia.Image {
	t.Helper()
	pixels := image.NewRGBA(image.Rect(0, 0, 1024, 512))
	pixels.Set(1, 1, color.RGBA{R: 7, A: 255})
	var raw bytes.Buffer
	require.NoError(t, png.Encode(&raw, pixels))
	img, err := aimedia.FromBytes(context.Background(), raw.Bytes(), "image/png")
	require.NoError(t, err)
	return img
}

func useVisionTierConfig(t *testing.T, vision *ypb.AIModelConfig) {
	t.Helper()
	yakit.GuardConfigurationForTest(t)
	original := consts.GetTieredAIConfig()
	t.Cleanup(func() {
		consts.SetTieredAIConfig(original)
		aiconfig.ResetConfigLoaded()
		aiconfig.ResetAIGlobalConfigGetter()
		aiconfig.ResetNetworkConfigGetter()
	})
	aiconfig.ResetConfigLoaded()
	aiconfig.SetAIGlobalConfigGetter(func() (*ypb.AIGlobalConfig, error) {
		return &ypb.AIGlobalConfig{VisionModels: []*ypb.AIModelConfig{vision}}, nil
	})
	aiconfig.EnsureConfigLoaded()
}

func TestResolveVisionModelUsesVisionTier(t *testing.T) {
	vision := &ypb.AIModelConfig{
		ModelName: "glm-5.3-flash",
		Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai"},
	}
	useVisionTierConfig(t, vision)
	noop := func(c AICallerConfigIf, req *AIRequest) (*AIResponse, error) { return nil, nil }
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true), WithDisableCreateDBRuntime(true), WithQualityPriorityAICallback(noop))
	got, err := cfg.ResolveVisionModel()
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "glm-5.3-flash", got.GetModelName())
}

func TestResolveVisionModelReturnsNilForCustomCallbackOrDisabledTiering(t *testing.T) {
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true), WithDisableCreateDBRuntime(true),
		WithAICallback(func(AICallerConfigIf, *AIRequest) (*AIResponse, error) { return nil, nil }))
	got, err := cfg.ResolveVisionModel()
	require.NoError(t, err)
	require.Nil(t, got)

	previous := consts.GetTieredAIConfig()
	t.Cleanup(func() { consts.SetTieredAIConfig(previous) })
	consts.SetTieredAIConfig(nil)
	noop := func(c AICallerConfigIf, req *AIRequest) (*AIResponse, error) { return nil, nil }
	cfg = NewConfig(context.Background(), WithDisableAutoSkills(true), WithDisableCreateDBRuntime(true),
		WithQualityPriorityAICallback(noop))
	got, err = cfg.ResolveVisionModel()
	require.NoError(t, err)
	require.Nil(t, got)
}

func TestDescribeImageUsesResolvedVisionEstimator(t *testing.T) {
	vision := &ypb.AIModelConfig{
		ModelName: "glm-5.3-flash",
		Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai"},
	}
	useVisionTierConfig(t, vision)
	var visualTokens int64
	var readEvent *schema.AiOutputEvent
	callback := func(c AICallerConfigIf, req *AIRequest) (*AIResponse, error) {
		require.NotNil(t, req.imageBudget)
		visualTokens = req.imageBudget.NonTextTokens
		resp := NewAIResponse(c)
		resp.EmitOutputStream(strings.NewReader("Visible fact: the dialog is open."))
		resp.Close()
		return resp, nil
	}
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true), WithDisableCreateDBRuntime(true),
		WithWorkdir(t.TempDir()),
		WithEventHandler(func(event *schema.AiOutputEvent) {
			if event.NodeId == "image_context" && bytes.Contains(event.Content, []byte(`"state":"read"`)) {
				readEvent = event
			}
		}),
		WithQualityPriorityAICallback(callback), WithVisionPriorityAICallback(callback))
	text, err := cfg.DescribeImage(context.Background(), estimatorImageFixture(t), "What is visible?")
	require.NoError(t, err)
	require.Equal(t, "Visible fact: the dialog is open.", text)
	// prepareImages uses the same grid28 profile for 1024x512.
	require.EqualValues(t, 705, visualTokens)
	require.Equal(t, int64(705), aimedia.EstimateImageTokens(1024, 512, string(aimedia.EstimatorGrid28)))
	require.NotNil(t, readEvent)
	require.Equal(t, "grid28", readEvent.GetContentJSONPath("$.image_token_estimator"))
	require.Equal(t, "profile", readEvent.GetContentJSONPath("$.estimator_source"))
	require.Equal(t, "zhipu", readEvent.GetContentJSONPath("$.estimator_vendor"))
}

func useTieringWithoutVision(t *testing.T) {
	t.Helper()
	yakit.GuardConfigurationForTest(t)
	original := consts.GetTieredAIConfig()
	t.Cleanup(func() {
		consts.SetTieredAIConfig(original)
		aiconfig.ResetConfigLoaded()
		aiconfig.ResetAIGlobalConfigGetter()
		aiconfig.ResetNetworkConfigGetter()
	})
	aiconfig.ResetConfigLoaded()
	aiconfig.SetAIGlobalConfigGetter(func() (*ypb.AIGlobalConfig, error) {
		return &ypb.AIGlobalConfig{VisionModels: []*ypb.AIModelConfig{{
			ModelName: "seed-vision",
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai"},
		}}}, nil
	})
	aiconfig.EnsureConfigLoaded()
	// Keep tiering enabled while removing the vision tier, exercising the
	// ErrNoConfigAvailable boundary without reloading defaults.
	consts.SetTieredAIConfig(&consts.TieredAIConfig{Enabled: true, IntelligentConfigs: []*ypb.AIModelConfig{{
		ModelName: "main-model",
		Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai"},
	}}})
}

func TestDescribeImageFallsBackWhenVisionTierHasNoConfig(t *testing.T) {
	useTieringWithoutVision(t)
	var visualTokens int64
	calls := 0
	var readEvent *schema.AiOutputEvent
	callback := func(c AICallerConfigIf, req *AIRequest) (*AIResponse, error) {
		calls++
		require.NotNil(t, req.imageBudget)
		visualTokens = req.imageBudget.NonTextTokens
		resp := NewAIResponse(c)
		resp.EmitOutputStream(strings.NewReader("Custom vision callback observed the image."))
		resp.Close()
		return resp, nil
	}
	cfg := NewConfig(context.Background(), WithDisableAutoSkills(true), WithDisableCreateDBRuntime(true),
		WithWorkdir(t.TempDir()),
		WithEventHandler(func(event *schema.AiOutputEvent) {
			if event.NodeId == "image_context" && bytes.Contains(event.Content, []byte(`"state":"read"`)) {
				readEvent = event
			}
		}),
		WithQualityPriorityAICallback(callback), WithVisionPriorityAICallback(callback))
	_, err := cfg.ResolveVisionModel()
	require.ErrorIs(t, err, aiconfig.ErrNoConfigAvailable)

	text, err := cfg.DescribeImage(context.Background(), estimatorImageFixture(t), "What is visible?")
	require.NoError(t, err)
	require.Equal(t, "Custom vision callback observed the image.", text)
	require.Equal(t, 1, calls)
	// Missing tier configuration falls back to conservative for 1024x512.
	require.EqualValues(t, 2304, visualTokens)
	require.NotNil(t, readEvent)
	require.Equal(t, "conservative", readEvent.GetContentJSONPath("$.image_token_estimator"))
	require.Equal(t, "default", readEvent.GetContentJSONPath("$.estimator_source"))
	require.Empty(t, readEvent.GetContentJSONPath("$.estimator_vendor"))
}
