package yakit

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/configtest"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

func setupAIGlobalConfigTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	cached, tiered := GetCachedAIGlobalConfig(), consts.GetTieredAIConfig()
	configtest.RequirePublicRuntime(t, cached, tiered)
	t.Cleanup(func() {
		setCachedAIGlobalConfig(cached)
		consts.SetTieredAIConfig(tiered)
	})
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.GeneralStorage{}).Error)
	configtest.RequirePristine(t, db, nil)
	return db
}

func TestSetAndGetAIGlobalConfig(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	defer db.Close()

	cfg := &ypb.AIGlobalConfig{
		Enabled:                       true,
		RoutingPolicy:                 "performance",
		DisableFallback:               true,
		DefaultModelId:                "default-model",
		GlobalWeight:                  0.75,
		AIPresetPrompt:                "prefer concise answers",
		DisableBuiltinSyntaxFlowRules: true,
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName: "gpt-4o",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:   "openai",
					APIKey: "key-1",
					Domain: "api.openai.com",
					ExtraParams: []*ypb.KVPair{
						{Key: "region", Value: "us"},
					},
				},
				ExtraParams: []*ypb.KVPair{{Key: "temperature", Value: "0.1"}},
			},
		},
		LightweightModels: []*ypb.AIModelConfig{
			{
				ModelName: "gpt-4o-mini",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:   "openai",
					APIKey: "key-2",
					Domain: "api.openai.com",
				},
			},
		},
	}

	saved, err := SetAIGlobalConfig(db, cfg)
	require.NoError(t, err)
	require.NotNil(t, saved)

	loaded, err := GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.NotNil(t, loaded)
	assert.True(t, loaded.Enabled)
	assert.Equal(t, "performance", loaded.RoutingPolicy)
	assert.True(t, loaded.DisableFallback)
	assert.Equal(t, "default-model", loaded.DefaultModelId)
	assert.Equal(t, 0.75, loaded.GlobalWeight)
	assert.Equal(t, "prefer concise answers", loaded.GetAIPresetPrompt())
	assert.True(t, loaded.GetDisableBuiltinSyntaxFlowRules())

	require.Len(t, loaded.IntelligentModels, 1)
	assert.NotNil(t, loaded.IntelligentModels[0].Provider)
	assert.Equal(t, "openai", loaded.IntelligentModels[0].Provider.Type)

	providers, err := ListAIProviders(db)
	require.NoError(t, err)
	assert.Len(t, providers, 2)
}

func TestGetAIGlobalConfig_MigratesLegacyBaseURL(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	defer db.Close()

	cfg := &ypb.AIGlobalConfig{
		Enabled:       true,
		RoutingPolicy: "balance",
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName: "gpt-4o",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:    "openai",
					APIKey:  "key-1",
					Domain:  "api.openai.com",
					NoHttps: true,
				},
			},
		},
	}
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	require.NoError(t, SetKey(db, consts.AI_GLOBAL_CONFIG_KEY, string(raw)))

	loaded, err := GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Len(t, loaded.GetIntelligentModels(), 1)
	require.NotNil(t, loaded.GetIntelligentModels()[0].GetProvider())
	assert.Equal(t, "http://api.openai.com/v1", loaded.GetIntelligentModels()[0].GetProvider().GetBaseURL())

	persisted, err := GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Len(t, persisted.GetIntelligentModels(), 1)
	assert.Equal(t, "http://api.openai.com/v1", persisted.GetIntelligentModels()[0].GetProvider().GetBaseURL())
}

