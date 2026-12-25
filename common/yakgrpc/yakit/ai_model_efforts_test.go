package yakit

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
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

func TestModelEffortConnectionKey_NormalizesEquivalentConfigs(t *testing.T) {
	domainOnly := &ypb.ThirdPartyApplicationConfig{
		Type:     "openai",
		APIKey:   "token-1",
		Domain:   "10.2.3.4:8000",
		NoHttps:  true,
		Endpoint: "http://unused-when-disabled/v1/chat/completions",
		Headers:  []*ypb.KVPair{{Key: "X-Tenant", Value: "sec"}},
	}
	migrated := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "token-1",
		Domain:  "10.2.3.4:8000",
		BaseURL: "http://10.2.3.4:8000/v1/",
		NoHttps: true,
		APIType: "chat_completions",
		Headers: []*ypb.KVPair{{Key: "x-tenant", Value: "sec"}},
	}
	baseURLOnly := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "token-1",
		BaseURL: "http://10.2.3.4:8000",
		APIType: "CHAT_COMPLETIONS",
		Headers: []*ypb.KVPair{{Key: "x-tenant", Value: "sec"}},
	}

	key1 := ModelEffortConnectionKey(domainOnly)
	require.NotEmpty(t, key1)
	assert.Equal(t, key1, ModelEffortConnectionKey(migrated), "SetAIGlobalConfig BaseURL migration must preserve the exact connection key")
	assert.Equal(t, key1, ModelEffortConnectionKey(baseURLOnly), "equivalent BaseURL and APIType forms must share one key")
}

func TestModelEffortCapability_CleansUpOrphanBucketsOnConfigSave(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	ClearModelEffortCapabilityCache()
	t.Cleanup(ClearModelEffortCapabilityCache)

	providerA := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "token-a",
		BaseURL: "http://10.9.0.1:8000/v1",
	}
	providerB := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "token-b",
		BaseURL: "http://10.9.0.2:8000/v1",
	}
	providerUnsaved := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "token-unsaved",
		BaseURL: "http://10.9.0.3:8000/v1",
	}

	// Save initial config using providerA in both Intelligent and Lightweight tiers.
	_, err := SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		IntelligentModels: []*ypb.AIModelConfig{{Provider: providerA, ModelName: "m-a"}},
		LightweightModels: []*ypb.AIModelConfig{{Provider: providerA, ModelName: "m-a-lite"}},
	})
	require.NoError(t, err)
	require.NoError(t, SaveModelEffortCapability(db, providerA, "m-a", []string{"low", "medium", "high"}))
	require.NoError(t, SaveModelEffortCapability(db, providerUnsaved, "m-new", []string{"low"}))

	// 1. Removing providerA from LightweightModels only (still referenced by IntelligentModels)
	//    and toggling RetryForever must keep BOTH providerA and the unsaved pre-probed bucket.
	_, err = SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		RetryForever:      true,
		IntelligentModels: []*ypb.AIModelConfig{{Provider: providerA, ModelName: "m-a"}},
	})
	require.NoError(t, err)
	_, ok := GetModelEffortCapability(db, providerA, "m-a")
	assert.True(t, ok, "shared connection still referenced by IntelligentModels must be retained")
	_, ok = GetModelEffortCapability(db, providerUnsaved, "m-new")
	assert.True(t, ok, "unsaved pre-probed bucket not in previous config must not be wiped")

	// 2. Switching IntelligentModels from providerA to pre-probed providerB must
	//    delete providerA's orphan bucket from BOTH memory cache and SQLite, while preserving providerB.
	require.NoError(t, SaveModelEffortCapability(db, providerB, "m-b", []string{"none", "low"}))
	_, err = SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		IntelligentModels: []*ypb.AIModelConfig{{Provider: providerB, ModelName: "m-b"}},
	})
	require.NoError(t, err)

	_, ok = GetModelEffortCapability(db, providerA, "m-a")
	assert.False(t, ok, "orphaned providerA bucket must be evicted from memory cache immediately")
	ClearModelEffortCapabilityCache()
	_, ok = GetModelEffortCapability(db, providerA, "m-a")
	assert.False(t, ok, "orphaned providerA bucket must be deleted from SQLite GeneralStorage")

	capB, ok := GetModelEffortCapability(db, providerB, "m-b")
	require.True(t, ok, "active providerB bucket must be retained")
	assert.Equal(t, []string{"none", "low"}, capB.SupportedEfforts)

	// 3. If deleting the orphan bucket fails inside the transaction, rollback must
	//    keep providerB's DB record AND in-memory cache intact.
	require.NoError(t, db.Exec(`CREATE TRIGGER reject_effort_delete BEFORE DELETE ON general_storages
		WHEN OLD.key LIKE '"ai-model-efforts:%'
		BEGIN SELECT RAISE(ABORT, 'test effort delete failure'); END`).Error)
	_, err = SetAIGlobalConfig(db, &ypb.AIGlobalConfig{})
	require.ErrorContains(t, err, "test effort delete failure")

	capBAfterRollback, ok := GetModelEffortCapability(db, providerB, "m-b")
	require.True(t, ok, "rolled-back config save must not evict providerB from memory cache")
	assert.Equal(t, []string{"none", "low"}, capBAfterRollback.SupportedEfforts)
	ClearModelEffortCapabilityCache()
	capBAfterDBReload, ok := GetModelEffortCapability(db, providerB, "m-b")
	require.True(t, ok, "rolled-back config save must preserve providerB in SQLite")
	assert.Equal(t, []string{"none", "low"}, capBAfterDBReload.SupportedEfforts)
}

