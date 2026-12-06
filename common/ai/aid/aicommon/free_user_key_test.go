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
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// TestFreeUserKeyReplacementLoopContract 覆盖 ReAct 主循环依赖的完整契约：
//
//  1. pin 住的模型仍是内置 free-user，请求 429 失败，且所有重试都带 free-user
//     （wrapper 不再自己换 Key）；
//  2. 循环拿到 typed 429 错误 → ReplaceBuiltinFreeUserAPIKeyForPinnedModel
//     把配置换成 KV(token-online) 里的线上 Key；
//  3. 下一轮重新 snapshot 自然拿到新 Key，请求成功。
func TestFreeUserKeyReplacementLoopContract(t *testing.T) {
	yakit.GuardConfigurationForTest(t)

	previousCached := yakit.GetCachedAIGlobalConfig()
	previousTiered := consts.GetTieredAIConfig()
	t.Cleanup(func() {
		yakit.SetCachedAIGlobalConfigForTest(previousCached)
		consts.SetTieredAIConfig(previousTiered)
	})

	var mu sync.Mutex
	var authHeaders []string
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		mu.Lock()
		authHeaders = append(authHeaders, auth)
		mu.Unlock()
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
	defer aiServer.Close()

	db := consts.GetGormProfileDatabase()
	freeUserModel := func(name string) *ypb.AIModelConfig {
		return &ypb.AIModelConfig{
			Provider: &ypb.ThirdPartyApplicationConfig{
				Type:    "aibalance",
				APIKey:  "free-user",
				BaseURL: aiServer.URL + "/v1/chat/completions",
			},
			ModelName: name,
		}
	}
	normalized, err := yakit.SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		Enabled:           true,
		RoutingPolicy:     "balance",
		IntelligentModels: []*ypb.AIModelConfig{freeUserModel("free-smart")},
		LightweightModels: []*ypb.AIModelConfig{freeUserModel("free-fast")},
		VisionModels:      []*ypb.AIModelConfig{freeUserModel("free-vision")},
	})
	require.NoError(t, err)
	require.NoError(t, yakit.ApplyAIGlobalConfig(db, normalized))
	require.NoError(t, yakit.SetKey(db, consts.OnlineLoginTokenKey, "user-paid-key"))

	config := NewConfig(context.Background(),
		WithDisableAutoSkills(true),
		WithDisableCreateDBRuntime(true),
	)
	// 让 wrapper 内部的 429 退避等待立即返回，只验证链路语义。
	require.NoError(t, WithAIRetryWaitFunc(func(context.Context, time.Duration) error { return nil })(config))

	snapshot := config.SnapshotPrimaryModelConfig()
	require.NotNil(t, snapshot)
	require.True(t, yakit.IsBuiltinFreeUserModel(snapshot))

	binding, err := config.GeneratePrimaryAICallback(snapshot)
	require.NoError(t, err)
	require.NotNil(t, binding.Callback)

	_, err = binding.Callback(config, NewAIRequest("hello", WithAIRequest_DetachCheckpoint()))
	require.Error(t, err)
	require.True(t, IsAIHTTPStatusCodeError(err, http.StatusTooManyRequests),
		"the loop-level trigger needs a typed 429 error, got: %v", err)

	mu.Lock()
	firstRound := append([]string(nil), authHeaders...)
	mu.Unlock()
	require.NotEmpty(t, firstRound)
	for _, auth := range firstRound {
		require.Equal(t, "Bearer free-user", auth,
			"the wrapper must not swap the key on its own; the loop owns that decision")
	}
	require.True(t, yakit.IsBuiltinFreeUserModel(config.SnapshotPrimaryModelConfig()),
		"the failed round must not silently rewrite the pinned route")

	replaced, err := ReplaceBuiltinFreeUserAPIKeyForPinnedModel(err, snapshot)
	require.NoError(t, err)
	require.Len(t, replaced, 3, "429 on a pinned free-user route must trigger the replacement")
	var replacedNames []string
	for _, model := range replaced {
		require.Equal(t, "aibalance", model.Provider)
		replacedNames = append(replacedNames, model.Model)
	}
	require.ElementsMatch(t, []string{"free-smart", "free-fast", "free-vision"}, replacedNames)

	updated, err := yakit.GetAIGlobalConfig(db)
	require.NoError(t, err)
	var models []*ypb.AIModelConfig
	models = append(models, updated.GetIntelligentModels()...)
	models = append(models, updated.GetLightweightModels()...)
	models = append(models, updated.GetVisionModels()...)
	require.Len(t, models, 3)
	for _, model := range models {
		require.Equal(t, "user-paid-key", model.GetProvider().GetAPIKey())
	}
	needsFallback, err := yakit.HasBuiltinFreeUserAPIKey(db)
	require.NoError(t, err)
	require.False(t, needsFallback)

	// 下一轮：重新 snapshot + 重新生成回调，必须直接带新 Key。
	next := config.SnapshotPrimaryModelConfig()
	require.NotNil(t, next)
	require.False(t, yakit.IsBuiltinFreeUserModel(next))
	nextBinding, err := config.GeneratePrimaryAICallback(next)
	require.NoError(t, err)
	rsp, err := nextBinding.Callback(config, NewAIRequest("hello again", WithAIRequest_DetachCheckpoint()))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rsp.GetHTTPStatusCode())

	mu.Lock()
	lastAuth := authHeaders[len(authHeaders)-1]
	mu.Unlock()
	require.Equal(t, "Bearer user-paid-key", lastAuth)
}

