package aicommon

import (
	"net/http"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// FreeUserAPIKeyModel 描述一个被替换掉内置 free-user Key 的模型。
type FreeUserAPIKeyModel struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// FreeUserAPIKeyReplacedEvent 是 EVENT_TYPE_AI_API_KEY_REPLACED 的事件体。
// 它只描述"改了什么"，不携带任何 Key 内容。
type FreeUserAPIKeyReplacedEvent struct {
	// Source 是线上 Key 的来源 KV key (consts.OnlineLoginTokenKey)。
	Source string `json:"source"`
	// Reason 是触发原因 (builtin_free_user_exhausted)。
	Reason string `json:"reason"`
	// Provider 是触发本次替换的 provider 类型。
	Provider string `json:"provider"`
	// Models 是被替换掉的模型名，便于用户确认影响范围。
	Models []string `json:"models"`
	// Message 是面向用户的说明文案。
	Message string `json:"message"`
}

// loadStoredOnlineAPIKey 读取前端写入 profile 库的线上 Key。
var loadStoredOnlineAPIKey = func() string {
	return strings.TrimSpace(yakit.Get(consts.OnlineLoginTokenKey))
}

var replaceFreeUserAPIKeyMu sync.Mutex

// EnsureBuiltinFreeUserAPIKeyReplaced 把 AI 全局配置里仍为内置 aibalance
// free-user 的模型替换成前端已写入 KV 的线上 Key。
//
// 它只做一次数据库读改写 + ApplyAIGlobalConfig，不发起任何网络请求：
// 调用方（ReAct 主循环）下一次重新解析 tier/快照时自然拿到新 Key，
// 因此不需要在 wrapper 里介入重试。
//
// 返回被替换的模型列表；空列表表示没有变化（未登录 / 已替换过 / 无免费配置）。
func EnsureBuiltinFreeUserAPIKeyReplaced() (replaced []FreeUserAPIKeyModel, err error) {
	apiKey := loadStoredOnlineAPIKey()
	if apiKey == "" {
		// 未登录 / 前端还没写入 Key：保持内置 free-user 不动。
		return nil, nil
	}
	db := consts.GetGormProfileDatabase()
	// 串行化同一进程内的并发替换，避免多次读改写互相覆盖。
	replaceFreeUserAPIKeyMu.Lock()
	defer replaceFreeUserAPIKeyMu.Unlock()
	cfg, err := yakit.GetAIGlobalConfig(db)
	if err != nil || cfg == nil {
		if err != nil {
			log.Warnf("check builtin free-user api key failed: %v", err)
		}
		return nil, err
	}
	for _, models := range [][]*ypb.AIModelConfig{
		cfg.GetIntelligentModels(),
		cfg.GetLightweightModels(),
		cfg.GetVisionModels(),
	} {
		for _, model := range models {
			if !yakit.IsBuiltinFreeUserModel(model) {
				continue
			}
			replaced = append(replaced, FreeUserAPIKeyModel{
				Provider: model.GetProvider().GetType(),
				Model:    model.GetModelName(),
			})
		}
	}
	if len(replaced) == 0 {
		return nil, nil
	}
	changed, err := yakit.ReplaceBuiltinFreeUserAPIKey(db, apiKey)
	if err != nil {
		log.Warnf("replace builtin free-user api key failed: %v", err)
		return nil, err
	}
	if !changed {
		return nil, nil
	}
	log.Infof("builtin free-user api key replaced with the stored online key: %v", replaced)
	return replaced, nil
}

// ReplaceBuiltinFreeUserAPIKeyForPinnedModel 是 ReAct 主循环的触发入口：
// 只有 provider 返回 429 且本轮 pin 住的模型仍是内置 aibalance free-user 时，
// 才把配置换成线上 Key。返回被替换的模型列表，非空表示下一轮请求会用新 Key。
//
// 判定用 pin 住的模型快照，而不是失败的响应头：429 响应上 provider 名字不可靠，
// 而快照同时能确认 provider 类型和内嵌的 API Key。
func ReplaceBuiltinFreeUserAPIKeyForPinnedModel(err error, pinnedModel *ypb.AIModelConfig) ([]FreeUserAPIKeyModel, error) {
	if !IsAIHTTPStatusCodeError(err, http.StatusTooManyRequests) {
		return nil, nil
	}
	if !yakit.IsBuiltinFreeUserModel(pinnedModel) {
		return nil, nil
	}
	return EnsureBuiltinFreeUserAPIKeyReplaced()
}

// NewFreeUserAPIKeyReplacedEvent 组装面向用户的配置变更事件。
func NewFreeUserAPIKeyReplacedEvent(pinnedModel *ypb.AIModelConfig, replaced []FreeUserAPIKeyModel) *FreeUserAPIKeyReplacedEvent {
	event := &FreeUserAPIKeyReplacedEvent{
		Source:  consts.OnlineLoginTokenKey,
		Reason:  "builtin_free_user_exhausted",
		Models:  make([]string, 0, len(replaced)),
		Message: "内置免费额度已用尽，系统已自动把 AI 模型配置切换为当前登录账号的线上 Key，下一轮请求将使用新 Key",
	}
	if pinnedModel != nil && pinnedModel.GetProvider() != nil {
		event.Provider = pinnedModel.GetProvider().GetType()
	}
	for _, model := range replaced {
		if model.Provider != "" {
			event.Provider = model.Provider
		}
		if model.Model != "" {
			event.Models = append(event.Models, model.Model)
		}
	}
	return event
}

// EmitFreeUserAPIKeyReplacedEvent 把配置变更事件推给前端，让用户知道
// 系统动过 AI 设置。emitter 为空时是 no-op。
func EmitFreeUserAPIKeyReplacedEvent(emitter *Emitter, pinnedModel *ypb.AIModelConfig, replaced []FreeUserAPIKeyModel) (*schema.AiOutputEvent, error) {
	if emitter == nil || len(replaced) == 0 {
		return nil, nil
	}
	return emitter.EmitJSON(schema.EVENT_TYPE_AI_API_KEY_REPLACED, "system",
		NewFreeUserAPIKeyReplacedEvent(pinnedModel, replaced))
}
