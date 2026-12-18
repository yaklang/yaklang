package aicommon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/log"
)

// 429 处理设计
//
// 本文件处理所有 AI 请求返回的 HTTP 429 响应，兼容 AIBalance 网关和直连
// 第三方提供商（OpenAI/Anthropic/Azure 等）两种场景。
//
// 设计原则：以标准 HTTP 信号为主、明确的额度/余额耗尽信号为辅，避免将
// 缺失 Retry-After（RFC 6585 §4 规定该头可选）的普通第三方限流误判为额度耗尽：
//
//   - Retry-After >= 3600：额度到次日才恢复（如 AIBalance daily_token/free_ip），
//     明确不可重试，立即通知 quota_exceeded 并退出，不等待。
//   - 0 < Retry-After < 3600：明确限流/过载类，可按 Retry-After 有上限退避重试。
//   - 无 Retry-After，但响应头/响应体带有明确的额度/余额耗尽信号（如 AIBalance
//     token/api_user_token/daily_token/free_ip、quota_state=*exhausted*、
//     insufficient_quota/token_limit_exceeded/free-models-per-day/余额不足等）：
//     明确不可重试，立即通知 quota_exceeded 并退出，不等待。
//   - 无 Retry-After 且无明确额度耗尽信号的普通 429：按限流类（rate_limited）
//     走短退避 + 有总次数与总时长上限的重试。
//   - error.message：响应体 JSON 的 error.message 字段，兼容 OpenAI /
//     Anthropic / AIBalance 三种格式。直接展示服务端返回的原始文案。
//   - X-AIBalance-Limit-Kind 响应头：AIBalance 的稳定限流标识，用于日志记录、
//     明确额度类识别和旧版队列头兼容。
//
// 返回值 (is429, shouldRetry, ctxDone)：
//   - is429:       是否检测到 429
//   - shouldRetry: 该 429 是否应该重试（频率限流/过载类=true，额度耗尽类=false）
//   - ctxDone:     context 在等待期间是否被取消

// aibalance429Body 是 429 响应体 JSON 的最小子集，仅解析客户端所需的通用字段。
// 该结构兼容 OpenAI / Anthropic / AIBalance 三种 error 格式，因为它们都用
// error.message 承载错误描述。AIBalance 专有的动态字段也一并列出，供日志和
// 未来扩展使用。
type aibalance429Body struct {
	Error struct {
		Message           string          `json:"message"`
		Type              string          `json:"type"`
		LimitKind         string          `json:"limit_kind"`
		LimitKindZh       string          `json:"limit_kind_zh"`
		Code              json.RawMessage `json:"code"`
		Notice            string          `json:"notice"`
		Reason            string          `json:"reason"`
		QuotaState        string          `json:"quota_state"`
		QuotaInitialized  *bool           `json:"quota_initialized"`
		Bucket            string          `json:"bucket"`
		Model             string          `json:"model"`
		TokensUsed        int64           `json:"tokens_used"`
		TokensLimit       int64           `json:"tokens_limit"`
		ExceededKind      string          `json:"exceeded_kind"`
		QueueLength       int64           `json:"queue_length"`
		RetryAfter        int64           `json:"retry_after"`
		UpstreamLastError string          `json:"upstream_last_error"`
	} `json:"error"`
}

// parse429Body 解析 429 响应体为结构化错误信息。解析失败时返回 nil。
func parse429Body(rsp *AIResponse) *aibalance429Body {
	if rsp == nil {
		return nil
	}
	var parsed aibalance429Body
	if err := json.Unmarshal(decodeAIHTTPErrorBody(rsp), &parsed); err != nil {
		return nil
	}
	return &parsed
}

// 429 通知类型枚举（英文稳定标识，作为 notify 事件的 NodeId / type，
// 由 schema.NodeIdAndTypeToI18n 翻译为 NodeIdVerbose 供前端 i18n 展示）。
const (
	// notify429TypeRateLimited 表示频率限流/过载类 429，可重试。
	notify429TypeRateLimited = "rate_limited"
	// notify429TypeQuotaExceeded 表示额度耗尽类 429，不可重试。
	notify429TypeQuotaExceeded = "quota_exceeded"

	// 可重试 429 的总次数与总等待时间上限：
	//   - 明确携带合理 Retry-After（<3600）或旧版队列头（P2）：最多重试 10 次、累计等待 ≤ 10 分钟，
	//     既允许跨过较长的服务端排队/限流窗口，又杜绝无限循环。
	//   - 无 Retry-After 且无明确耗尽信号的普通 429（P4）：最多重试 4 次、累计等待 ≤ 90 秒，
	//     在保留第三方临时限流恢复机会的同时严格收敛等待成本。
	defaultMax429ExplicitRetryAfterRetries   = 10
	defaultMax429ExplicitRetryAfterTotalWait = 10 * time.Minute
	defaultMax429AmbiguousRetries            = 4
	defaultMax429AmbiguousTotalWait          = 90 * time.Second
)

