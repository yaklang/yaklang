package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils/lowhttp/poc"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestExportsReasoningEffortOption(t *testing.T) {
	option, ok := Exports["reasoningEffort"]
	require.True(t, ok)
	require.IsType(t, (func(string) aispec.AIConfigOption)(nil), option)
}

func TestExportsAICacheSessionKeepsLegacyNameAndDirectory(t *testing.T) {
	sessionDir, ok := Exports["aicacheSession"].(func() string)
	require.True(t, ok)
	require.Equal(t, "aicache", filepath.Base(filepath.Dir(sessionDir())))
}

func TestModelInfoCallbacksIncludeThinkingLevelAndKeepLegacyCompatibility(t *testing.T) {
	const provider = "test-resolved-model-info"
	aispec.Register(provider, func() aispec.AIClient { return &TestGateway{} })

	var gotProvider, gotModel, gotThinking string
	var confirmedProvider, confirmedModel string
	_, err := Chat("hello",
		aispec.WithType(provider),
		aispec.WithModel("resolved-model"),
		aispec.WithThinkingLevel("none"),
		aispec.WithModelInfoCallback(func(provider, model, thinkingLevel string) {
			gotProvider, gotModel, gotThinking = provider, model, thinkingLevel
		}),
		aispec.WithModelInfoConfirmCallback(func(provider, model string) {
			confirmedProvider, confirmedModel = provider, model
		}),
	)
	require.NoError(t, err)
	require.Equal(t, provider, gotProvider)
	require.Equal(t, "resolved-model", gotModel)
	require.Equal(t, "none", gotThinking)
	require.Equal(t, provider, confirmedProvider)
	require.Equal(t, "resolved-model", confirmedModel)
}

func TestAutoUpdateAiList(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	const provider = "test-legacy-priority"
	aispec.Register(provider, func() aispec.AIClient { return &TestGateway{} })
	t.Cleanup(func() { aispec.Unregister(provider) })
	yakit.ConfigureNetWork(&ypb.GlobalNetworkConfig{
		AiApiPriority: []string{"obsolete-ai", provider, "obsolete-ai-2", "chatglm"},
	})
	consts.SetTieredAIConfig(nil)

	var selected string
	_, err := Chat("hello", aispec.WithStreamAndConfigHandler(func(_ io.Reader, cfg *aispec.AIConfig) {
		selected = cfg.Type
	}))
	require.NoError(t, err)
	require.Equal(t, provider, selected)

	want := []string{provider, "chatglm"}
	for _, name := range aispec.RegisteredAIGateways() {
		if name != provider && name != "chatglm" {
			want = append(want, name)
		}
	}
	config := yakit.GetNetworkConfig()
	require.NotNil(t, config)
	require.Equal(t, want, config.AiApiPriority)
}

type TestGateway struct {
	config *aispec.AIConfig
}

func (t *TestGateway) GetConfig() *aispec.AIConfig {
	return t.config
}

func (t *TestGateway) GetModelList() ([]*aispec.ModelMeta, error) {
	return nil, nil
}

func (t *TestGateway) SupportedStructuredStream() bool {
	return false
}

func (t *TestGateway) StructuredStream(s string, function ...any) (chan *aispec.StructuredData, error) {
	ch := make(chan *aispec.StructuredData)
	defer close(ch)
	return ch, nil
}

func (t *TestGateway) Chat(s string, function ...any) (string, error) {
	data, err := json.Marshal(map[string]string{"provider": t.config.Type, "model": t.config.Model})
	if err != nil {
		return "", err
	}
	if t.config.ToolCallCallback != nil {
		t.config.ToolCallCallback([]*aispec.ToolCall{{ID: "call_output", Function: aispec.FuncReturn{Name: "object", Arguments: string(data)}}})
		t.config.ToolCallArgumentsStreamHandler(bytes.NewReader(data))
		t.config.FinishReasonCallback("tool_calls", nil)
		return "", nil
	}
	if t.config.StreamHandler != nil {
		t.config.StreamHandler(bytes.NewReader(data))
	}
	return string(data), nil
}

func (t *TestGateway) ChatStream(s string) (io.Reader, error) {
	return nil, nil
}

func (t *TestGateway) ExtractData(data string, desc string, fields map[string]any) (map[string]any, error) {
	return map[string]any{
		"provider": t.config.Type,
		"model":    t.config.Model,
	}, nil
}

func (t *TestGateway) LoadOption(opt ...aispec.AIConfigOption) {
	t.config = aispec.NewDefaultAIConfig(opt...)
}

func (t *TestGateway) BuildHTTPOptions() ([]poc.PocConfigOption, error) {
	return nil, nil
}

