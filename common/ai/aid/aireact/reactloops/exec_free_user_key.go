package reactloops

import (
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
func (r *ReActLoop) replaceBuiltinFreeUserKey(err error, input *loopPromptBuildInput) {
	if r == nil || err == nil || input == nil || input.aiBinding == nil {
		return
	}
	pinned := input.aiBinding.ModelConfig
	replaced, replaceErr := aicommon.ReplaceBuiltinFreeUserAPIKeyForPinnedModel(err, pinned)
	if replaceErr != nil {
		log.Warnf("replace builtin free-user api key failed: %v", replaceErr)
		return
	}
	if len(replaced) == 0 {
		return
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
}
