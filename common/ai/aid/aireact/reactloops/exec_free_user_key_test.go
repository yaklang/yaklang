package reactloops

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/configtest"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func newFreeUserKeyTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	configtest.RequirePristine(t, db, nil)
	require.NoError(t, db.AutoMigrate(&schema.GeneralStorage{}).Error)
	restoreDatabase := aicommon.SetFreeUserKeyDatabaseForTest(db)
	restoreFetch := aicommon.SetOnlineAPIKeyFetchForTest(func(context.Context, string) (string, error) {
		return "user-paid-key", nil
	})
	t.Cleanup(func() {
		restoreFetch()
		restoreDatabase()
	})
	previousCached := yakit.GetCachedAIGlobalConfig()
	previousTiered := consts.GetTieredAIConfig()
	t.Cleanup(func() {
		yakit.SetCachedAIGlobalConfigForTest(previousCached)
		consts.SetTieredAIConfig(previousTiered)
	})
	return db
}

// TestReplaceBuiltinFreeUserKeyEmitsEvent 确认主循环在 429 + 内置 free-user
// 触发配置替换后，会向用户发出一条独立的配置变更事件（而不只是 warning 流）。
//
// 该用例使用独立内存数据库，不依赖 profile 库 / YAKIT_HOME，可直接进 CI。
func TestReplaceBuiltinFreeUserKeyEmitsEvent(t *testing.T) {
	db := newFreeUserKeyTestDB(t)

	free := func(name string) *ypb.AIModelConfig {
		return &ypb.AIModelConfig{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "aibalance", APIKey: "free-user"},
			ModelName: name,
		}
	}
	normalized, err := yakit.SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		Enabled:           true,
		RoutingPolicy:     "balance",
		IntelligentModels: []*ypb.AIModelConfig{free("free-smart")},
		LightweightModels: []*ypb.AIModelConfig{free("free-fast")},
		VisionModels:      []*ypb.AIModelConfig{free("free-vision")},
	})
	require.NoError(t, err)
	require.NoError(t, yakit.ApplyAIGlobalConfig(db, normalized))
	// 库里存的是登录 token，替换时会用它换取线上 Key。
	require.NoError(t, yakit.SetKey(db, consts.OnlineLoginTokenKey, "login-token"))

	var mu sync.Mutex
	var events []*schema.AiOutputEvent
	emitter := aicommon.NewEmitter("free-user-key-event", func(e *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, e)
		return e, nil
	})

	loop, _, _ := newActionExecutionTestLoop(t)
	loop.emitter = emitter

	pinned := free("free-smart")
	input := &loopPromptBuildInput{
		aiBinding: &aicommon.PrimaryAICallbackBinding{ModelConfig: pinned},
	}
	loop.replaceBuiltinFreeUserKey(&aicommon.AIHTTPStatusError{
		StatusCode: http.StatusTooManyRequests,
		Message:    "free-user token exhausted",
	}, input)
	emitter.WaitForStream()

	countConfigEvents := func() (int, []*schema.AiOutputEvent) {
		mu.Lock()
		defer mu.Unlock()
		var found []*schema.AiOutputEvent
		for _, event := range events {
			if event.Type == schema.EVENT_TYPE_AI_API_KEY_REPLACED {
				found = append(found, event)
			}
		}
		return len(found), found
	}

	count, configEvents := countConfigEvents()
	require.Equal(t, 1, count, "changing the AI config must emit exactly one dedicated event")

	var payload aicommon.FreeUserAPIKeyReplacedEvent
	require.NoError(t, json.Unmarshal(configEvents[0].Content, &payload))
	require.Equal(t, consts.OnlineLoginTokenKey, payload.Source)
	require.Equal(t, "aibalance", payload.Provider)
	require.Equal(t, []string{"free-smart"}, payload.Models)
	require.NotEmpty(t, payload.Message)
	require.NotContains(t, string(configEvents[0].Content), "user-paid-key", "事件不能携带 Key 内容")
	require.NotContains(t, string(configEvents[0].Content), "login-token", "事件不能携带登录 token")

	// 当前使用的模型配置已更新，其他模型配置保持不动。
	updated, err := yakit.GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Equal(t, "user-paid-key", updated.GetIntelligentModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "user-paid-key", consts.GetIntelligentAIConfigs()[0].GetProvider().GetAPIKey())
	require.Equal(t, "free-user", updated.GetLightweightModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "free-user", updated.GetVisionModels()[0].GetProvider().GetAPIKey())

	// 非 API Key 相关错误不触发；同一 token 冷却期内再遇到 429 也不会重复发事件。
	require.False(t, loop.replaceBuiltinFreeUserKey(context.Canceled, input))
	require.False(t, loop.replaceBuiltinFreeUserKey(&aicommon.AIHTTPStatusError{StatusCode: http.StatusInternalServerError}, input))
	require.False(t, loop.replaceBuiltinFreeUserKey(&aicommon.AIHTTPStatusError{StatusCode: http.StatusTooManyRequests}, input))
	emitter.WaitForStream()
	count, _ = countConfigEvents()
	require.Equal(t, 1, count, "only a real configuration change emits the event")
}

