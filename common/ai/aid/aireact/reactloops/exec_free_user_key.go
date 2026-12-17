package reactloops

import (
	"context"
	"net/http"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/log"
)

// replaceBuiltinFreeUserKey 在 provider 返回 429 且本轮 pin 住的模型仍是
// 内置 aibalance free-user 时，把配置换成前端登录后写入 KV 的线上 Key。
//
// 这里刻意不做重试：替换只改数据库与运行时 tier 配置，exec 主循环本来就会
// 把这一轮记为 recoverable error 并 continue LOOP，下一轮重新
// SnapshotPrimaryModelConfig / GeneratePrimaryAICallback 时自然带上新 Key。
//
// 替换成功后发出 EVENT_TYPE_AI_API_KEY_REPLACED，让用户明确知道
// 系统改动了 AI 配置，而不是静默换 Key。
// 关键词: free-user 替换, 429 恢复, 循环级触发, 配置变更事件
func (r *ReActLoop) replaceBuiltinFreeUserKey(err error, input *loopPromptBuildInput) bool {
	if r == nil || err == nil || input == nil || input.aiBinding == nil {
		return false
	}
	pinned := input.aiBinding.ModelConfig
	replaced, replaceErr := aicommon.ReplaceBuiltinFreeUserAPIKeyForPinnedModel(r.recoveryContext(), err, pinned)
	if replaceErr != nil {
		log.Warnf("replace builtin free-user api key failed: %v", replaceErr)
		return false
	}
	if len(replaced) == 0 {
		return false
	}
	event, emitErr := aicommon.EmitFreeUserAPIKeyReplacedEvent(r.GetEmitter(), pinned, replaced)
	if emitErr != nil {
		log.Warnf("emit ai api key replaced event failed: %v", emitErr)
	}
	message := aicommon.NewFreeUserAPIKeyReplacedEvent(pinned, replaced).Message
	if event == nil {
		log.Infof("%s", message)
	}
	r.emitRecoveryWarning(message)
	return true
}

// loopTransactionFailureCooldown 计算 ReAct 主循环在 transactionErr 未通过换 Key 解决时的
// 轮间冷却时长，避免 L1/L2 秒返不可重试 HTTP 错误（429 额度耗尽 / 401 / 402 / 403）后
// 在主循环形成高频死循环打爆服务端和刷屏通知。
func loopTransactionFailureCooldown(err error, consecutiveFailures int) time.Duration {
	if err == nil || consecutiveFailures <= 0 {
		return 0
	}
	if aicommon.IsAIHTTPStatusCodeError(err, http.StatusTooManyRequests) ||
		aicommon.IsAIHTTPStatusCodeError(err, http.StatusPaymentRequired) ||
		aicommon.IsAIHTTPStatusCodeError(err, http.StatusUnauthorized) ||
		aicommon.IsAIHTTPStatusCodeError(err, http.StatusForbidden) {
		switch consecutiveFailures {
		case 1:
			return 15 * time.Second
		case 2:
			return 30 * time.Second
		default:
			return 60 * time.Second
		}
	}
	return 5 * time.Second
}

// recoveryContext 返回本轮恢复可以使用的 context：优先任务上下文，
// 保证换 Key 的 HTTP 请求能随任务取消而中断。
func (r *ReActLoop) recoveryContext() context.Context {
	if r == nil {
		return context.Background()
	}
	if task := r.GetCurrentTask(); task != nil {
		if ctx := task.GetContext(); ctx != nil {
			return ctx
		}
	}
	if r.config != nil {
		if ctx := r.config.GetContext(); ctx != nil {
			return ctx
		}
	}
	return context.Background()
}
