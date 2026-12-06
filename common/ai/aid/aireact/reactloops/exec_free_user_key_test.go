package reactloops

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// TestReplaceBuiltinFreeUserKeyEmitsEvent 确认主循环在 429 + 内置 free-user
// 触发配置替换后，会向用户发出一条独立的配置变更事件（而不只是 warning 流）。
func TestReplaceBuiltinFreeUserKeyEmitsEvent(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	previousCached := yakit.GetCachedAIGlobalConfig()
	previousTiered := consts.GetTieredAIConfig()
	t.Cleanup(func() {
		yakit.SetCachedAIGlobalConfigForTest(previousCached)
		consts.SetTieredAIConfig(previousTiered)
	})

	db := consts.GetGormProfileDatabase()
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
	require.NoError(t, yakit.SetKey(db, consts.OnlineLoginTokenKey, "user-paid-key"))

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

	mu.Lock()
	var configEvents []*schema.AiOutputEvent
	for _, event := range events {
		if event.Type == schema.EVENT_TYPE_AI_API_KEY_REPLACED {
			configEvents = append(configEvents, event)
		}
	}
	mu.Unlock()
	require.Len(t, configEvents, 1, "changing the AI config must emit exactly one dedicated event")

	var payload aicommon.FreeUserAPIKeyReplacedEvent
	require.NoError(t, json.Unmarshal(configEvents[0].Content, &payload))
	require.Equal(t, consts.OnlineLoginTokenKey, payload.Source)
	require.Equal(t, "aibalance", payload.Provider)
	require.ElementsMatch(t, []string{"free-smart", "free-fast", "free-vision"}, payload.Models)
	require.NotEmpty(t, payload.Message)
	require.NotContains(t, string(configEvents[0].Content), "user-paid-key", "the event must never carry key material")

	// 配置确实已经改了：下一轮 snapshot 不再是 free-user。
	needsFallback, err := yakit.HasBuiltinFreeUserAPIKey(db)
	require.NoError(t, err)
	require.False(t, needsFallback)

	// 非 429 不触发；同一轮 pin 的 free-user 再遇到 429 也不会重复发事件
	// （数据库里已经没有 free-user 可替换了）。
	countConfigEvents := func() int {
		mu.Lock()
		defer mu.Unlock()
		count := 0
		for _, event := range events {
			if event.Type == schema.EVENT_TYPE_AI_API_KEY_REPLACED {
				count++
			}
		}
		return count
	}
	require.Equal(t, 1, countConfigEvents())
	loop.replaceBuiltinFreeUserKey(context.Canceled, input)
	loop.replaceBuiltinFreeUserKey(&aicommon.AIHTTPStatusError{StatusCode: http.StatusInternalServerError}, input)
	loop.replaceBuiltinFreeUserKey(&aicommon.AIHTTPStatusError{StatusCode: http.StatusTooManyRequests}, input)
	emitter.WaitForStream()
	require.Equal(t, 1, countConfigEvents(), "only a real configuration change emits the event")
}