func TestReplacePinnedAIBalanceModelWhenNewKeyAvailable(t *testing.T) {
	db := newFreeUserKeyTestDB(t)
	onlineKey := "user-paid-key"
	restoreFetch := aicommon.SetOnlineAPIKeyFetchForTest(func(context.Context, string) (string, error) {
		return onlineKey, nil
	})
	t.Cleanup(restoreFetch)

	aibalance := func(name, apiKey string) *ypb.AIModelConfig {
		return &ypb.AIModelConfig{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "aibalance", APIKey: apiKey},
			ModelName: name,
		}
	}
	openAI := &ypb.AIModelConfig{
		Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai", APIKey: "openai-key"},
		ModelName: "gpt-x",
	}

	normalized, err := yakit.SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		Enabled:       true,
		RoutingPolicy: "balance",
		IntelligentModels: []*ypb.AIModelConfig{
			aibalance("old-smart", "old-aibalance-key"),
			aibalance("other-smart", "other-aibalance-key"),
			openAI,
		},
		LightweightModels: []*ypb.AIModelConfig{aibalance("free-fast", "free-user")},
		VisionModels:      []*ypb.AIModelConfig{aibalance("old-vision", "another-old-key")},
	})
	require.NoError(t, err)
	require.NoError(t, yakit.ApplyAIGlobalConfig(db, normalized))
	require.NoError(t, yakit.SetKey(db, consts.OnlineLoginTokenKey, "login-token-1"))

	var mu sync.Mutex
	var events []*schema.AiOutputEvent
	emitter := aicommon.NewEmitter("aibalance-key-event", func(e *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, e)
		return e, nil
	})

	loop, _, _ := newActionExecutionTestLoop(t)
	loop.emitter = emitter

	input := &loopPromptBuildInput{
		aiBinding: &aicommon.PrimaryAICallbackBinding{ModelConfig: normalized.GetIntelligentModels()[0]},
	}
	// 非 API Key 错误（如 RPM 频率限流 429 或普通 400）不触发替换。
	require.False(t, loop.replaceBuiltinFreeUserKey(&aicommon.AIHTTPStatusError{
		StatusCode: http.StatusTooManyRequests,
		Message:    "rate limit exceeded: 60 requests per minute",
	}, input))
	require.False(t, loop.replaceBuiltinFreeUserKey(&aicommon.AIHTTPStatusError{
		StatusCode: http.StatusBadRequest,
		Message:    "invalid tool schema",
	}, input))

	// API Key 错误（401）且能查到新 Key：仅替换当前使用的这一个模型配置。
	require.True(t, loop.replaceBuiltinFreeUserKey(&aicommon.AIHTTPStatusError{
		StatusCode: http.StatusUnauthorized,
		Message:    "expired api key",
	}, input))
	emitter.WaitForStream()

	updated, err := yakit.GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Equal(t, "user-paid-key", updated.GetIntelligentModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "other-aibalance-key", updated.GetIntelligentModels()[1].GetProvider().GetAPIKey())
	require.Equal(t, "openai-key", updated.GetIntelligentModels()[2].GetProvider().GetAPIKey())
	require.Equal(t, "free-user", updated.GetLightweightModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "another-old-key", updated.GetVisionModels()[0].GetProvider().GetAPIKey())

	// 查到新的线上 Key（如用户重新登录）时再次触发替换当前使用的模型配置。
	onlineKey = "user-rotated-key"
	require.NoError(t, yakit.SetKey(db, consts.OnlineLoginTokenKey, "login-token-2"))
	input.aiBinding.ModelConfig = updated.GetIntelligentModels()[0]
	require.True(t, loop.replaceBuiltinFreeUserKey(&aicommon.AIHTTPStatusError{
		StatusCode: http.StatusTooManyRequests,
		Message:    "quota exhausted",
	}, input))
	emitter.WaitForStream()

	updated, err = yakit.GetAIGlobalConfig(db)
	require.NoError(t, err)
	require.Equal(t, "user-rotated-key", updated.GetIntelligentModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "other-aibalance-key", updated.GetIntelligentModels()[1].GetProvider().GetAPIKey())
	require.Equal(t, "openai-key", updated.GetIntelligentModels()[2].GetProvider().GetAPIKey())
	require.Equal(t, "free-user", updated.GetLightweightModels()[0].GetProvider().GetAPIKey())
	require.Equal(t, "another-old-key", updated.GetVisionModels()[0].GetProvider().GetAPIKey())

	mu.Lock()
	defer mu.Unlock()
	var configEvents []*schema.AiOutputEvent
	for _, event := range events {
		if event.Type == schema.EVENT_TYPE_AI_API_KEY_REPLACED {
			configEvents = append(configEvents, event)
		}
	}
	require.Len(t, configEvents, 2)
	var payload aicommon.FreeUserAPIKeyReplacedEvent
	require.NoError(t, json.Unmarshal(configEvents[0].Content, &payload))
	require.Equal(t, "aibalance_api_key_updated", payload.Reason)
	require.Equal(t, []string{"old-smart"}, payload.Models)
}

