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

func TestReplaceAIBalanceModelAPIKey(t *testing.T) {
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
		Enabled:       true,
		RoutingPolicy: "balance",
		IntelligentModels: []*ypb.AIModelConfig{
			aibalanceModel("same-model", "old-key-1"),
			aibalanceModel("same-model", "team-key-2"),
			openAI("gpt-x"),
		},
		LightweightModels: []*ypb.AIModelConfig{aibalanceModel("free-light", "free-user")},
		VisionModels:      []*ypb.AIModelConfig{aibalanceModel("free-vision", "free-user")},
	})
	require.NoError(t, err)
	require.NoError(t, ApplyAIGlobalConfig(db, cfg))

	pinnedSecond := cfg.GetIntelligentModels()[1]
	require.NotEmpty(t, pinnedSecond.GetContextOwnerId())

	// 空值、free-user、或与当前模型配置相同的 Key 都不会触发写入。
	updatedModel, err := ReplaceAIBalanceModelAPIKey(db, pinnedSecond, "")
	require.NoError(t, err)
	require.Nil(t, updatedModel)
	updatedModel, err = ReplaceAIBalanceModelAPIKey(db, pinnedSecond, "free-user")
	require.NoError(t, err)
	require.Nil(t, updatedModel)
	updatedModel, err = ReplaceAIBalanceModelAPIKey(db, pinnedSecond, "team-key-2")
	require.NoError(t, err)
	require.Nil(t, updatedModel)

	// 按 ContextOwnerId 精确定位当前使用的模型配置（同名模型也不会误改另一条配置，其他 tier 也不动）。
	updatedModel, err = ReplaceAIBalanceModelAPIKey(db, pinnedSecond, " user-paid-key ")
	require.NoError(t, err)
	require.NotNil(t, updatedModel)
	require.Equal(t, pinnedSecond.GetContextOwnerId(), updatedModel.GetContextOwnerId())

	updated, err := GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Equal(t, "old-key-1", updated.GetIntelligentModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "user-paid-key", updated.GetIntelligentModels()[1].GetProvider().GetAPIKey())
	require.Equal(t, "openai-key", updated.GetIntelligentModels()[2].GetProvider().GetAPIKey())
	require.Equal(t, "free-user", updated.GetLightweightModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "free-user", updated.GetVisionModels()[0].GetProvider().GetAPIKey())

	// 未携带 ContextOwnerId 时按模型名与当前 Key 匹配对应条目。
	manualPinned := aibalanceModel("same-model", "old-key-1")
	updatedModel, err = ReplaceAIBalanceModelAPIKey(db, manualPinned, "rotated-key-1")
	require.NoError(t, err)
	require.NotNil(t, updatedModel)

	updated, err = GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Equal(t, "rotated-key-1", updated.GetIntelligentModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "user-paid-key", updated.GetIntelligentModels()[1].GetProvider().GetAPIKey())
}
