package yakit

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/configtest"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func setupAIProviderTestDB(t *testing.T) *gorm.DB {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.GeneralStorage{}).Error)
	configtest.RequirePristine(t, db, nil)
	return db
}

func TestListAIProviders_FromGlobalConfig(t *testing.T) {
	db := setupAIProviderTestDB(t)
	defer db.Close()

	cfg := &ypb.AIGlobalConfig{
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName: "gpt-4o",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:   "openai",
					APIKey: "key-1",
					Domain: "api.openai.com",
				},
			},
		},
		LightweightModels: []*ypb.AIModelConfig{
			{
				ModelName: "gpt-4o-mini",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:   "azure",
					APIKey: "key-2",
					Domain: "azure.example.com",
				},
			},
		},
	}
	_, err := SetAIGlobalConfig(db, cfg)
	require.NoError(t, err)

	providers, err := ListAIProviders(db)
	require.NoError(t, err)
	assert.Len(t, providers, 2)
}

func TestQueryAIProviders_Filter(t *testing.T) {
	db := setupAIProviderTestDB(t)
	defer db.Close()

	cfg := &ypb.AIGlobalConfig{
		IntelligentModels: []*ypb.AIModelConfig{
			{
				ModelName: "gpt-4o",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:   "openai",
					APIKey: "key-1",
					Domain: "api.openai.com",
				},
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
			{
				ModelName: "azure-mini",
				Provider: &ypb.ThirdPartyApplicationConfig{
					Type:   "azure",
					APIKey: "key-3",
					Domain: "azure.example.com",
				},
			},
		},
	}
	_, err := SetAIGlobalConfig(db, cfg)
	require.NoError(t, err)

	pag, providers, err := QueryAIProviders(db, &ypb.AIProviderFilter{
		AIType: []string{"openai"},
	}, &ypb.Paging{Page: 1, Limit: 10, OrderBy: "id", Order: "asc"})
	require.NoError(t, err)
	require.NotNil(t, pag)
	assert.Equal(t, 2, pag.TotalRecord)
	assert.Len(t, providers, 2)
}

func TestUpsertAndDeleteAIProvider_Deprecated(t *testing.T) {
	db := setupAIProviderTestDB(t)
	defer db.Close()

	_, err := UpsertAIProvider(db, &ypb.AIProvider{
		Config: &ypb.ThirdPartyApplicationConfig{
			Type:   "openai",
			APIKey: "key-1",
			Domain: "api.openai.com",
		},
	})
	require.Error(t, err)

	require.Error(t, DeleteAIProvider(db, 1))
}

func TestReplaceBuiltinFreeUserAPIKey(t *testing.T) {
	db := setupAIProviderTestDB(t)
	defer db.Close()

	ownedAIBalance := func(name string) *ypb.AIModelConfig {
		return &ypb.AIModelConfig{
			ModelName: name,
			Provider: &ypb.ThirdPartyApplicationConfig{
				Type: "aibalance", APIKey: "own-aibalance-key", Domain: "aibalance.yaklang.com",
			},
		}
	}
	freeUser := func(name string) *ypb.AIModelConfig {
		return &ypb.AIModelConfig{
			ModelName: name,
			Provider: &ypb.ThirdPartyApplicationConfig{
				Type: "aibalance", APIKey: "free-user", Domain: "aibalance.yaklang.com",
			},
		}
	}
	openAI := func(name string) *ypb.AIModelConfig {
		return &ypb.AIModelConfig{
			ModelName: name,
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai", APIKey: "openai-key"},
		}
	}

	cfg, err := SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		Enabled:           true,
		RoutingPolicy:     "balance",
		IntelligentModels: []*ypb.AIModelConfig{freeUser("free-smart"), openAI("gpt-x")},
		LightweightModels: []*ypb.AIModelConfig{ownedAIBalance("own-light")},
		VisionModels:      []*ypb.AIModelConfig{freeUser("free-vision")},
	})
	require.NoError(t, err)
	require.NoError(t, ApplyAIGlobalConfig(db, cfg))

	needs, err := HasBuiltinFreeUserAPIKey(db)
	require.NoError(t, err)
	require.True(t, needs)

	// 空值和 free-user 本身都不是有效替换来源。
	changed, err := ReplaceBuiltinFreeUserAPIKey(db, "")
	require.NoError(t, err)
	require.False(t, changed)
	changed, err = ReplaceBuiltinFreeUserAPIKey(db, "free-user")
	require.NoError(t, err)
	require.False(t, changed)

	changed, err = ReplaceBuiltinFreeUserAPIKey(db, " user-paid-key ")
	require.NoError(t, err)
	require.True(t, changed)

	updated, err := GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Equal(t, "user-paid-key", updated.GetIntelligentModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "free-vision", updated.GetVisionModels()[0].GetModelName())
	require.Equal(t, "user-paid-key", updated.GetVisionModels()[0].GetProvider().GetAPIKey())
	// 用户自己的 Key 与其他 provider 不受影响。
	require.Equal(t, "openai-key", updated.GetIntelligentModels()[1].GetProvider().GetAPIKey())
	require.Equal(t, "own-aibalance-key", updated.GetLightweightModels()[0].GetProvider().GetAPIKey())

	needs, err = HasBuiltinFreeUserAPIKey(db)
	require.NoError(t, err)
	require.False(t, needs)

	// 已无可替换项时再次调用是 no-op。
	changed, err = ReplaceBuiltinFreeUserAPIKey(db, "another-key")
	require.NoError(t, err)
	require.False(t, changed)
}

