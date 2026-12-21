package yakit

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestModelEffortCapability_PersistReloadAndSwitchModels(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	ClearModelEffortCapabilityCache()
	t.Cleanup(ClearModelEffortCapabilityCache)

	high := "high"
	provider := &ypb.ThirdPartyApplicationConfig{
		Type:            "openai",
		APIKey:          "internal-token",
		BaseURL:         "http://10.1.2.3:8000/v1",
		APIType:         "chat_completions",
		ReasoningEffort: &high,
	}

	// Save probed efforts for model A: does not support "none", lowest is "low".
	require.NoError(t, SaveModelEffortCapability(db, provider, "internal-model-a", []string{"high", "low", "medium"}))

	// Immediate in-memory cache hit.
	capVal, ok := GetModelEffortCapability(db, provider, "internal-model-a")
	require.True(t, ok)
	require.NotNil(t, capVal)
	assert.True(t, capVal.Probed)
	assert.Equal(t, []string{"low", "medium", "high"}, capVal.SupportedEfforts)

	// Simulate engine restart by clearing the in-memory mirror cache and reading from DB.
	ClearModelEffortCapabilityCache()
	reloaded, ok := GetModelEffortCapability(db, provider, "internal-model-a")
	require.True(t, ok)
	require.NotNil(t, reloaded)
	assert.True(t, reloaded.Probed)
	assert.Equal(t, []string{"low", "medium", "high"}, reloaded.SupportedEfforts)

	// Switch active global config to model B, then back to model A:
	// capability bucket in GeneralStorage retains model A's probed record without re-probing.
	_, err := SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		SingleModelMode:   true,
		IntelligentModels: []*ypb.AIModelConfig{{Provider: provider, ModelName: "internal-model-b"}},
	})
	require.NoError(t, err)

	ClearModelEffortCapabilityCache()
	medium := "medium"
	providerWithDifferentEffort := &ypb.ThirdPartyApplicationConfig{
		Type:            "openai",
		APIKey:          "internal-token",
		BaseURL:         "http://10.1.2.3:8000/v1",
		APIType:         "chat_completions",
		ReasoningEffort: &medium, // changing desired effort must reuse the same capability bucket
	}
	afterSwitch, ok := GetModelEffortCapability(db, providerWithDifferentEffort, "internal-model-a")
	require.True(t, ok)
	assert.Equal(t, []string{"low", "medium", "high"}, afterSwitch.SupportedEfforts)

	// Changing BaseURL / APIType / APIKey isolates into a brand-new capability bucket.
	providerDifferentAPIType := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "internal-token",
		BaseURL: "http://10.1.2.3:8000/v1",
		APIType: "responses",
	}
	_, found := GetModelEffortCapability(db, providerDifferentAPIType, "internal-model-a")
	assert.False(t, found, "different APIType must not reuse chat_completions effort capability")

	providerDifferentKey := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "other-token-group",
		BaseURL: "http://10.1.2.3:8000/v1",
		APIType: "chat_completions",
	}
	_, found = GetModelEffortCapability(db, providerDifferentKey, "internal-model-a")
	assert.False(t, found, "different APIKey must not reuse another token group's effort capability")
}

func TestModelEffortCapability_EmptySupportedListPersists(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	ClearModelEffortCapabilityCache()
	t.Cleanup(ClearModelEffortCapabilityCache)

	provider := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "internal-token",
		BaseURL: "http://10.1.2.4:8000/v1",
	}
	require.NoError(t, SaveModelEffortCapability(db, provider, "plain-non-thinking", nil))

	ClearModelEffortCapabilityCache()
	capVal, ok := GetModelEffortCapability(db, provider, "plain-non-thinking")
	require.True(t, ok)
	require.NotNil(t, capVal)
	assert.True(t, capVal.Probed)
	assert.Empty(t, capVal.SupportedEfforts)
}