func TestModelEffortCapability_ColdReadBackfillDoesNotOverwriteCommittedSave(t *testing.T) {
	db := setupAIGlobalConfigTestDB(t)
	// The cold read must hold its query connection while the callback is paused,
	// so allow a second connection for the concurrent Save path.
	db.DB().SetMaxOpenConns(4)
	ClearModelEffortCapabilityCache()
	t.Cleanup(ClearModelEffortCapabilityCache)

	provider := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "race-token",
		BaseURL: "http://10.8.0.1:8000/v1",
	}
	require.NoError(t, SaveModelEffortCapability(db, provider, "model-a", []string{"none"}))
	ClearModelEffortCapabilityCache()

	readReached := make(chan struct{})
	releaseRead := make(chan struct{})
	var blockOnce sync.Once
	const callbackName = "test:pause_model_effort_cold_read"
	db.Callback().Query().After("gorm:query").Register(callbackName, func(*gorm.Scope) {
		blockOnce.Do(func() {
			close(readReached)
			<-releaseRead
		})
	})
	t.Cleanup(func() {
		db.Callback().Query().Remove(callbackName)
	})

	getDone := make(chan struct{})
	go func() {
		defer close(getDone)
		_, _ = GetModelEffortCapability(db, provider, "model-b")
	}()
	<-readReached

	saveDone := make(chan error, 1)
	go func() {
		saveDone <- SaveModelEffortCapability(db, provider, "model-a", []string{"low"})
	}()

	var saveErr error
	saveCompletedWhileColdReadPaused := false
	select {
	case saveErr = <-saveDone:
		saveCompletedWhileColdReadPaused = true
	case <-time.After(300 * time.Millisecond):
	}
	close(releaseRead)
	<-getDone
	if !saveCompletedWhileColdReadPaused {
		saveErr = <-saveDone
	}
	require.NoError(t, saveErr)
	assert.False(t, saveCompletedWhileColdReadPaused,
		"cold-read backfill must be serialized with SaveModelEffortCapability's commit+refresh")

	capVal, ok := GetModelEffortCapability(db, provider, "model-a")
	require.True(t, ok)
	require.NotNil(t, capVal)
	assert.Equal(t, []string{"low"}, capVal.SupportedEfforts,
		"stale cold-read snapshot must not overwrite the committed capability in memory cache")
}