func TestLoopTransactionFailureCooldown(t *testing.T) {
	// L1/L2 秒返（elapsed=0）时按 15s -> 30s -> 60s 阶梯冷却，与状态码无关。
	require.Equal(t, 15*time.Second, loopTransactionFailureCooldown(1, 0))
	require.Equal(t, 30*time.Second, loopTransactionFailureCooldown(2, 0))
	require.Equal(t, 60*time.Second, loopTransactionFailureCooldown(3, 0))
	require.Equal(t, 60*time.Second, loopTransactionFailureCooldown(5, 0))

	// 本轮事务已耗时部分扣除：只补齐剩余冷却时长。
	require.Equal(t, 10*time.Second, loopTransactionFailureCooldown(1, 5*time.Second))
	require.Equal(t, 12*time.Second, loopTransactionFailureCooldown(2, 18*time.Second))

	// 本轮事务已在 L1/L2 退避耗时 >= 目标间隔（如 5xx / 限流重试）：不额外等待。
	require.Equal(t, time.Duration(0), loopTransactionFailureCooldown(1, 15*time.Second))
	require.Equal(t, time.Duration(0), loopTransactionFailureCooldown(2, 45*time.Second))
	require.Equal(t, time.Duration(0), loopTransactionFailureCooldown(3, 90*time.Second))

	// 非法/非正次数不等待。
	require.Equal(t, time.Duration(0), loopTransactionFailureCooldown(0, 0))
}