func TestSetAIGlobalConfig_UpdateProxyNoHttpsDomain(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	defer db.Close()

	first := &ypb.AIGlobalConfig{
		Enabled:       true,
		RoutingPolicy: "balance",
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName: "model-a",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:    "openai",
					APIKey:  "key-a",
					Domain:  "api.openai.com",
					Proxy:   "http://127.0.0.1:8080",
					NoHttps: false,
				},
			},
		},
	}
	_, err := SetAIGlobalConfig(db, first)
	require.NoError(t, err)

	loaded, err := GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Len(t, loaded.IntelligentModels, 1)
	provider := loaded.IntelligentModels[0].GetProvider()
	require.NotNil(t, provider)
	assert.Equal(t, "api.openai.com", provider.GetDomain())
	assert.Equal(t, "http://127.0.0.1:8080", provider.GetProxy())
	assert.False(t, provider.GetNoHttps())

	updated := &ypb.AIGlobalConfig{
		Enabled:       true,
		RoutingPolicy: "balance",
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName: "model-a",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:    "openai",
					APIKey:  "key-a",
					Domain:  "api.openai.com.cn",
					Proxy:   "http://127.0.0.1:9090",
					NoHttps: true,
				},
			},
		},
	}
	_, err = SetAIGlobalConfig(db, updated)
	require.NoError(t, err)

	loaded, err = GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Len(t, loaded.IntelligentModels, 1)
	provider = loaded.IntelligentModels[0].GetProvider()
	require.NotNil(t, provider)
	assert.Equal(t, "api.openai.com.cn", provider.GetDomain())
	assert.Equal(t, "http://127.0.0.1:9090", provider.GetProxy())
	assert.True(t, provider.GetNoHttps())
}

func TestSetAIGlobalConfig_MultipleProvidersOrderAndUpdate(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	defer db.Close()

	first := &ypb.AIGlobalConfig{
		Enabled:       true,
		RoutingPolicy: "balance",
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName: "model-a",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:    "openai",
					APIKey:  "key-a",
					Domain:  "api.openai.com",
					Proxy:   "http://127.0.0.1:8080",
					NoHttps: false,
				},
			},
			{
				ModelName: "model-b",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:    "azure",
					APIKey:  "key-b",
					Domain:  "azure.example.com",
					Proxy:   "socks5://127.0.0.1:1080",
					NoHttps: true,
				},
			},
		},
		LightweightModels: []*ypb.AIModelConfig{
			{
				ModelName: "model-c",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:    "openai",
					APIKey:  "key-c",
					Domain:  "api.openai.com",
					Proxy:   "http://127.0.0.1:8081",
					NoHttps: false,
				},
			},
		},
	}
	_, err := SetAIGlobalConfig(db, first)
	require.NoError(t, err)

	loaded, err := GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Len(t, loaded.IntelligentModels, 2)
	assert.Equal(t, "model-a", loaded.IntelligentModels[0].GetModelName())
	assert.Equal(t, "openai", loaded.IntelligentModels[0].GetProvider().GetType())
	assert.Equal(t, "api.openai.com", loaded.IntelligentModels[0].GetProvider().GetDomain())
	assert.Equal(t, "http://127.0.0.1:8080", loaded.IntelligentModels[0].GetProvider().GetProxy())
	assert.False(t, loaded.IntelligentModels[0].GetProvider().GetNoHttps())
	assert.Equal(t, "model-b", loaded.IntelligentModels[1].GetModelName())
	assert.Equal(t, "azure", loaded.IntelligentModels[1].GetProvider().GetType())
	assert.Equal(t, "azure.example.com", loaded.IntelligentModels[1].GetProvider().GetDomain())
	assert.Equal(t, "socks5://127.0.0.1:1080", loaded.IntelligentModels[1].GetProvider().GetProxy())
	assert.True(t, loaded.IntelligentModels[1].GetProvider().GetNoHttps())

	updated := &ypb.AIGlobalConfig{
		Enabled:       true,
		RoutingPolicy: "balance",
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName: "model-a",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:    "openai",
					APIKey:  "key-a-updated",
					Domain:  "api.openai.com.cn",
					Proxy:   "http://127.0.0.1:9090",
					NoHttps: true,
				},
			},
			{
				ModelName: "model-b",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:    "azure",
					APIKey:  "key-b-updated",
					Domain:  "azure2.example.com",
					Proxy:   "http://127.0.0.1:9091",
					NoHttps: false,
				},
			},
		},
		LightweightModels: []*ypb.AIModelConfig{
			{
				ModelName: "model-c",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:    "openai",
					APIKey:  "key-c-updated",
					Domain:  "api.openai.com",
					Proxy:   "http://127.0.0.1:9092",
					NoHttps: true,
				},
			},
		},
	}
	_, err = SetAIGlobalConfig(db, updated)
	require.NoError(t, err)

	loaded, err = GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Len(t, loaded.IntelligentModels, 2)
	assert.Equal(t, "model-a", loaded.IntelligentModels[0].GetModelName())
	assert.Equal(t, "key-a-updated", loaded.IntelligentModels[0].GetProvider().GetAPIKey())
	assert.Equal(t, "api.openai.com.cn", loaded.IntelligentModels[0].GetProvider().GetDomain())
	assert.Equal(t, "http://127.0.0.1:9090", loaded.IntelligentModels[0].GetProvider().GetProxy())
	assert.True(t, loaded.IntelligentModels[0].GetProvider().GetNoHttps())
	assert.Equal(t, "model-b", loaded.IntelligentModels[1].GetModelName())
	assert.Equal(t, "key-b-updated", loaded.IntelligentModels[1].GetProvider().GetAPIKey())
	assert.Equal(t, "azure2.example.com", loaded.IntelligentModels[1].GetProvider().GetDomain())
	assert.Equal(t, "http://127.0.0.1:9091", loaded.IntelligentModels[1].GetProvider().GetProxy())
	assert.False(t, loaded.IntelligentModels[1].GetProvider().GetNoHttps())
	assert.Equal(t, "key-c-updated", loaded.LightweightModels[0].GetProvider().GetAPIKey())
	assert.Equal(t, "api.openai.com", loaded.LightweightModels[0].GetProvider().GetDomain())
	assert.Equal(t, "http://127.0.0.1:9092", loaded.LightweightModels[0].GetProvider().GetProxy())
	assert.True(t, loaded.LightweightModels[0].GetProvider().GetNoHttps())
}

