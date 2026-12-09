package aicommon

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yak/yaklib"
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

const (
	// freeUserKeyFetchTimeout 限制一次在线换 Key 的耗时，避免阻塞主循环。
	freeUserKeyFetchTimeout = 10 * time.Second
	// freeUserKeyFetchCooldown 在换 Key 失败后抑制重复在线请求（主循环是无限重试的）。
	freeUserKeyFetchCooldown = 30 * time.Second
)

var (
	// freeUserKeyDatabase 返回 free-user 替换读写用的数据库。
	// 生产环境是 profile 库；测试可以通过 SetFreeUserKeyDatabaseForTest 注入独立库。
	// 关键词: free-user 替换, 数据库注入, 测试隔离
	freeUserKeyDatabase = func() *gorm.DB { return consts.GetGormProfileDatabase() }

	// fetchAIBalanceAPIKeyWithToken 用前端登录后写入 KV 的 token 换取线上 aibalance
	// API Key。token 只是 Authorization 凭证，不是 Key 本身。
	// 关键词: token-online, 在线换 Key, GetAIApiKeyByOnline
	fetchAIBalanceAPIKeyWithToken = func(ctx context.Context, token string) (string, error) {
		raw, err := yaklib.NewOnlineClient(consts.GetOnlineBaseUrl()).GetAIApiKeyByOnline(ctx, token)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(raw), nil
	}

	freeUserKeyReplaceMu sync.Mutex
	freeUserKeyLastFetch time.Time
)

// OnlineLoginTokenFromKV 读取前端登录后写入配置库的在线账号 token。
// 空字符串表示未登录；它需要先换取 API Key 才能用于 provider 配置。
func OnlineLoginTokenFromKV(db *gorm.DB) string {
	if db == nil {
		return ""
	}
	return strings.TrimSpace(yakit.GetKey(db, consts.OnlineLoginTokenKey))
}

// SetFreeUserKeyDatabaseForTest 让测试用独立数据库验证替换逻辑，
// 不读写进程级 profile 库。返回恢复原行为的函数。仅供测试。
func SetFreeUserKeyDatabaseForTest(db *gorm.DB) (restore func()) {
	previous := freeUserKeyDatabase
	freeUserKeyDatabase = func() *gorm.DB { return db }
	return func() { freeUserKeyDatabase = previous }
}

// SetOnlineAPIKeyFetchForTest 替换在线换 Key 的实现，避免测试访问网络，
// 同时重置失败冷却。返回恢复原行为的函数。仅供测试。
func SetOnlineAPIKeyFetchForTest(fetch func(context.Context, string) (string, error)) (restore func()) {
	freeUserKeyReplaceMu.Lock()
	previousFetch, previousLast := fetchAIBalanceAPIKeyWithToken, freeUserKeyLastFetch
	if fetch != nil {
		fetchAIBalanceAPIKeyWithToken = fetch
	}
	freeUserKeyLastFetch = time.Time{}
	freeUserKeyReplaceMu.Unlock()
	return func() {
		freeUserKeyReplaceMu.Lock()
		fetchAIBalanceAPIKeyWithToken, freeUserKeyLastFetch = previousFetch, previousLast
		freeUserKeyReplaceMu.Unlock()
	}
}

// EnsureBuiltinFreeUserAPIKeyReplaced 把 AI 全局配置里仍为内置 aibalance
// free-user 的模型替换成当前登录账号的线上 Key。
//
// token 来自前端登录后写入 profile KV 的 consts.OnlineLoginTokenKey，
// 通过在线服务换取 API Key（token 不是 Key 本身）。替换完成后再
// ApplyAIGlobalConfig 刷新运行时 tier 配置，调用方（ReAct 主循环）下一次
// 重新解析快照时就会拿到新 Key，因此不需要在 wrapper 里介入重试。
//
// 返回被替换的模型列表；空列表表示没有变化（未登录 / 没有内置免费配置 /
// 换 Key 失败且仍在冷却期 / 已经替换过）。
func EnsureBuiltinFreeUserAPIKeyReplaced(ctx context.Context) (replaced []FreeUserAPIKeyModel, err error) {
	db := freeUserKeyDatabase()
	if db == nil {
		return nil, nil
	}
	cfg, err := yakit.GetAIGlobalConfig(db)
	if err != nil || cfg == nil {
		if err != nil {
			log.Warnf("load ai global config for free-user replacement failed: %v", err)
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

	token := OnlineLoginTokenFromKV(db)
	if token == "" {
		// 未登录 / 前端还没写入 token：保持内置 free-user 不动。
		return nil, nil
	}

	// 串行化同一进程内的换 Key + 读改写，避免并发覆盖配置或重复请求。
	freeUserKeyReplaceMu.Lock()
	defer freeUserKeyReplaceMu.Unlock()
	if !freeUserKeyLastFetch.IsZero() && time.Since(freeUserKeyLastFetch) < freeUserKeyFetchCooldown {
		// 上一轮换 Key 失败过，冷却期内不再打在线服务。
		return nil, nil
	}
	freeUserKeyLastFetch = time.Now()

	if ctx == nil {
		ctx = context.Background()
	}
	fetchCtx, cancel := context.WithTimeout(ctx, freeUserKeyFetchTimeout)
	defer cancel()
	apiKey, err := fetchAIBalanceAPIKeyWithToken(fetchCtx, token)
	if err != nil {
		log.Warnf("fetch online api key for builtin free-user replacement failed: %v", err)
		return nil, err
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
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
	log.Infof("builtin free-user api key replaced with the online key of the login account: %v", replaced)
	return replaced, nil
}

// ReplaceBuiltinFreeUserAPIKeyForPinnedModel 是 ReAct 主循环的触发入口：
// 只有 provider 返回 429 且本轮 pin 住的模型仍是内置 aibalance free-user 时，
// 才换取并应用线上 Key。返回被替换的模型列表，非空表示下一轮请求会用新 Key。
//
// 判定用 pin 住的模型快照，而不是失败的响应头：429 响应上 provider 名字不可靠，
// 而快照同时能确认 provider 类型和内嵌的 API Key。
func ReplaceBuiltinFreeUserAPIKeyForPinnedModel(ctx context.Context, err error, pinnedModel *ypb.AIModelConfig) ([]FreeUserAPIKeyModel, error) {
	if !IsAIHTTPStatusCodeError(err, http.StatusTooManyRequests) {
		return nil, nil
	}
	if !yakit.IsBuiltinFreeUserModel(pinnedModel) {
		return nil, nil
	}
	return EnsureBuiltinFreeUserAPIKeyReplaced(ctx)
}

// NewFreeUserAPIKeyReplacedEvent 组装面向用户的配置变更事件。
func NewFreeUserAPIKeyReplacedEvent(pinnedModel *ypb.AIModelConfig, replaced []FreeUserAPIKeyModel) *FreeUserAPIKeyReplacedEvent {
	event := &FreeUserAPIKeyReplacedEvent{
		Source:  consts.OnlineLoginTokenKey,
		Reason:  "builtin_free_user_exhausted",
		Models:  make([]string, 0, len(replaced)),
		Message: "内置免费额度已用尽，系统已自动切换为当前登录账号的线上 Key，下一轮请求将使用新 Key",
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