func (t *TestGateway) CheckValid() error {
	return nil
}

var _ aispec.AIClient = &TestGateway{}

type fallbackControlGateway struct {
	config  *aispec.AIConfig
	valid   bool
	chatErr error
	onChat  func()
}

func (t *fallbackControlGateway) GetConfig() *aispec.AIConfig {
	return t.config
}

func (t *fallbackControlGateway) GetModelList() ([]*aispec.ModelMeta, error) {
	return nil, nil
}

func (t *fallbackControlGateway) SupportedStructuredStream() bool {
	return false
}

func (t *fallbackControlGateway) StructuredStream(string, ...any) (chan *aispec.StructuredData, error) {
	return nil, errors.New("unsupported")
}

func (t *fallbackControlGateway) Chat(string, ...any) (string, error) {
	if t.onChat != nil {
		t.onChat()
	}
	return "ok", t.chatErr
}

func (t *fallbackControlGateway) ChatStream(string) (io.Reader, error) {
	return nil, nil
}

func (t *fallbackControlGateway) ExtractData(string, string, map[string]any) (map[string]any, error) {
	return nil, errors.New("unsupported")
}

func (t *fallbackControlGateway) LoadOption(opt ...aispec.AIConfigOption) {
	t.config = aispec.NewDefaultAIConfig(opt...)
}

func (t *fallbackControlGateway) BuildHTTPOptions() ([]poc.PocConfigOption, error) {
	return nil, nil
}

func (t *fallbackControlGateway) CheckValid() error {
	if t.valid {
		return nil
	}
	return errors.New("invalid")
}

var _ aispec.AIClient = &fallbackControlGateway{}

func TestChat_DisableProviderFallback(t *testing.T) {
	yakit.GuardConfigurationForTest(t)

	const badProvider = "test-disable-fallback-bad"
	const goodProvider = "test-disable-fallback-good"

	var badCalls int
	var goodCalls int

	aispec.Register(badProvider, func() aispec.AIClient {
		return &fallbackControlGateway{
			valid:   true,
			chatErr: errors.New("bad provider failed"),
			onChat: func() {
				badCalls++
			},
		}
	})
	aispec.Register(goodProvider, func() aispec.AIClient {
		return &fallbackControlGateway{
			valid: true,
			onChat: func() {
				goodCalls++
			},
		}
	})

	t.Cleanup(func() {
		aispec.Unregister(badProvider)
		aispec.Unregister(goodProvider)
	})
	yakit.ConfigureNetWork(&ypb.GlobalNetworkConfig{AiApiPriority: []string{goodProvider, badProvider}})

	_, err := Chat("hello",
		aispec.WithType(badProvider),
		aispec.WithDisableProviderFallback(true),
	)
	assert.ErrorContains(t, err, "bad provider failed")
	assert.Equal(t, 1, badCalls)
	assert.Equal(t, 0, goodCalls)
}

func TestChat_CallerCredentialsStayWithNamedProvider(t *testing.T) {
	yakit.GuardConfigurationForTest(t)

	const namedProvider = "test-caller-key-named"
	const otherProvider = "test-caller-key-other"

	var namedCalls, otherCalls int
	aispec.Register(namedProvider, func() aispec.AIClient {
		return &fallbackControlGateway{
			valid:   true,
			chatErr: errors.New("named provider failed"),
			onChat:  func() { namedCalls++ },
		}
	})
	aispec.Register(otherProvider, func() aispec.AIClient {
		return &fallbackControlGateway{
			valid:  true,
			onChat: func() { otherCalls++ },
		}
	})
	t.Cleanup(func() {
		aispec.Unregister(namedProvider)
		aispec.Unregister(otherProvider)
	})
	yakit.ConfigureNetWork(&ypb.GlobalNetworkConfig{AiApiPriority: []string{otherProvider, namedProvider}})

	for name, option := range map[string]aispec.AIConfigOption{
		"api key":  aispec.WithAPIKey("caller-key"),
		"header":   aispec.WithExtraHeader(map[string]string{"Authorization": "Bearer caller-key"}),
		"base url": aispec.WithBaseURL("https://named.example.test/v1"),
		"endpoint": aispec.WithEndpoint("https://named.example.test/v1/chat/completions"),
		"domain":   aispec.WithDomain("named.example.test"),
	} {
		t.Run(name, func(t *testing.T) {
			consts.SetTieredAIConfig(nil)
			namedCalls, otherCalls = 0, 0
			_, err := Chat("hello", aispec.WithType(namedProvider), option)
			require.ErrorContains(t, err, "named provider failed")
			require.Equal(t, 1, namedCalls)
			require.Equal(t, 0, otherCalls)
		})
	}

	t.Run("saved key keeps the fallback", func(t *testing.T) {
		consts.SetTieredAIConfig(&consts.TieredAIConfig{
			IntelligentConfigs: []*ypb.AIModelConfig{{
				Provider: &ypb.ThirdPartyApplicationConfig{Type: namedProvider, APIKey: "saved-key"},
			}},
		})
		namedCalls, otherCalls = 0, 0
		result, err := Chat("hello", aispec.WithType(namedProvider), aispec.WithModel("test-model"))
		require.NoError(t, err)
		require.Equal(t, "ok", result)
		require.Positive(t, namedCalls)
		require.Equal(t, 1, otherCalls)
	})

	t.Run("unregistered type does not hand the key to others", func(t *testing.T) {
		consts.SetTieredAIConfig(nil)
		otherCalls = 0
		_, err := Chat("hello", aispec.WithType("test-caller-key-missing"), aispec.WithAPIKey("caller-key"))
		require.ErrorContains(t, err, "unsupported ai type")
		require.Equal(t, 0, otherCalls)
	})
}