func TestApplyAIGlobalConfig(t *testing.T) {
	original := consts.GetTieredAIConfig()
	originalGlobalConfig := GetCachedAIGlobalConfig()
	t.Cleanup(func() {
		consts.SetTieredAIConfig(original)
		SetCachedAIGlobalConfigForTest(originalGlobalConfig)
	})

	db := setupAIGlobalConfigTestDB(t)
	defer db.Close()

	cfg := &ypb.AIGlobalConfig{
		Enabled:         true,
		RoutingPolicy:   "cost",
		DisableFallback: true,
		DefaultModelId:  "default-model",
		GlobalWeight:    0.42,
		AIPresetPrompt:  "always cite code paths",
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName: "gpt-4o",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:    "openai",
					APIKey:  "key-1",
					Domain:  "api.openai.com",
					Proxy:   "http://127.0.0.1:8080",
					NoHttps: true,
				},
			},
		},
		LightweightModels: []*ypb.AIModelConfig{
			{
				ModelName: "gpt-4o-mini",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:    "openai",
					APIKey:  "key-2",
					Domain:  "api.openai.com",
					Proxy:   "http://127.0.0.1:8081",
					NoHttps: false,
				},
			},
		},
	}

	_, err := SetAIGlobalConfig(db, cfg)
	require.NoError(t, err)
	require.NoError(t, ApplyAIGlobalConfig(db, cfg))

	applied := consts.GetTieredAIConfig()
	require.NotNil(t, applied)
	assert.True(t, applied.Enabled)
	assert.True(t, applied.DisableFallback)
	assert.Equal(t, consts.PolicyCost, applied.RoutingPolicy)
	assert.Equal(t, "default-model", applied.DefaultModelID)
	assert.Equal(t, 0.42, applied.GlobalWeight)
	assert.Len(t, applied.IntelligentConfigs, 1)
	assert.Len(t, applied.LightweightConfigs, 1)
	cached := GetCachedAIGlobalConfig()
	require.NotNil(t, cached)
	assert.Equal(t, "always cite code paths", cached.GetAIPresetPrompt())
	assert.Equal(t, "gpt-4o", lookupExtraParam(applied.IntelligentConfigs[0], "model"))
	assert.Equal(t, "gpt-4o-mini", lookupExtraParam(applied.LightweightConfigs[0], "model"))
	require.NotNil(t, applied.IntelligentConfigs[0].GetProvider())
	assert.Equal(t, "api.openai.com", applied.IntelligentConfigs[0].GetProvider().GetDomain())
	assert.Equal(t, "http://127.0.0.1:8080", applied.IntelligentConfigs[0].GetProvider().GetProxy())
	assert.True(t, applied.IntelligentConfigs[0].GetProvider().GetNoHttps())
	require.NotNil(t, applied.LightweightConfigs[0].GetProvider())
	assert.Equal(t, "api.openai.com", applied.LightweightConfigs[0].GetProvider().GetDomain())
	assert.Equal(t, "http://127.0.0.1:8081", applied.LightweightConfigs[0].GetProvider().GetProxy())
	assert.False(t, applied.LightweightConfigs[0].GetProvider().GetNoHttps())
}

