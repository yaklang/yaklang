package aicommon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/configtest"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// freeUserKeyTestEnv 给 free-user 替换回归提供一个完全隔离的环境：
// 独立内存数据库、注入的在线换 Key 实现、以及保存/恢复进程级 AI 运行时配置。
// 不读写 profile 库、不需要 YAKIT_HOME、不访问网络。
type freeUserKeyTestEnv struct {
	db *gorm.DB

	mu        sync.Mutex
	authSeen  []string
	tokens    []string
	fetchKey  string
	fetchErr  error
	fetchedAt []time.Time
}

func newFreeUserKeyTestEnv(t *testing.T) *freeUserKeyTestEnv {
	t.Helper()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	configtest.RequirePristine(t, db, nil)
	require.NoError(t, db.AutoMigrate(&schema.GeneralStorage{}).Error)

	env := &freeUserKeyTestEnv{db: db, fetchKey: "user-paid-key"}
	t.Cleanup(env.restoreSeams(t))

	previousCached := yakit.GetCachedAIGlobalConfig()
	previousTiered := consts.GetTieredAIConfig()
	t.Cleanup(func() {
		yakit.SetCachedAIGlobalConfigForTest(previousCached)
		consts.SetTieredAIConfig(previousTiered)
	})
	return env
}

func (e *freeUserKeyTestEnv) restoreSeams(t *testing.T) func() {
	t.Helper()
	restoreDatabase := SetFreeUserKeyDatabaseForTest(e.db)
	restoreFetch := SetOnlineAPIKeyFetchForTest(func(ctx context.Context, token string) (string, error) {
		e.mu.Lock()
		e.tokens = append(e.tokens, token)
		e.fetchedAt = append(e.fetchedAt, time.Now())
		fetchErr := e.fetchErr
		fetchKey := e.fetchKey
		e.mu.Unlock()
		if fetchErr != nil {
			return "", fetchErr
		}
		return fetchKey, nil
	})
	return func() {
		restoreFetch()
		restoreDatabase()
	}
}

func (e *freeUserKeyTestEnv) setFetchKey(key string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fetchKey = key
}

func (e *freeUserKeyTestEnv) setFetchError(err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fetchErr = err
}

func (e *freeUserKeyTestEnv) fetchedTokens() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.tokens...)
}

func (e *freeUserKeyTestEnv) recordAuth(auth string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.authSeen = append(e.authSeen, auth)
}

func (e *freeUserKeyTestEnv) authHeaders() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.authSeen...)
}

func (e *freeUserKeyTestEnv) freeUserModel(name, baseURL string) *ypb.AIModelConfig {
	return &ypb.AIModelConfig{
		Provider: &ypb.ThirdPartyApplicationConfig{
			Type:    "aibalance",
			APIKey:  "free-user",
			BaseURL: baseURL,
		},
		ModelName: name,
	}
}

// seedBuiltinModels 写入一份"未登录"的默认配置：三层都是内置 free-user。
func (e *freeUserKeyTestEnv) seedBuiltinModels(t *testing.T, baseURL string) *ypb.AIGlobalConfig {
	t.Helper()
	normalized, err := yakit.SetAIGlobalConfig(e.db, &ypb.AIGlobalConfig{
		Enabled:           true,
		RoutingPolicy:     "balance",
		IntelligentModels: []*ypb.AIModelConfig{e.freeUserModel("free-smart", baseURL)},
		LightweightModels: []*ypb.AIModelConfig{e.freeUserModel("free-fast", baseURL)},
		VisionModels:      []*ypb.AIModelConfig{e.freeUserModel("free-vision", baseURL)},
	})
	require.NoError(t, err)
	require.NoError(t, yakit.ApplyAIGlobalConfig(e.db, normalized))
	return normalized
}

