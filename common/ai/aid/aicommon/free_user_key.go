package aicommon

import (
	"context"
	"errors"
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

// IsAPIKeyRelatedAIError 判断 AI 请求错误是否为 API Key 相关问题：
//   - 401 / 403：Key 无效、过期、被禁用或无权限；
//   - 402：Key 对应账户余额/计费不足；
//   - 429：额度/Token 耗尽类 429（排除已走完频率限流重试预算或明确 RPM/QPS 频率限流的 429）；
//   - 400：仅当错误文案明确指出 invalid api key 时。
func IsAPIKeyRelatedAIError(err error) bool {
	if err == nil {
		return false
	}
	var statusErr *AIHTTPStatusError
	if !errors.As(err, &statusErr) {
		return false
	}
	switch statusErr.StatusCode {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden:
		return true
	case http.StatusTooManyRequests:
		if is429RetryBudgetExhausted(err) {
			return false
		}
		msg := strings.ToLower(strings.TrimSpace(statusErr.Message))
		if msg != "" && isPureRateFrequency429Message(msg) {
			return false
		}
		return true
	case http.StatusBadRequest:
		msg := strings.ToLower(strings.TrimSpace(statusErr.Message))
		return msg != "" && containsAny(msg,
			"invalid_api_key",
			"invalid api key",
			"api key not valid",
			"api_key_invalid",
			"incorrect api key",
			"invalid apikey",
		)
	default:
		return false
	}
}

func isPureRateFrequency429Message(lowerMsg string) bool {
	if containsAny(lowerMsg,
		"quota",
		"token exhausted",
		"token limit",
		"daily token",
		"balance",
		"credit",
		"free-user",
		"额度",
		"余额",
		"欠费",
	) {
		return false
	}
	return containsAny(lowerMsg,
		"per minute",
		"per second",
		"requests per",
		"tokens per",
		"rpm",
		"tpm",
		"qps",
		"rate_limit",
		"rate limit",
	)
}

// ReplaceBuiltinFreeUserAPIKeyForPinnedModel 是 ReAct 主循环的触发入口，严格按 4 步执行：
//  1. 检查本次使用的模型配置（pinnedModel）是否为 aibalance；
//  2. 检查错误是否为 API Key 相关问题；
//  3. 用登录 token 获取线上 API Key，检查是否存在不同于当前模型配置的新 API Key；
//  4. 在数据库全局配置中找到当前使用的这一个模型配置并替换其 API Key，同步刷新运行时配置。
//
// 返回被替换的模型列表，非空表示下一轮请求会使用新 Key。
func ReplaceBuiltinFreeUserAPIKeyForPinnedModel(ctx context.Context, err error, pinnedModel *ypb.AIModelConfig) ([]FreeUserAPIKeyModel, error) {
	// 1. 先检查本次使用的模型的配置，是不是 aibalance
	if !yakit.IsAIBalanceModel(pinnedModel) {
		return nil, nil
	}

	// 2. 检查什么错误，是 apikey 相关的问题再触发
	if !IsAPIKeyRelatedAIError(err) {
		return nil, nil
	}

	// 3. 获取 apikey，检查是否有新的 apikey，如果有才能触发
	db := freeUserKeyDatabase()
	if db == nil {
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
	newAPIKey, fetchErr := fetchAIBalanceAPIKeyWithToken(fetchCtx, token)
	if fetchErr != nil {
		log.Warnf("fetch online api key for aibalance replacement failed: %v", fetchErr)
		return nil, fetchErr
	}
	newAPIKey = strings.TrimSpace(newAPIKey)
	currentAPIKey := strings.TrimSpace(pinnedModel.GetProvider().GetAPIKey())
	if !yakit.IsValidReplacementAIBalanceAPIKey(newAPIKey) || newAPIKey == currentAPIKey {
		return nil, nil
	}

	// 4. 找到当前使用的模型的配置在数据库里，替换 apikey
	updatedModel, replaceErr := yakit.ReplaceAIBalanceModelAPIKey(db, pinnedModel, newAPIKey)
	if replaceErr != nil {
		log.Warnf("replace aibalance model api key failed: %v", replaceErr)
		return nil, replaceErr
	}
	if updatedModel == nil {
		return nil, nil
	}

	replaced := []FreeUserAPIKeyModel{{
		Provider: updatedModel.GetProvider().GetType(),
		Model:    updatedModel.GetModelName(),
	}}
	log.Infof("aibalance model api key replaced with the online key of the login account: %v", replaced)
	return replaced, nil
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