func TestChatPreferredTierOverridesGlobalPolicy(t *testing.T) {
	original := consts.GetTieredAIConfig()
	defer consts.SetTieredAIConfig(original)

	aispec.Register("test-intelligent", func() aispec.AIClient { return &TestGateway{} })
	aispec.Register("test-lightweight", func() aispec.AIClient { return &TestGateway{} })
	aispec.Register("test-vision", func() aispec.AIClient { return &TestGateway{} })

	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled:       true,
		RoutingPolicy: consts.PolicyCost,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "test-intelligent", APIKey: "intelligent-key"},
			ModelName: "intelligent-model",
		}},
		LightweightConfigs: []*ypb.AIModelConfig{{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "test-lightweight", APIKey: "lightweight-key"},
			ModelName: "lightweight-model",
		}},
		VisionConfigs: []*ypb.AIModelConfig{{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "test-vision", APIKey: "vision-key"},
			ModelName: "vision-model",
		}},
	})

	t.Run("quality priority", func(t *testing.T) {
		var provider, model string
		_, err := Chat("hello",
			aispec.WithQualityPriority(),
			aispec.WithModelInfoCallback(func(p, m string) {
				provider = p
				model = m
			}),
		)
		assert.NoError(t, err)
		assert.Equal(t, "test-intelligent", provider)
		assert.Equal(t, "intelligent-model", model)
	})

	t.Run("speed priority", func(t *testing.T) {
		var provider, model string
		_, err := Chat("hello",
			aispec.WithSpeedPriority(),
			aispec.WithModelInfoCallback(func(p, m string) {
				provider = p
				model = m
			}),
		)
		assert.NoError(t, err)
		assert.Equal(t, "test-lightweight", provider)
		assert.Equal(t, "lightweight-model", model)
	})

	t.Run("vision priority", func(t *testing.T) {
		var provider, model string
		_, err := Chat("hello",
			aispec.WithVisionPriority(),
			aispec.WithModelInfoCallback(func(p, m string) {
				provider = p
				model = m
			}),
		)
		assert.NoError(t, err)
		assert.Equal(t, "test-vision", provider)
		assert.Equal(t, "vision-model", model)
	})

	t.Run("image input auto prefers vision", func(t *testing.T) {
		var provider, model string
		_, err := Chat("hello",
			aispec.WithImageRaw([]byte{
				0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
				0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
				0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
				0x08, 0x04, 0x00, 0x00, 0x00, 0xb5, 0x1c, 0x0c,
				0x02, 0x00, 0x00, 0x00, 0x0b, 0x49, 0x44, 0x41,
				0x54, 0x78, 0xda, 0x63, 0xfc, 0xff, 0x1f, 0x00,
				0x03, 0x03, 0x02, 0x00, 0xef, 0xbf, 0xc7, 0x35,
				0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44,
				0xae, 0x42, 0x60, 0x82,
			}),
			aispec.WithModelInfoCallback(func(p, m string) {
				provider = p
				model = m
			}),
		)
		assert.NoError(t, err)
		assert.Equal(t, "test-vision", provider)
		assert.Equal(t, "vision-model", model)
	})
}