// TestReplaceBuiltinFreeUserAPIKeyForPinnedModelGates 确认触发条件：
// 必须是 typed 429 + pin 的模型是 aibalance free-user + KV 里确实有线上 Key。
func TestReplaceBuiltinFreeUserAPIKeyForPinnedModelGates(t *testing.T) {
	yakit.GuardConfigurationForTest(t)

	previousCached := yakit.GetCachedAIGlobalConfig()
	previousTiered := consts.GetTieredAIConfig()
	t.Cleanup(func() {
		yakit.SetCachedAIGlobalConfigForTest(previousCached)
		consts.SetTieredAIConfig(previousTiered)
	})

	db := consts.GetGormProfileDatabase()
	freeUserModel := &ypb.AIModelConfig{
		Provider:  &ypb.ThirdPartyApplicationConfig{Type: "aibalance", APIKey: "free-user"},
		ModelName: "free-smart",
	}
	ownKeyModel := &ypb.AIModelConfig{
		Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai", APIKey: "own-key"},
		ModelName: "gpt-x",
	}
	normalized, err := yakit.SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		Enabled:           true,
		RoutingPolicy:     "balance",
		IntelligentModels: []*ypb.AIModelConfig{freeUserModel},
		LightweightModels: []*ypb.AIModelConfig{ownKeyModel},
		VisionModels:      []*ypb.AIModelConfig{freeUserModel},
	})
	require.NoError(t, err)
	require.NoError(t, yakit.ApplyAIGlobalConfig(db, normalized))

	freeUserSnapshot, err := yakit.GetAIGlobalConfig(db)
	require.NoError(t, err)
	freeUserModel = freeUserSnapshot.GetIntelligentModels()[0]
	ownKeyModel = freeUserSnapshot.GetLightweightModels()[0]

	status429 := &AIHTTPStatusError{StatusCode: http.StatusTooManyRequests, Message: "token exhausted"}
	status500 := &AIHTTPStatusError{StatusCode: http.StatusInternalServerError, Message: "boom"}

	t.Run("no stored online key", func(t *testing.T) {
		require.NoError(t, yakit.SetKey(db, consts.OnlineLoginTokenKey, ""))
		replaced, err := ReplaceBuiltinFreeUserAPIKeyForPinnedModel(status429, freeUserModel)
		require.NoError(t, err)
		require.Empty(t, replaced)
	})

	require.NoError(t, yakit.SetKey(db, consts.OnlineLoginTokenKey, "user-paid-key"))

	for _, tc := range []struct {
		name  string
		err   error
		model *ypb.AIModelConfig
	}{
		{"network error", utils.Error("dial tcp: timeout"), freeUserModel},
		{"500 error", status500, freeUserModel},
		{"pinned route is not free-user", status429, ownKeyModel},
		{"pinned route is nil", status429, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replaced, err := ReplaceBuiltinFreeUserAPIKeyForPinnedModel(tc.err, tc.model)
			require.NoError(t, err)
			require.Empty(t, replaced)
		})
	}

	needsFallback, err := yakit.HasBuiltinFreeUserAPIKey(db)
	require.NoError(t, err)
	require.True(t, needsFallback, "gated cases must not touch the configuration")

	// 包装过的 429 也要能被识别（wrapper/transaction 都会再包一层）。
	wrapped := utils.Wrap(status429, "max retry count[3] reached in transaction")
	replaced, err := ReplaceBuiltinFreeUserAPIKeyForPinnedModel(wrapped, freeUserModel)
	require.NoError(t, err)
	require.Len(t, replaced, 2, "intelligent + vision tiers still hold the builtin key")

	needsFallback, err = yakit.HasBuiltinFreeUserAPIKey(db)
	require.NoError(t, err)
	require.False(t, needsFallback)

	// 再触发一次：配置已无 free-user，不应重复改写。
	needsFallback, err = yakit.HasBuiltinFreeUserAPIKey(db)
	require.NoError(t, err)
	require.False(t, needsFallback)
	replaced, err = ReplaceBuiltinFreeUserAPIKeyForPinnedModel(status429, freeUserModel)
	require.NoError(t, err)
	require.Empty(t, replaced, "free-user is gone, nothing left to replace")
}

// TestFreeUserAPIKeyReplacedEvent 确认配置变更会以一个独立事件告诉用户，
// 并且事件体不携带任何 Key 内容。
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
	require.NotContains(t, string(events[0].Content), "free-user", "the event must not leak key material")

	var payload FreeUserAPIKeyReplacedEvent
	require.NoError(t, json.Unmarshal(events[0].Content, &payload))
	require.Equal(t, consts.OnlineLoginTokenKey, payload.Source)
	require.Equal(t, "builtin_free_user_exhausted", payload.Reason)
	require.Equal(t, "aibalance", payload.Provider)
	require.Equal(t, []string{"free-smart", "free-vision"}, payload.Models)
	require.NotEmpty(t, payload.Message)

	// 没有替换发生时不上报噪音事件。
	before := len(events)
	_, err = EmitFreeUserAPIKeyReplacedEvent(emitter, pinned, nil)
	require.NoError(t, err)
	require.Len(t, events, before)
}
