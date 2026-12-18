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
	freeUserKeyLastToken string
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
	previousFetch, previousLast, previousToken := fetchAIBalanceAPIKeyWithToken, freeUserKeyLastFetch, freeUserKeyLastToken
	if fetch != nil {
		fetchAIBalanceAPIKeyWithToken = fetch
	}
	freeUserKeyLastFetch = time.Time{}
	freeUserKeyLastToken = ""
	freeUserKeyReplaceMu.Unlock()
	return func() {
		freeUserKeyReplaceMu.Lock()
		fetchAIBalanceAPIKeyWithToken, freeUserKeyLastFetch, freeUserKeyLastToken = previousFetch, previousLast, previousToken
		freeUserKeyReplaceMu.Unlock()
	}
}

func hasAIBalanceModel(cfg *ypb.AIGlobalConfig) bool {
	if cfg == nil {
		return false
	}
	for _, models := range [][]*ypb.AIModelConfig{
		cfg.GetIntelligentModels(),
		cfg.GetLightweightModels(),
		cfg.GetVisionModels(),
	} {
		for _, model := range models {
			if yakit.IsAIBalanceModel(model) {
				return true
			}
		}
	}
	return false
}

// EnsureBuiltinFreeUserAPIKeyReplaced 把 AI 全局配置里所有 aibalance 类型的模型
// 替换为当前登录账号的线上 Key（仅在查到的线上 Key 与现有配置不同时写入）。
//
// token 来自前端登录后写入 profile KV 的 consts.OnlineLoginTokenKey，
// 通过在线服务换取 API Key（token 不是 Key 本身）。替换完成后再
// ApplyAIGlobalConfig 刷新运行时 tier 配置，调用方（ReAct 主循环）下一次
// 重新解析快照时就会拿到新 Key，因此不需要在 wrapper 里介入重试。
//
// 返回实际被替换的模型列表；空列表表示没有变化（未登录 / 没有 aibalance 配置 /
// 同一 token 仍在冷却期 / 在线查到的 Key 与现有配置一致）。
func EnsureBuiltinFreeUserAPIKeyReplaced(ctx context.Context) (replaced []FreeUserAPIKeyModel, err error) {
	db := freeUserKeyDatabase()
	if db == nil {
		return nil, nil
	}
	cfg, err := yakit.GetAIGlobalConfig(db)
	if err != nil || cfg == nil {
		if err != nil {
			log.Warnf("load ai global config for aibalance key replacement failed: %v", err)
		}
		return nil, err
	}
	if !hasAIBalanceModel(cfg) {
		return nil, nil
	}

	token := OnlineLoginTokenFromKV(db)
	if token == "" {
		// 未登录 / 前端还没写入 token：保持现有配置不动。
		return nil, nil
	}

	// 串行化同一进程内的换 Key + 读改写，避免并发覆盖配置或重复请求。
	freeUserKeyReplaceMu.Lock()
	defer freeUserKeyReplaceMu.Unlock()
	if token == freeUserKeyLastToken && !freeUserKeyLastFetch.IsZero() && time.Since(freeUserKeyLastFetch) < freeUserKeyFetchCooldown {
		// 同一登录 token 在冷却期内不再重复打在线服务；若前端写入了新 token 则立即允许换取。
		return nil, nil
	}
	freeUserKeyLastFetch = time.Now()
	freeUserKeyLastToken = token

	if ctx == nil {
		ctx = context.Background()
	}
	fetchCtx, cancel := context.WithTimeout(ctx, freeUserKeyFetchTimeout)
	defer cancel()
	apiKey, err := fetchAIBalanceAPIKeyWithToken(fetchCtx, token)
	if err != nil {
		log.Warnf("fetch online api key for aibalance replacement failed: %v", err)
		return nil, err
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, nil
	}

	changedModels, err := yakit.ReplaceAIBalanceAPIKey(db, apiKey)
	if err != nil {
		log.Warnf("replace aibalance api key failed: %v", err)
		return nil, err
	}
	if len(changedModels) == 0 {
		return nil, nil
	}
	replaced = make([]FreeUserAPIKeyModel, 0, len(changedModels))
	for _, model := range changedModels {
		replaced = append(replaced, FreeUserAPIKeyModel{
			Provider: model.GetProvider().GetType(),
			Model:    model.GetModelName(),
		})
	}
	log.Infof("aibalance api key replaced with the online key of the login account: %v", replaced)
	return replaced, nil
}

func shouldAttemptAIBalanceAPIKeyReplacement(err error, pinnedModel *ypb.AIModelConfig) bool {
	if !yakit.IsAIBalanceModel(pinnedModel) {
		return false
	}
	return IsAIHTTPStatusCodeError(err, http.StatusTooManyRequests) ||
		IsAIHTTPStatusCodeError(err, http.StatusUnauthorized) ||
		IsAIHTTPStatusCodeError(err, http.StatusPaymentRequired) ||
		IsAIHTTPStatusCodeError(err, http.StatusForbidden)
}

// ReplaceBuiltinFreeUserAPIKeyForPinnedModel 是 ReAct 主循环的触发入口：
// 当本轮 pin 住的模型是 aibalance 且 provider 返回 429/401/402/403 时，
// 尝试用登录 token 查取线上 Key；仅在查到与当前配置不同的新 API Key 时
// 替换全部 aibalance 配置。返回被替换的模型列表，非空表示下一轮请求会用新 Key。
//
// 判定用 pin 住的模型快照，而不是失败的响应头：错误响应上 provider 名字不可靠，
// 而快照能准确确认 provider 类型。
func ReplaceBuiltinFreeUserAPIKeyForPinnedModel(ctx context.Context, err error, pinnedModel *ypb.AIModelConfig) ([]FreeUserAPIKeyModel, error) {
	if !shouldAttemptAIBalanceAPIKeyReplacement(err, pinnedModel) {
		return nil, nil
	}
	return EnsureBuiltinFreeUserAPIKeyReplaced(ctx)
}

// NewFreeUserAPIKeyReplacedEvent 组装面向用户的配置变更事件。
func NewFreeUserAPIKeyReplacedEvent(pinnedModel *ypb.AIModelConfig, replaced []FreeUserAPIKeyModel) *FreeUserAPIKeyReplacedEvent {
	reason := "aibalance_api_key_updated"
	message := "检测到当前登录账号有新的线上 Key，系统已自动更新 aibalance 配置，下一轮请求将使用新 Key"
	if yakit.IsBuiltinFreeUserModel(pinnedModel) {
		reason = "builtin_free_user_exhausted"
		message = "内置免费额度已用尽，系统已自动切换为当前登录账号的线上 Key，下一轮请求将使用新 Key"
	}
	event := &FreeUserAPIKeyReplacedEvent{
		Source:  consts.OnlineLoginTokenKey,
		Reason:  reason,
		Models:  make([]string, 0, len(replaced)),
		Message: message,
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