func TestChat_DefaultsToAIGlobalConfigWhenNoTypeSpecified(t *testing.T) {
	original := consts.GetTieredAIConfig()
	defer consts.SetTieredAIConfig(original)

	const provider = "test-global-default"
	aispec.Register(provider, func() aispec.AIClient { return &TestGateway{} })

	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled: false,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: provider, APIKey: "global-key"},
			ModelName: "global-model",
		}},
	})

	var gotProvider, gotModel string
	_, err := Chat("hello",
		aispec.WithModelInfoCallback(func(p, m string) {
			gotProvider = p
			gotModel = m
		}),
		aispec.WithStreamAndConfigHandler(func(reader io.Reader, cfg *aispec.AIConfig) {
			assert.Equal(t, provider, cfg.Type)
			assert.Equal(t, "global-model", cfg.Model)
			assert.Equal(t, "global-key", cfg.APIKey)
		}),
	)
	assert.NoError(t, err)
	assert.Equal(t, provider, gotProvider)
	assert.Equal(t, "global-model", gotModel)
}

func TestFunctionCallSupportsPreferredTier(t *testing.T) {
	original := consts.GetTieredAIConfig()
	defer consts.SetTieredAIConfig(original)

	aispec.Register("test-intelligent-fc", func() aispec.AIClient { return &TestGateway{} })
	aispec.Register("test-lightweight-fc", func() aispec.AIClient { return &TestGateway{} })
	aispec.Register("test-vision-fc", func() aispec.AIClient { return &TestGateway{} })
	aispec.Register("test-explicit-fc", func() aispec.AIClient { return &TestGateway{} })

	consts.SetTieredAIConfig(&consts.TieredAIConfig{
		Enabled:       true,
		RoutingPolicy: consts.PolicyPerformance,
		IntelligentConfigs: []*ypb.AIModelConfig{{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "test-intelligent-fc", APIKey: "intelligent-key"},
			ModelName: "intelligent-model",
		}},
		LightweightConfigs: []*ypb.AIModelConfig{{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "test-lightweight-fc", APIKey: "lightweight-key"},
			ModelName: "lightweight-model",
		}},
		VisionConfigs: []*ypb.AIModelConfig{{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "test-vision-fc", APIKey: "vision-key"},
			ModelName: "vision-model",
		}},
	})

	funcs := map[string]any{"provider": "返回实际 provider", "model": "返回实际 model"}

	t.Run("quality priority", func(t *testing.T) {
		result, err := FunctionCall("hello", funcs, aispec.WithQualityPriority())
		assert.NoError(t, err)
		assert.Equal(t, "test-intelligent-fc", result["provider"])
		assert.Equal(t, "intelligent-model", result["model"])
	})

	t.Run("speed priority", func(t *testing.T) {
		result, err := FunctionCall("hello", funcs, aispec.WithSpeedPriority())
		assert.NoError(t, err)
		assert.Equal(t, "test-lightweight-fc", result["provider"])
		assert.Equal(t, "lightweight-model", result["model"])
	})

	t.Run("vision convenience", func(t *testing.T) {
		result, err := VisionFunctionCall("hello", funcs)
		assert.NoError(t, err)
		assert.Equal(t, "test-vision-fc", result["provider"])
		assert.Equal(t, "vision-model", result["model"])
	})

	t.Run("image input auto prefers vision", func(t *testing.T) {
		result, err := FunctionCall("hello", funcs,
			aispec.WithImageRaw([]byte{
				0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
				0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
				0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
				0x08, 0x04, 0x00, 0x00, 0x00, 0xb5, 0x1c, 0x0c,
				0x02, 0x00, 0x00, 0x00, 0x0b, 0x49, 0x44, 0x41,
				0x54, 0x78, 0xda, 0x63, 0xfc, 0xff, 0x1f, 0x00,
				0x03, 0x03, 0x02, 0x00, 0xef, 0xbf, 0xc7, 0x35,
				0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44,
				0xae, 0x42, 0x60, 0x82,
			}),
		)
		assert.NoError(t, err)
		assert.Equal(t, "test-vision-fc", result["provider"])
		assert.Equal(t, "vision-model", result["model"])
	})

	t.Run("explicit type wins", func(t *testing.T) {
		result, err := FunctionCall("hello", funcs,
			aispec.WithType("test-explicit-fc"),
			aispec.WithQualityPriority(),
		)
		assert.NoError(t, err)
		assert.Equal(t, "test-explicit-fc", result["provider"])
	})
}

func TestExportsExposeTierHelpers(t *testing.T) {
	assert.Contains(t, Exports, "IntelligentChat")
	assert.Contains(t, Exports, "LightweightChat")
	assert.Contains(t, Exports, "VisionChat")
	assert.Contains(t, Exports, "IntelligentFunctionCall")
	assert.Contains(t, Exports, "LightweightFunctionCall")
	assert.Contains(t, Exports, "VisionFunctionCall")
	assert.Contains(t, Exports, "preferredTier")
	assert.Contains(t, Exports, "speedPriority")
	assert.Contains(t, Exports, "qualityPriority")
	assert.Contains(t, Exports, "visionPriority")
	assert.Contains(t, Exports, "imageAI")
}