// TestFreeUserAPIKeyReplacementRegression 是进入 CI 的回归测试：
// 它锁定「内置 free-user 额度用尽后换成登录账号线上 Key」的全部契约。
func TestFreeUserAPIKeyReplacementRegression(t *testing.T) {
	env := newFreeUserKeyTestEnv(t)
	config := env.seedBuiltinModels(t, "")

	freeModel := config.GetIntelligentModels()[0]
	require.True(t, yakit.IsBuiltinFreeUserModel(freeModel))

	status429 := &AIHTTPStatusError{StatusCode: http.StatusTooManyRequests, Message: "token exhausted"}

	t.Run("未登录时不换 Key", func(t *testing.T) {
		require.NoError(t, yakit.SetKey(env.db, consts.OnlineLoginTokenKey, ""))
		replaced, err := ReplaceBuiltinFreeUserAPIKeyForPinnedModel(context.Background(), status429, freeModel)
		require.NoError(t, err)
		require.Empty(t, replaced)
		require.Empty(t, env.fetchedTokens(), "没有登录 token 时不应请求在线服务")
		needs, err := yakit.HasBuiltinFreeUserAPIKey(env.db)
		require.NoError(t, err)
		require.True(t, needs, "没有登录 token 时必须保留内置免费配置")
	})

	// 库里存的是登录 token，不是 API Key。
	require.NoError(t, yakit.SetKey(env.db, consts.OnlineLoginTokenKey, "login-token"))

	t.Run("触发条件", func(t *testing.T) {
		openAIModel := &ypb.AIModelConfig{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai", APIKey: "own-key"},
			ModelName: "gpt-x",
		}
		for _, tc := range []struct {
			name  string
			err   error
			model *ypb.AIModelConfig
		}{
			{"网络错误", utils.Error("dial tcp: i/o timeout"), freeModel},
			{"500", &AIHTTPStatusError{StatusCode: http.StatusInternalServerError}, freeModel},
			{"pin 的是非 aibalance provider", status429, openAIModel},
			{"pin 为空", status429, nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				replaced, err := ReplaceBuiltinFreeUserAPIKeyForPinnedModel(context.Background(), tc.err, tc.model)
				require.NoError(t, err)
				require.Empty(t, replaced)
			})
		}
		require.Empty(t, env.fetchedTokens(), "条件不满足时不应请求在线服务")
		needs, err := yakit.HasBuiltinFreeUserAPIKey(env.db)
		require.NoError(t, err)
		require.True(t, needs, "条件不满足时不能修改任何配置")
	})

	t.Run("替换所有 aibalance 配置并在查到新 Key 时再次触发", func(t *testing.T) {
		openAI := &ypb.AIModelConfig{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai", APIKey: "own-key"},
			ModelName: "gpt-x",
		}
		ownAIBalance := &ypb.AIModelConfig{
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "aibalance", APIKey: "own-aibalance-key"},
			ModelName: "own-light",
		}
		normalized, err := yakit.SetAIGlobalConfig(env.db, &ypb.AIGlobalConfig{
			Enabled:           true,
			RoutingPolicy:     "balance",
			IntelligentModels: []*ypb.AIModelConfig{config.GetIntelligentModels()[0], openAI},
			LightweightModels: []*ypb.AIModelConfig{ownAIBalance},
			VisionModels:      []*ypb.AIModelConfig{config.GetVisionModels()[0]},
		})
		require.NoError(t, err)
		require.NoError(t, yakit.ApplyAIGlobalConfig(env.db, normalized))

		// 即使本轮 pin 住的是非 free-user 的 aibalance 模型，遇到 401/429 等错误也能触发替换全部 aibalance 配置。
		status401 := &AIHTTPStatusError{StatusCode: http.StatusUnauthorized, Message: "invalid api key"}
		replaced, err := ReplaceBuiltinFreeUserAPIKeyForPinnedModel(context.Background(), status401, normalized.GetLightweightModels()[0])
		require.NoError(t, err)
		require.Len(t, replaced, 3, "所有 aibalance 类型的模型都应替换")
		require.ElementsMatch(t, []string{"free-smart", "own-light", "free-vision"}, []string{
			replaced[0].Model,
			replaced[1].Model,
			replaced[2].Model,
		})
		for _, model := range replaced {
			require.Equal(t, "aibalance", model.Provider)
		}
		require.Equal(t, []string{"login-token"}, env.fetchedTokens(), "必须用登录 token 换取 Key，而不是把它当 Key")

		updated, err := yakit.GetAIGlobalConfig(env.db)
		require.NoError(t, err)
		require.Equal(t, "user-paid-key", updated.GetIntelligentModels()[0].GetProvider().GetAPIKey())
		require.Equal(t, "user-paid-key", updated.GetLightweightModels()[0].GetProvider().GetAPIKey())
		require.Equal(t, "user-paid-key", updated.GetVisionModels()[0].GetProvider().GetAPIKey())
		require.Equal(t, "own-key", updated.GetIntelligentModels()[1].GetProvider().GetAPIKey())

		// 运行时 tier 配置必须同步更新，否则下一轮 snapshot 还是旧 Key。
		require.Equal(t, "user-paid-key", consts.GetIntelligentAIConfigs()[0].GetProvider().GetAPIKey())
		require.Equal(t, "user-paid-key", consts.GetLightweightAIConfigs()[0].GetProvider().GetAPIKey())
		require.Equal(t, "user-paid-key", consts.GetVisionAIConfigs()[0].GetProvider().GetAPIKey())

		needs, err := yakit.HasBuiltinFreeUserAPIKey(env.db)
		require.NoError(t, err)
		require.False(t, needs)

		// 同一 token 冷却期内再触发：no-op（不会重复请求在线服务）。
		replacedAgain, err := ReplaceBuiltinFreeUserAPIKeyForPinnedModel(context.Background(), status429, updated.GetIntelligentModels()[0])
		require.NoError(t, err)
		require.Empty(t, replacedAgain)
		require.Equal(t, []string{"login-token"}, env.fetchedTokens())

		// 即使换了新 token 绕过冷却，若线上查到的仍是同一个 Key，也是 no-op。
		require.NoError(t, yakit.SetKey(env.db, consts.OnlineLoginTokenKey, "login-token-same-key"))
		replacedSame, err := ReplaceBuiltinFreeUserAPIKeyForPinnedModel(context.Background(), status429, updated.GetIntelligentModels()[0])
		require.NoError(t, err)
		require.Empty(t, replacedSame)
		require.Equal(t, []string{"login-token", "login-token-same-key"}, env.fetchedTokens())

		// 当能查到新的 API Key 时，触发替换并更新全部 aibalance 配置。
		env.setFetchKey("user-newer-key")
		require.NoError(t, yakit.SetKey(env.db, consts.OnlineLoginTokenKey, "login-token-new"))
		replacedNew, err := ReplaceBuiltinFreeUserAPIKeyForPinnedModel(context.Background(), status429, updated.GetIntelligentModels()[0])
		require.NoError(t, err)
		require.Len(t, replacedNew, 3)
		require.Equal(t, []string{"login-token", "login-token-same-key", "login-token-new"}, env.fetchedTokens())

		updatedAgain, err := yakit.GetAIGlobalConfig(env.db)
		require.NoError(t, err)
		require.Equal(t, "user-newer-key", updatedAgain.GetIntelligentModels()[0].GetProvider().GetAPIKey())
		require.Equal(t, "user-newer-key", updatedAgain.GetLightweightModels()[0].GetProvider().GetAPIKey())
		require.Equal(t, "user-newer-key", updatedAgain.GetVisionModels()[0].GetProvider().GetAPIKey())
		require.Equal(t, "own-key", updatedAgain.GetIntelligentModels()[1].GetProvider().GetAPIKey())
		require.Equal(t, "user-newer-key", consts.GetIntelligentAIConfigs()[0].GetProvider().GetAPIKey())
	})
}