func TestSetAIGlobalConfigRequiresProvider(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	defer db.Close()

	cfg := &ypb.AIGlobalConfig{
		Enabled:       true,
		RoutingPolicy: "balance",
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName: "missing-provider",
			},
		},
	}

	_, err := SetAIGlobalConfig(db, cfg)
	assert.Error(t, err)
}

func TestGetAIGlobalConfig_RecoversDeprecatedProviders(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.GeneralStorage{}, &schema.AIThirdPartyConfig{}).Error)
	configtest.RequirePristine(t, db, nil)

	legacy := &schema.AIThirdPartyConfig{
		Type:   "openai",
		APIKey: "legacy-key",
		Domain: "api.openai.com",
	}
	require.NoError(t, db.Create(legacy).Error)

	cfg := &ypb.AIGlobalConfig{
		Enabled:       true,
		RoutingPolicy: "balance",
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName:  "legacy-model",
				ProviderId: int64(legacy.ID),
			},
		},
	}
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	require.NoError(t, SetKey(db, consts.AI_GLOBAL_CONFIG_KEY, string(raw)))

	loaded, err := GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.NotNil(t, loaded)
	require.Len(t, loaded.IntelligentModels, 1)
	require.NotNil(t, loaded.IntelligentModels[0].Provider)
	assert.Equal(t, "openai", loaded.IntelligentModels[0].Provider.Type)
	assert.Equal(t, "legacy-key", loaded.IntelligentModels[0].Provider.APIKey)

	require.NoError(t, db.Unscoped().Delete(&schema.AIThirdPartyConfig{}, legacy.ID).Error)

	loaded, err = GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Len(t, loaded.IntelligentModels, 1)
	require.NotNil(t, loaded.IntelligentModels[0].Provider)
	assert.Equal(t, "openai", loaded.IntelligentModels[0].Provider.Type)
	assert.Equal(t, "legacy-key", loaded.IntelligentModels[0].Provider.APIKey)
}

func TestGetAIGlobalConfig_RecoversOnlyWhenProviderInfoMissing(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.GeneralStorage{}, &schema.AIThirdPartyConfig{}).Error)
	configtest.RequirePristine(t, db, nil)

	legacy := &schema.AIThirdPartyConfig{
		Type:   "openai",
		APIKey: "legacy-key",
		Domain: "api.openai.com",
	}
	require.NoError(t, db.Create(legacy).Error)

	cfg := &ypb.AIGlobalConfig{
		Enabled:       true,
		RoutingPolicy: "balance",
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName: "has-provider",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:   "azure",
					APIKey: "new-key",
					Domain: "azure.example.com",
				},
				ProviderId: int64(legacy.ID),
			},
			{
				ModelName:  "legacy-model",
				ProviderId: int64(legacy.ID),
			},
		},
	}
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	require.NoError(t, SetKey(db, consts.AI_GLOBAL_CONFIG_KEY, string(raw)))

	loaded, err := GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Len(t, loaded.IntelligentModels, 2)
	assert.NotNil(t, loaded.IntelligentModels[0].Provider)
	assert.Equal(t, "azure", loaded.IntelligentModels[0].Provider.Type)
	assert.NotNil(t, loaded.IntelligentModels[1].Provider)
	assert.Equal(t, "openai", loaded.IntelligentModels[1].Provider.Type)
	assert.Equal(t, "legacy-key", loaded.IntelligentModels[1].Provider.APIKey)
}

