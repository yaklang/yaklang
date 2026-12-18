package reactloops

import (
	"context"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/log"
)

// replaceBuiltinFreeUserKey 在 provider 返回 429/401/402/403 且本轮 pin 住的模型
// 为 aibalance 类型时，尝试用前端登录后写入 KV 的 token 查取线上 Key；若查到与
// 当前配置不同的新 API Key，则替换全部 aibalance 类型配置。
//
// 这里刻意不做重试：替换只改数据库与运行时 tier 配置，exec 主循环本来就会
// 把这一轮记为 recoverable error 并 continue LOOP，下一轮重新
// SnapshotPrimaryModelConfig / GeneratePrimaryAICallback 时自然带上新 Key。
//
// 替换成功后发出 EVENT_TYPE_AI_API_KEY_REPLACED，让用户明确知道
// 系统改动了 AI 配置，而不是静默换 Key。
// 关键词: aibalance 替换, free-user 替换, 429 恢复, 循环级触发, 配置变更事件
func (r *ReActLoop) replaceBuiltinFreeUserKey(err error, input *loopPromptBuildInput) bool {
	if r == nil || err == nil || input == nil || input.aiBinding == nil {
		return false
	}
	pinned := input.aiBinding.ModelConfig
	replaced, replaceErr := aicommon.ReplaceBuiltinFreeUserAPIKeyForPinnedModel(r.recoveryContext(), err, pinned)
	if replaceErr != nil {
		log.Warnf("replace aibalance api key failed: %v", replaceErr)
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
// 轮间剩余冷却时长：按连续失败次数对应的目标最小间隔（15s -> 30s -> 60s）扣除本轮事务
// 实际已耗时 elapsed。
//   - 若 L1/L2 已退避耗时 >= 目标间隔（如 5xx / 网络 / 限流重试），返回 0 不额外等待；
//   - 若 L1/L2 秒返（如 429 额度耗尽 / 402 / 401 / 403 / 400 / 404 / 未配置模型），
//     补齐剩余冷却时长，防止主循环高频空转。
func loopTransactionFailureCooldown(consecutiveFailures int, elapsed time.Duration) time.Duration {
	if consecutiveFailures <= 0 {
		return 0
	}
	var target time.Duration
	switch consecutiveFailures {
	case 1:
		target = 15 * time.Second
	case 2:
		target = 30 * time.Second
	default:
		target = 60 * time.Second
	}
	if elapsed >= target {
		return 0
	}
	return target - elapsed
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