// TestEnsureBuiltinFreeUserAPIKeyReplacedFetchFailure 确认换 Key 失败后，
// 主循环的下一轮不会立刻再次请求在线服务（无限重试不能打爆在线接口）。
func TestEnsureBuiltinFreeUserAPIKeyReplacedFetchFailure(t *testing.T) {
	env := newFreeUserKeyTestEnv(t)
	env.seedBuiltinModels(t, "")
	require.NoError(t, yakit.SetKey(env.db, consts.OnlineLoginTokenKey, "login-token"))
	env.setFetchError(utils.Error("online service unavailable"))

	_, err := EnsureBuiltinFreeUserAPIKeyReplaced(context.Background())
	require.Error(t, err)
	require.Len(t, env.fetchedTokens(), 1)

	// 冷却期内再次触发：不再请求，也不再报错。
	replaced, err := EnsureBuiltinFreeUserAPIKeyReplaced(context.Background())
	require.NoError(t, err)
	require.Empty(t, replaced)
	require.Len(t, env.fetchedTokens(), 1, "冷却期内不应重复请求在线服务")
}

// TestFreeUserAPIKeyReplacementRetryChain 用真实 HTTP 走完触发替换前后的两轮请求：
// 第一轮 pin 住 free-user 的请求 429 失败（只有一次请求，wrapper 不自己换 Key），
// 换 Key 后运行时 tier 配置带上线上 Key，用新配置生成的回调第二次请求成功。
func TestFreeUserAPIKeyReplacementRetryChain(t *testing.T) {
	env := newFreeUserKeyTestEnv(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		env.recordAuth(auth)
		if auth == "Bearer free-user" {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-AIBalance-Limit-Kind", "token")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"error":{"message":"free-user token exhausted"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()

	config := env.seedBuiltinModels(t, server.URL+"/v1/chat/completions")
	require.NoError(t, yakit.SetKey(env.db, consts.OnlineLoginTokenKey, "login-token"))

	cfg := newConfig(context.Background())
	require.NoError(t, WithAIAutoRetry(1)(cfg))
	require.NoError(t, WithAIRetryWaitFunc(func(context.Context, time.Duration) error { return nil })(cfg))

	pinned := config.GetIntelligentModels()[0]
	require.True(t, yakit.IsBuiltinFreeUserModel(pinned))
	firstCallback, err := CreateCallbackFromConfigWithExtraOpts(pinned)
	require.NoError(t, err)

	_, err = cfg.wrapper(firstCallback, consts.TierIntelligent)(cfg, NewAIRequest("hello", WithAIRequest_DetachCheckpoint()))
	require.Error(t, err)
	require.True(t, IsAIHTTPStatusCodeError(err, http.StatusTooManyRequests), "loop 依赖 typed 429 判定, got: %v", err)
	require.Equal(t, []string{"Bearer free-user"}, env.authHeaders(), "wrapper 不应自己换 Key 重试")

	replaced, err := ReplaceBuiltinFreeUserAPIKeyForPinnedModel(context.Background(), err, pinned)
	require.NoError(t, err)
	require.Len(t, replaced, 3)

	// 下一轮 loop 会重新 snapshot 到这份运行时配置。
	nextModel := consts.GetIntelligentAIConfigs()[0]
	require.False(t, yakit.IsBuiltinFreeUserModel(nextModel))
	require.Equal(t, "user-paid-key", nextModel.GetProvider().GetAPIKey())
	nextCallback, err := CreateCallbackFromConfigWithExtraOpts(nextModel)
	require.NoError(t, err)

	rsp, err := cfg.wrapper(nextCallback, consts.TierIntelligent)(cfg, NewAIRequest("hello again", WithAIRequest_DetachCheckpoint()))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rsp.GetHTTPStatusCode())
	require.Equal(t, []string{"Bearer free-user", "Bearer user-paid-key"}, env.authHeaders())
}

// TestFreeUserAPIKeyReplacedEvent 确认配置变更事件的内容与脱敏约束。
func TestFreeUserAPIKeyReplacedEvent(t *testing.T) {
	var mu sync.Mutex
	var events []*schema.AiOutputEvent
	emitter := NewEmitter("test-free-user-key", func(e *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, e)
		return e, nil
	})

	pinned := &ypb.AIModelConfig{
		Provider:  &ypb.ThirdPartyApplicationConfig{Type: "aibalance", APIKey: "free-user"},
		ModelName: "free-smart",
	}
	replaced := []FreeUserAPIKeyModel{
		{Provider: "aibalance", Model: "free-smart"},
		{Provider: "aibalance", Model: "free-vision"},
	}
	_, err := EmitFreeUserAPIKeyReplacedEvent(emitter, pinned, replaced)
	require.NoError(t, err)
	emitter.WaitForStream()

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, events, 1)
	require.Equal(t, schema.EVENT_TYPE_AI_API_KEY_REPLACED, events[0].Type)
	require.NotContains(t, string(events[0].Content), "free-user", "事件不能携带 Key 内容")
	require.NotContains(t, string(events[0].Content), "user-paid-key")

	var payload FreeUserAPIKeyReplacedEvent
	require.NoError(t, json.Unmarshal(events[0].Content, &payload))
	require.Equal(t, consts.OnlineLoginTokenKey, payload.Source)
	require.Equal(t, "builtin_free_user_exhausted", payload.Reason)
	require.Equal(t, "aibalance", payload.Provider)
	require.ElementsMatch(t, []string{"free-smart", "free-vision"}, payload.Models)
	require.NotEmpty(t, payload.Message)

	// 没有替换发生时不上报噪音事件。
	before := len(events)
	_, err = EmitFreeUserAPIKeyReplacedEvent(emitter, pinned, nil)
	require.NoError(t, err)
	require.Len(t, events, before)
}