// rateLimit429ExhaustedError 标记单层已经耗尽可重试 429 的重试预算，
// 避免 wrapper 耗尽预算返回后 transaction 层再次放大重试次数。
type rateLimit429ExhaustedError struct {
	err error
}

func (e *rateLimit429ExhaustedError) Error() string {
	if e == nil || e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e *rateLimit429ExhaustedError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

func wrap429RetryBudgetExhausted(err error) error {
	if err == nil {
		return nil
	}
	return &rateLimit429ExhaustedError{err: err}
}

func is429RetryBudgetExhausted(err error) bool {
	var exhausted *rateLimit429ExhaustedError
	return errors.As(err, &exhausted)
}

type rateLimit429Decision struct {
	notifyType       string
	shouldRetry      bool
	waitSec          int
	explicitCooldown bool
}

func parse429ErrorCode(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	return strings.Trim(trimmed, `"`)
}

func extract429ErrorDetailText(rsp *AIResponse, body *aibalance429Body) string {
	var textParts []string
	if body != nil && strings.TrimSpace(body.Error.Message) != "" {
		textParts = append(textParts, body.Error.Message)
	}
	if rsp != nil {
		if rawBody := decodeAIHTTPErrorBody(rsp); len(rawBody) > 0 {
			textParts = append(textParts, string(rawBody))
		}
	}
	if len(textParts) == 0 {
		return ""
	}
	return strings.ToLower(strings.Join(textParts, " "))
}

// isStrongQuotaExhausted429 判断 429 响应是否携带明确的余额/额度耗尽信号（P1）。
// 优先级高于合理 Retry-After（< 3600）：例如日额度在临近释放时段可能带 Retry-After: 1800，
// 或网关给 insufficient_quota 附带 Retry-After: 5，这些均应立即退出，不应重试。
// 宽泛的英文 "quota exceeded"（例如 Gemini 的 RPM 限流文案）不在此列，交由 P2/P3 分流。
func isStrongQuotaExhausted429(rsp *AIResponse, body *aibalance429Body, limitKind string) bool {
	lk := strings.ToLower(strings.TrimSpace(limitKind))
	switch lk {
	case "token", "api_user_token", "daily_token", "daily_token_quota", "free_ip", "free_ip_quota",
		"quota", "balance", "credit", "billing":
		return true
	}
	if lk != "" && containsAny(lk, "quota", "balance", "credit", "billing") {
		return true
	}

	quotaCodeMarkers := []string{
		"insufficient_quota",
		"quota_exceeded",
		"quota_exhausted",
		"daily_quota_exhausted",
		"token_limit_exceeded",
		"daily_token_limit_exceeded",
		"billing_hard_limit_reached",
		"billing_not_active",
		"payment_required",
		"insufficient_balance",
		"insufficient_credit",
		"credit_balance_too_low",
		"account_deactivated",
	}

	if body != nil {
		qs := strings.ToLower(strings.TrimSpace(body.Error.QuotaState))
		if qs != "" && containsAny(qs, "exhausted", "exceeded", "depleted") {
			return true
		}
		for _, field := range []string{
			body.Error.Type,
			parse429ErrorCode(body.Error.Code),
			body.Error.Reason,
			body.Error.ExceededKind,
		} {
			f := strings.ToLower(strings.TrimSpace(field))
			if f != "" && containsAny(f, quotaCodeMarkers...) {
				return true
			}
		}
	}

	detail := extract429ErrorDetailText(rsp, body)
	if detail == "" {
		return false
	}
	strongQuotaMessageMarkers := []string{
		"insufficient_quota",
		"insufficient quota",
		"exceeded your current quota",
		"daily quota",
		"free-models-per-day",
		"token exhausted",
		"token limit exceeded",
		"daily token exceeded",
		"insufficient balance",
		"insufficient credit",
		"credit balance",
		"payment required",
		"billing hard limit",
		"check your plan and billing",
		"额度已用光",
		"额度耗尽",
		"额度不足",
		"额度已用尽",
		"日限额已满",
		"余额不足",
		"欠费",
	}
	return containsAny(detail, strongQuotaMessageMarkers...)
}

// isSoftQuotaExhaustedMessage429 判断无 Retry-After 时的宽泛额度耗尽文案（P3），
// 同时排除明确的每分钟/每秒频率限流描述，避免把无头 RPM/TPM 限流误判为额度耗尽。
func isSoftQuotaExhaustedMessage429(rsp *AIResponse, body *aibalance429Body) bool {
	detail := extract429ErrorDetailText(rsp, body)
	if detail == "" {
		return false
	}
	if !containsAny(detail, "quota exceeded", "quota exhausted") {
		return false
	}
	rateFrequencyMarkers := []string{
		"per minute",
		"per second",
		"requests per",
		"tokens per",
		"rpm",
		"tpm",
		"qps",
		"rate_limit",
		"rate limit",
	}
	return !containsAny(detail, rateFrequencyMarkers...)
}

func classify429Response(rsp *AIResponse, body *aibalance429Body, limitKind string) rateLimit429Decision {
	retryAfter := parseRetryAfterSeconds(rsp, 0)
	if retryAfter <= 0 && body != nil && body.Error.RetryAfter > 0 {
		retryAfter = int(body.Error.RetryAfter)
	}

	switch {
	case retryAfter >= 3600 || isStrongQuotaExhausted429(rsp, body, limitKind):
		// P1（最高优）：大额 Retry-After（>=3600）或明确的余额/额度耗尽信号，
		// 即使同时携带合理 Retry-After（<3600）也立即退出，不等待、不重试。
		return rateLimit429Decision{
			notifyType:  notify429TypeQuotaExceeded,
			shouldRetry: false,
			waitSec:     0,
		}
	case retryAfter > 0:
		// P2：有合理 Retry-After（< 3600）：限流/过载类，可重试，按 Retry-After 退避。
		return rateLimit429Decision{
			notifyType:       notify429TypeRateLimited,
			shouldRetry:      true,
			waitSec:          capRetryAfterSeconds(jitterSeconds(retryAfter, 3), 1, 120),
			explicitCooldown: true,
		}
	case isSoftQuotaExhaustedMessage429(rsp, body):
		// P3：无 Retry-After，且文案含一般额度耗尽表述（排除 RPM/TPM 频率限流）：不重试。
		return rateLimit429Decision{
			notifyType:  notify429TypeQuotaExceeded,
			shouldRetry: false,
			waitSec:     0,
		}
	default:
		// P4（兜底）：无 Retry-After 且无明确额度耗尽信号（RFC 6585 §4 规定 Retry-After 可选）：
		// 视为普通限流/含义不明的 429，走短退避 + 有上限的重试。
		return rateLimit429Decision{
			notifyType:  notify429TypeRateLimited,
			shouldRetry: true,
			waitSec:     5 + rand.Intn(11),
		}
	}
}

// bodyLimitKindAliases 把 AIBalance 响应体 error.limit_kind 中与响应头
// X-AIBalance-Limit-Kind 不一致的值映射回稳定标识，仅用于日志记录。
var bodyLimitKindAliases = map[string]string{
	"daily_token_quota": "daily_token",
	"free_ip_quota":     "free_ip",
}

// resolveLimitKind 优先从 X-AIBalance-Limit-Kind 响应头读取 AIBalance 的限流
// 标识；若响应头缺失，则回退到响应体 error.limit_kind（经别名归一化）。
// 返回值仅用于日志记录和旧版队列头兼容判断，不参与分类逻辑。
func resolveLimitKind(rsp *AIResponse, body *aibalance429Body) string {
	if rsp != nil {
		if hk := strings.TrimSpace(rsp.GetHTTPHeader("X-AIBalance-Limit-Kind")); hk != "" {
			return hk
		}
	}
	if body != nil {
		bk := strings.TrimSpace(body.Error.LimitKind)
		if bk != "" {
			if alias, ok := bodyLimitKindAliases[bk]; ok {
				return alias
			}
			return bk
		}
	}
	return ""
}

// parseRetryAfterSeconds 解析 Retry-After 响应头（整数秒或 HTTP-date）。
// 失败时回退到 fallback 秒数。
func parseRetryAfterSeconds(rsp *AIResponse, fallback int) int {
	if rsp != nil {
		if raw := strings.TrimSpace(rsp.GetHTTPHeader("Retry-After")); raw != "" {
			if sec, err := strconv.Atoi(raw); err == nil && sec > 0 {
				return sec
			}
			if until, err := http.ParseTime(raw); err == nil {
				if seconds := int(math.Ceil(time.Until(until).Seconds())); seconds > 0 {
					return seconds
				}
			}
		}
	}
	return fallback
}

func resolve429RetryBudget(explicitCooldown bool) (maxRetries int, maxTotalWait time.Duration) {
	if explicitCooldown {
		return defaultMax429ExplicitRetryAfterRetries, defaultMax429ExplicitRetryAfterTotalWait
	}
	return defaultMax429AmbiguousRetries, defaultMax429AmbiguousTotalWait
}

// is429Retryable 判断一个 429 响应是否值得重试。
// 用于无法调用 handle429RateLimitContext 的场景（如 transaction 层只有
// AICallerConfigIf 接口）。分类逻辑与 handle429RateLimitContext 完全一致：
//   - P1（Retry-After >= 3600 或明确余额/额度耗尽信号）：不可重试。
//   - P2（0 < Retry-After < 3600 或旧版 X-AIBalance-Info 队列头）：可重试。
//   - P3（无 Retry-After 且含一般额度耗尽文案）：不可重试。
//   - P4（无 Retry-After 且无额度耗尽信号的普通 429）：可重试（要求响应体完整到达，
//     避免仅收到响应头就 EOF 断流的请求在无 Retry-After 时阻塞等待）。
func is429Retryable(ctx context.Context, rsp *AIResponse) bool {
	if !waitForHeadersAndCheck429(ctx, rsp) {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !rsp.WaitForHTTPBody(ctx) {
		return false
	}
	body := parse429Body(rsp)
	limitKind := resolveLimitKind(rsp, body)
	if limitKind == "" && strings.TrimSpace(rsp.GetHTTPHeader("X-AIBalance-Info")) != "" {
		return true
	}
	decision := classify429Response(rsp, body, limitKind)
	if decision.shouldRetry && !decision.explicitCooldown && !rsp.HasHTTPBodyData() {
		return false
	}
	return decision.shouldRetry
}

// resolve429RetryPlan 为 transaction 层独立兜底计算可重试 429 的退避时长与预算上限。
func resolve429RetryPlan(rsp *AIResponse) (waitDuration time.Duration, maxRetries int, maxTotalWait time.Duration) {
	body := parse429Body(rsp)
	limitKind := resolveLimitKind(rsp, body)
	if limitKind == "" {
		if queueInfo := strings.TrimSpace(rsp.GetHTTPHeader("X-AIBalance-Info")); queueInfo != "" {
			maxRetries, maxTotalWait = resolve429RetryBudget(true)
			if queueCount, err := strconv.Atoi(queueInfo); err == nil && queueCount > 0 {
				waitSec := queueCount * 3
				if waitSec < 5 {
					waitSec = 5
				}
				return time.Duration(waitSec) * time.Second, maxRetries, maxTotalWait
			}
			return 15 * time.Second, maxRetries, maxTotalWait
		}
	}
	decision := classify429Response(rsp, body, limitKind)
	maxRetries, maxTotalWait = resolve429RetryBudget(decision.explicitCooldown)
	if decision.waitSec <= 0 {
		return 5 * time.Second, maxRetries, maxTotalWait
	}
	return time.Duration(decision.waitSec) * time.Second, maxRetries, maxTotalWait
}

// capRetryAfterSeconds 将秒数限制在 [minSec, maxSec] 区间。
// maxSec <= 0 表示不限上限。
func capRetryAfterSeconds(sec, minSec, maxSec int) int {
	if sec < minSec {
		return minSec
	}
	if maxSec > 0 && sec > maxSec {
		return maxSec
	}
	return sec
}

// jitterSeconds 在 base 秒的基础上叠加最多 maxJitter 秒的随机抖动，
// 避免大量客户端在同一时刻同时重试（惊群）。
func jitterSeconds(base, maxJitter int) int {
	if maxJitter <= 0 {
		return base
	}
	return base + rand.Intn(maxJitter)
}

// emit429Notify 统一发出 429 通知事件并记录日志。
func (c *Config) emit429Notify(notifyType, msg string, waitDuration time.Duration, source, kind string) {
	c.EmitNotify(notifyType, msg, waitDuration)
	if waitDuration > 0 {
		log.Infof("%s 429 [kind=%s] %s | waiting %s", source, kind, strings.ReplaceAll(msg, "\n", " "), waitDuration)
		return
	}
	log.Infof("%s 429 [kind=%s] %s | not retryable, skip wait", source, kind, strings.ReplaceAll(msg, "\n", " "))
}

// handle429RateLimit checks the AI response for a 429 status code, emits the
// appropriate user-facing message, and waits for the correct duration using a
// context-aware select so the wait can be interrupted by context cancellation.
//
// Returns:
//   - is429:       true if a 429 was detected
//   - shouldRetry: true if this 429 is retryable (rate-limit/overload), false if
//     it's a quota-exhaustion that won't recover short-term
//   - ctxDone:     true if the context was cancelled during the wait
func (c *Config) handle429RateLimit(rsp *AIResponse) (is429 bool, shouldRetry bool, ctxDone bool) {
	return c.handle429RateLimitContext(c.Ctx, rsp)
}

// handle429RateLimitContext 是 429 处理的核心实现（无外层重试预算限制）。
func (c *Config) handle429RateLimitContext(ctx context.Context, rsp *AIResponse) (is429 bool, shouldRetry bool, ctxDone bool) {
	is429, shouldRetry, ctxDone, _, _ = c.handle429RateLimitWithBudget(ctx, rsp, 0, 0, false)
	return is429, shouldRetry, ctxDone
}

// handle429RateLimitWithBudget 是带重试次数和总等待时间预算约束的 429 处理器。
// enforceBudget 为 true 时，按分类结果自动选择预算上限：
//   - P2 明确 Retry-After / 队列头：最多 10 次重试、累计等待 ≤ 10 分钟；
//   - P4 无 Retry-After 普通 429：最多 4 次重试、累计等待 ≤ 90 秒。
func (c *Config) handle429RateLimitWithBudget(
	ctx context.Context,
	rsp *AIResponse,
	retries int,
	waited time.Duration,
	enforceBudget bool,
) (is429 bool, shouldRetry bool, ctxDone bool, waitedDelta time.Duration, budgetExhausted bool) {
	if rsp == nil {
		return false, false, false, 0, false
	}
	if ctx == nil {
		ctx = context.Background()
	}

	if !rsp.WaitForHTTPHeaders(ctx) {
		return false, false, true, 0, false
	}

	if rsp.GetHTTPStatusCode() != 429 {
		return false, false, false, 0, false
	}

	// Wait for the response body before parsing the 429 error JSON.
	// The header callback (SetRawHTTPResponseHeader) fires before the body
	// callback (SetRawHTTPResponseData) — if we parse the body immediately
	// after headers arrive, the body may not be set yet.
	if !rsp.WaitForHTTPBody(ctx) {
		return true, false, true, 0, false
	}

	body := parse429Body(rsp)
	limitKind := resolveLimitKind(rsp, body)
	source := "generic"
	if limitKind != "" {
		source = "aibalance"
	}

	// 旧版兼容：无 limit_kind 但有 X-AIBalance-Info 队列头。
	if limitKind == "" {
		if queueInfo := strings.TrimSpace(rsp.GetHTTPHeader("X-AIBalance-Info")); queueInfo != "" {
			maxRetries, maxTotalWait := 0, time.Duration(0)
			if enforceBudget {
				maxRetries, maxTotalWait = resolve429RetryBudget(true)
			}
			return c.handleLegacyQueue429WithBudget(ctx, queueInfo, retries, maxRetries, waited, maxTotalWait)
		}
	}

	decision := classify429Response(rsp, body, limitKind)
	waitDuration := time.Duration(decision.waitSec) * time.Second

	// 用户文案：优先从响应体 error.message 提取，回退到默认文案。
	msg := extract429Message(body, limitKind)
	kindLabel := limitKind
	if kindLabel == "" {
		kindLabel = "generic"
	}

	if !decision.shouldRetry || (!decision.explicitCooldown && !rsp.HasHTTPBodyData()) {
		c.emit429Notify(decision.notifyType, msg, 0, source, kindLabel)
		return true, false, ctx.Err() != nil, 0, false
	}

	if enforceBudget {
		maxRetries, maxTotalWait := resolve429RetryBudget(decision.explicitCooldown)
		if maxRetries > 0 && retries >= maxRetries {
			c.emit429Notify(decision.notifyType, msg, 0, source, kindLabel)
			return true, false, ctx.Err() != nil, 0, true
		}
		if maxTotalWait > 0 {
			remaining := maxTotalWait - waited
			if remaining < time.Second {
				c.emit429Notify(decision.notifyType, msg, 0, source, kindLabel)
				return true, false, ctx.Err() != nil, 0, true
			}
			if waitDuration > remaining {
				waitDuration = remaining
			}
		}
	}

	c.emit429Notify(decision.notifyType, msg, waitDuration, source, kindLabel)
	done := c.wait429(ctx, waitDuration)
	return true, true, done, waitDuration, false
}

// extract429Message 从 429 响应体提取用户可见的错误信息。
// 优先展示服务端返回的 error.message（兼容 OpenAI/Anthropic/AIBalance），
// 提取失败时回退到默认文案。
func extract429Message(body *aibalance429Body, limitKind string) string {
	if body != nil {
		if msg := strings.TrimSpace(body.Error.Message); msg != "" {
			return msg
		}
	}
	return default429Message
}

// default429Message 是无法从响应体提取错误信息时的回退文案。
const default429Message = "当前遇到 429 服务器访问人数过多，稍后自动重试\n" +
	"Current request was rate-limited (HTTP 429), retrying shortly..."

// handleLegacyQueue429 兼容旧版 X-AIBalance-Info 队列头：当响应未携带
// X-AIBalance-Limit-Kind 但存在 X-AIBalance-Info 时，按队列长度估算等待时间。
// 队列限流属于频率类，可重试。
func (c *Config) handleLegacyQueue429(ctx context.Context, queueInfo string) (is429 bool, shouldRetry bool, ctxDone bool) {
	is429, shouldRetry, ctxDone, _, _ = c.handleLegacyQueue429WithBudget(ctx, queueInfo, 0, 0, 0, 0)
	return is429, shouldRetry, ctxDone
}

func (c *Config) handleLegacyQueue429WithBudget(
	ctx context.Context,
	queueInfo string,
	retries int,
	maxRetries int,
	waited time.Duration,
	maxTotalWait time.Duration,
) (is429 bool, shouldRetry bool, ctxDone bool, waitedDelta time.Duration, budgetExhausted bool) {
	queueCount, parseErr := strconv.Atoi(queueInfo)
	var waitDuration time.Duration
	var msg string
	if parseErr == nil && queueCount > 0 {
		waitSec := queueCount * 3
		if waitSec < 5 {
			waitSec = 5
		}
		msg = fmt.Sprintf(
			"此刻有 %d 位用户正在与我深度对话中\n"+
				"您的任务同样重要，我不想敷衍任何一位\n"+
				"预计等待约 %d 秒，感谢您的耐心",
			queueCount, waitSec)
		waitDuration = time.Duration(waitSec) * time.Second
	} else {
		msg = "当前有大量用户正在与我深度对话中\n" +
			"您的任务同样重要，我不想敷衍任何一位\n" +
			"预计等待一段时间后自动请求，感谢您的耐心"
		waitDuration = 15 * time.Second
	}
	if maxRetries > 0 && retries >= maxRetries {
		c.emit429Notify(notify429TypeRateLimited, msg, 0, "aibalance", "legacy-queue")
		return true, false, ctx.Err() != nil, 0, true
	}
	if maxTotalWait > 0 {
		remaining := maxTotalWait - waited
		if remaining < time.Second {
			c.emit429Notify(notify429TypeRateLimited, msg, 0, "aibalance", "legacy-queue")
			return true, false, ctx.Err() != nil, 0, true
		}
		if waitDuration > remaining {
			waitDuration = remaining
		}
	}
	c.emit429Notify(notify429TypeRateLimited, msg, waitDuration, "aibalance", "legacy-queue")
	done := c.wait429(ctx, waitDuration)
	return true, true, done, waitDuration, false
}

// wait429 在给定的等待时长内阻塞，期间响应 context 取消。
// 返回 ctxDone。
func (c *Config) wait429(ctx context.Context, waitDuration time.Duration) bool {
	return c.waitBeforeAIRetry(ctx, waitDuration) != nil
}