func lookupExtraParam(cfg *ypb.AIModelConfig, key string) string {
	if cfg == nil {
		return ""
	}
	if key == modelExtraParamKey && cfg.GetModelName() != "" {
		return cfg.GetModelName()
	}
	for _, kv := range cfg.GetExtraParams() {
		if kv.GetKey() == key {
			return kv.GetValue()
		}
	}
	for _, kv := range cfg.GetProvider().GetExtraParams() {
		if kv.GetKey() == key {
			return kv.GetValue()
		}
	}
	return ""
}

func TestCloneAIModelConfigs_ProbedExtendedEfforts(t *testing.T) {
	models := []*ypb.AIModelConfig{
		{
			ModelName:             "o3-mini",
			ProbedExtendedEfforts: []string{"xhigh", "max"},
			EffortProbed:          true,
		},
		{
			ModelName:             "gpt-4o",
			ProbedExtendedEfforts: nil,
			EffortProbed:          true, // probed but not supported
		},
		{
			ModelName:    "gpt-4o-mini",
			EffortProbed: false, // never probed
		},
	}

	cloned := cloneAIModelConfigs(models)
	require.Len(t, cloned, 3)

	// Model 0: xhigh + max supported
	assert.Equal(t, []string{"xhigh", "max"}, cloned[0].GetProbedExtendedEfforts())
	assert.True(t, cloned[0].GetEffortProbed())

	// Model 1: probed but empty (not supported)
	assert.Empty(t, cloned[1].GetProbedExtendedEfforts())
	assert.True(t, cloned[1].GetEffortProbed())

	// Model 2: never probed
	assert.False(t, cloned[2].GetEffortProbed())
}

func TestApplyAIGlobalConfig_ProbedExtendedEfforts(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	defer db.Close()

	cfg := &ypb.AIGlobalConfig{
		Enabled:       true,
		RoutingPolicy: "auto",
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName:             "o3-mini",
				ProbedExtendedEfforts: []string{"xhigh", "max"},
				EffortProbed:          true,
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:   "openai",
					APIKey: "key-1",
					Domain: "api.openai.com",
				},
			},
		},
	}

	err := ApplyAIGlobalConfig(db, cfg)
	require.NoError(t, err)

	intelligent := consts.GetIntelligentAIConfigs()
	require.Len(t, intelligent, 1)
	assert.Equal(t, []string{"xhigh", "max"}, intelligent[0].GetProbedExtendedEfforts())
	assert.True(t, intelligent[0].GetEffortProbed())
}

func TestSetGetAIGlobalConfig_ProbedExtendedEfforts(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	defer db.Close()

	cfg := &ypb.AIGlobalConfig{
		Enabled:       true,
		RoutingPolicy: "auto",
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName:             "o3-mini",
				ProbedExtendedEfforts: []string{"xhigh", "max"},
				EffortProbed:          true,
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:   "openai",
					APIKey: "key-1",
					Domain: "api.openai.com",
				},
			},
		},
	}

	saved, err := SetAIGlobalConfig(db, cfg)
	require.NoError(t, err)
	require.Len(t, saved.IntelligentModels, 1)
	assert.Equal(t, []string{"xhigh", "max"}, saved.IntelligentModels[0].GetProbedExtendedEfforts())
	assert.True(t, saved.IntelligentModels[0].GetEffortProbed())

	loaded, err := GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Len(t, loaded.IntelligentModels, 1)
	assert.Equal(t, []string{"xhigh", "max"}, loaded.IntelligentModels[0].GetProbedExtendedEfforts())
	assert.True(t, loaded.IntelligentModels[0].GetEffortProbed())
}