func TestReplaceAIBalanceAPIKey(t *testing.T) {
	db := setupAIProviderTestDB(t)
	defer db.Close()

	aibalanceModel := func(name, apiKey string) *ypb.AIModelConfig {
		return &ypb.AIModelConfig{
			ModelName: name,
			Provider: &ypb.ThirdPartyApplicationConfig{
				Type: "aibalance", APIKey: apiKey, Domain: "aibalance.yaklang.com",
			},
		}
	}
	openAI := func(name string) *ypb.AIModelConfig {
		return &ypb.AIModelConfig{
			ModelName: name,
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai", APIKey: "openai-key"},
		}
	}

	cfg, err := SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		Enabled:           true,
		RoutingPolicy:     "balance",
		IntelligentModels: []*ypb.AIModelConfig{aibalanceModel("free-smart", "free-user"), openAI("gpt-x")},
		LightweightModels: []*ypb.AIModelConfig{aibalanceModel("own-light", "old-aibalance-key"), aibalanceModel("same-light", "user-paid-key")},
		VisionModels:      []*ypb.AIModelConfig{aibalanceModel("free-vision", "free-user")},
	})
	require.NoError(t, err)
	require.NoError(t, ApplyAIGlobalConfig(db, cfg))

	// 空值和 free-user 本身都不是有效替换来源。
	replaced, err := ReplaceAIBalanceAPIKey(db, "")
	require.NoError(t, err)
	require.Empty(t, replaced)
	replaced, err = ReplaceAIBalanceAPIKey(db, "free-user")
	require.NoError(t, err)
	require.Empty(t, replaced)

	// 替换所有与新 Key 不同的 aibalance 模型（包括 free-user 与旧 Key）；已相同的跳过，非 aibalance 不受影响。
	replaced, err = ReplaceAIBalanceAPIKey(db, " user-paid-key ")
	require.NoError(t, err)
	require.Len(t, replaced, 3)
	require.ElementsMatch(t, []string{"free-smart", "own-light", "free-vision"}, []string{
		replaced[0].GetModelName(),
		replaced[1].GetModelName(),
		replaced[2].GetModelName(),
	})

	updated, err := GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Equal(t, "user-paid-key", updated.GetIntelligentModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "openai-key", updated.GetIntelligentModels()[1].GetProvider().GetAPIKey())
	require.Equal(t, "user-paid-key", updated.GetLightweightModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "user-paid-key", updated.GetLightweightModels()[1].GetProvider().GetAPIKey())
	require.Equal(t, "user-paid-key", updated.GetVisionModels()[0].GetProvider().GetAPIKey())

	// 全部 aibalance 模型已使用相同 Key 时再次调用是 no-op。
	replaced, err = ReplaceAIBalanceAPIKey(db, "user-paid-key")
	require.NoError(t, err)
	require.Empty(t, replaced)

	// 查到更新的 Key 时会再次替换所有 aibalance 模型。
	replaced, err = ReplaceAIBalanceAPIKey(db, "user-newer-key")
	require.NoError(t, err)
	require.Len(t, replaced, 4)
	updated, err = GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Equal(t, "user-newer-key", updated.GetIntelligentModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "openai-key", updated.GetIntelligentModels()[1].GetProvider().GetAPIKey())
	require.Equal(t, "user-newer-key", updated.GetLightweightModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "user-newer-key", updated.GetLightweightModels()[1].GetProvider().GetAPIKey())
	require.Equal(t, "user-newer-key", updated.GetVisionModels()[0].GetProvider().GetAPIKey())
}