func TestSetAIGlobalConfigPreservesVisionCapabilitiesForLegacyClient(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	legacy := &ypb.AIGlobalConfig{IntelligentModels: []*ypb.AIModelConfig{{
		ModelName: "custom",
		Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai", Domain: "api.example.test"},
	}}}
	probed := proto.Clone(legacy).(*ypb.AIGlobalConfig)
	probed.IntelligentModels[0].SupportsImageInput = proto.Bool(true)
	probed.IntelligentModels[0].SupportsImageToolCalling = proto.Bool(false)
	_, err := SetAIGlobalConfig(db, probed)
	require.NoError(t, err)

	saved, err := SetAIGlobalConfig(db, legacy)
	require.NoError(t, err)
	assert.Equal(t, proto.Bool(true), saved.IntelligentModels[0].SupportsImageInput)
	assert.Equal(t, proto.Bool(false), saved.IntelligentModels[0].SupportsImageToolCalling)

	changed := proto.Clone(saved).(*ypb.AIGlobalConfig)
	changed.IntelligentModels[0].Provider.BaseURL = "https://different.example.test/v1"
	changed.IntelligentModels[0].SupportsImageInput = nil
	changed.IntelligentModels[0].SupportsImageToolCalling = nil
	saved, err = SetAIGlobalConfig(db, changed)
	require.NoError(t, err)
	assert.Nil(t, saved.IntelligentModels[0].SupportsImageInput)
	assert.Nil(t, saved.IntelligentModels[0].SupportsImageToolCalling)
}

func TestListAIModelVisionUsesBuiltinCapabilitiesForUnselectedModels(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	connection := &aispec.AIConfig{Type: "aibalance", BaseURL: "https://" + aiProviderDefaultDomain + "/v1"}
	names := []string{"memfit-light-free", "memfit-standard-free", "memfit-vision-free", "unknown"}
	items, err := ListAIModelVision(db, connection, names)
	require.NoError(t, err)
	require.Len(t, items, len(names))
	for _, item := range items[:2] {
		require.Equal(t, proto.Bool(true), item.SupportsImageInput)
		require.Equal(t, proto.Bool(true), item.SupportsImageToolCalling)
	}
	require.Equal(t, proto.Bool(true), items[2].SupportsImageInput)
	require.Nil(t, items[2].SupportsImageToolCalling)
	require.Nil(t, items[3].SupportsImageInput)

	connection.BaseURL = "https://other.example.test/v1"
	items, err = ListAIModelVision(db, connection, names)
	require.NoError(t, err)
	for _, item := range items {
		require.Nil(t, item.SupportsImageInput)
		require.Nil(t, item.SupportsImageToolCalling)
	}
}

func TestSetAIGlobalConfigDoesNotRecordInferredBuiltinVision(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	provider := DefaultAIBalanceProviderConfig()
	cfg := &ypb.AIGlobalConfig{IntelligentModels: []*ypb.AIModelConfig{
		{ModelName: "memfit-standard-free", Provider: provider},
	}}
	saved, err := SetAIGlobalConfig(db, cfg)
	require.NoError(t, err)
	require.True(t, saved.GetIntelligentModels()[0].GetSupportsImageInput())
	require.True(t, saved.GetIntelligentModels()[0].GetSupportsImageToolCalling())
	_, err = GetKeyModel(db, modelVisionConnectionKey(provider))
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)

	saved, err = GetAIGlobalConfig(db)
	require.NoError(t, err)
	saved.NetworkDebug = true
	_, err = SetAIGlobalConfig(db, saved)
	require.NoError(t, err)
	_, err = GetKeyModel(db, modelVisionConnectionKey(provider))
	require.ErrorIs(t, err, gorm.ErrRecordNotFound, "saving unrelated settings must not create a vision record from defaults")

	model := saved.GetIntelligentModels()[0]
	model.SupportsImageInput = proto.Bool(false)
	_, err = SetAIGlobalConfig(db, saved)
	require.NoError(t, err)
	history, err := readModelVision(db, modelVisionConnectionKey(provider))
	require.NoError(t, err)
	require.Equal(t, proto.Bool(false), history[model.GetModelName()].ImageInput)

	model.SupportsImageInput = proto.Bool(true)
	model.SupportsImageToolCalling = proto.Bool(true)
	_, err = SetAIGlobalConfig(db, saved)
	require.NoError(t, err)
	history, err = readModelVision(db, modelVisionConnectionKey(provider))
	require.NoError(t, err)
	require.Equal(t, proto.Bool(true), history[model.GetModelName()].ImageInput, "a new probe may confirm the built-in capability again")
}
