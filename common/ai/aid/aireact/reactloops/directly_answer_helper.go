package reactloops

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/utils"
)

// DirectlyAnswerContinue 是 directly_answer 收尾的单一决策点, 供内置
// directly_answer 与各 loop 专用 directly_answer 复用, 调用方把答复 emit 完
// 之后调它代替裸 operator.Exit(), 让 "改 directly_answer 很简单".
//
// 核心约定 (与 high_static_section.txt 的 "## 任务状态机制: TODO" 的 "对任务终结的影响"子节
// 以及 "统一入口与终结" 对齐): directly_answer 只交付答复, 不应被当成
// 通用终结器. 普通任务由 finish 收口; 但 intent classifier 已明确标记为
// simple_query、本轮无有效 todo_delta 且无当前任务 TODO 历史时, host 在答复交付后
// 直接 Exit, 避免为了补一个 finish 再次调模型.
//
// 语义分支:
//   - 携带 todo_delta 增量: timeline 标注循环将继续推进这些 TODO 更新.
//   - 未携带增量: timeline 标注答复已交付, 需要时用 finish 收尾. 若当前任务
//     仍有未关闭 (pending/doing) TODO, 继续执行; 只有实际请求 finish 时
//     才触发 blocked-by-todo 提示.
//
// 注意: todo_delta 增量的 store apply 由主循环 (exec.go 的
// applyTodoDeltaBottomLine) 在 ActionHandler 之前完成, 所以这里
// GetBlockingVerificationTodoItems 读到的就是 apply 之后的状态.
//
// Timeline 里记录用户可见答复时，不使用 directly_answer 等 action 名，避免 agent
// 从 timeline 反推出「可随时调用 directly_answer」。
const (
	TimelineEntryAssistantOutput     = "assistant_output"
	TimelineEntryAssistantOutputNote = "assistant_output_note"
	TimelineAssistantOutputLabel     = "assistant output:"
	loopIntentHintSimpleQuery        = "simple_query"
	directlyAnswerStreamNode         = "re-act-loop-answer-payload"

	loopVarDirectlyAnswerDeliveredWithoutTodoDelta = "directly_answer_delivered_without_todo_delta"
	loopVarNativeTodoBatchAdjusted                 = "native_todo_batch_adjusted"

	// TimelineEntryModelThinking is the timeline entry type for the pure AI
	// reasoning/thinking stream captured during an iteration. It is display-only
	// and excluded from prompt projection (see timeline_prompt_projection.go).
	TimelineEntryModelThinking = "model_thinking"
)

const errDuplicateDirectlyAnswerWithoutTodoDelta = "assistant output was already delivered for this CURRENT-TASK without an effective todo_delta; " +
	"do not emit another answer or rephrase the previous one. Use 'finish' if the latest user input is fully answered, " +
	"or choose a tool action and maintain TODO state if more work remains."

func directlyAnswerHasTodoDelta(loop *ReActLoop, action *aicommon.Action) bool {
	delta, err := aicommon.NormalizeTodoDelta(action)
	if err == nil && delta != nil {
		return true
	}
	if loop == nil || !loop.functionCallMode {
		return false
	}
	adjusted, _ := loop.GetVariable(loopVarNativeTodoBatchAdjusted).(bool)
	return adjusted
}

func directlyAnswerDeliveredWithoutTodoDelta(loop *ReActLoop) bool {
	if loop == nil {
		return false
	}
	value, _ := loop.GetVariable(loopVarDirectlyAnswerDeliveredWithoutTodoDelta).(bool)
	return value
}

func (loop *ReActLoop) deferDirectlyAnswerPreview() bool {
	return directlyAnswerDeliveredWithoutTodoDelta(loop) && loop.subAgentModelSeen <= loop.subAgentAnswerSeen
}

// EmitDirectlyAnswerResult delivers a verified follow-up answer whose preview
// was withheld. The first answer normally already has a visible stream.
func EmitDirectlyAnswerResult(loop *ReActLoop, payload string) {
	if loop.deferDirectlyAnswerPreview() {
		loop.GetInvoker().EmitResult(payload)
		return
	}
	loop.GetInvoker().EmitResultAfterStream(payload)
}

// RejectDuplicateDirectlyAnswerWithoutTodoDelta blocks a second user-visible
// answer in the same CURRENT-TASK when the first answer did not schedule any
// state change. A directly_answer with an effective todo_delta remains valid:
// it is a progress handoff rather than an accidental replay.
func RejectDuplicateDirectlyAnswerWithoutTodoDelta(loop *ReActLoop, action *aicommon.Action) error {
	if action == nil || !loop.deferDirectlyAnswerPreview() || directlyAnswerHasTodoDelta(loop, action) {
		return nil
	}
	return utils.Error(errDuplicateDirectlyAnswerWithoutTodoDelta)
}

// FinishDirectlyAnswerVerification applies the duplicate guard shared by the
// built-in and specialized directly_answer actions, then stores their payload.
func FinishDirectlyAnswerVerification(loop *ReActLoop, action *aicommon.Action, payload string) error {
	if err := RejectDuplicateDirectlyAnswerWithoutTodoDelta(loop, action); err != nil {
		return err
	}
	loop.Set("directly_answer_payload", payload)
	return nil
}

func noteDirectlyAnswerDeliveredWithoutTodoDelta(loop *ReActLoop, action *aicommon.Action) {
	if loop == nil || action == nil || directlyAnswerHasTodoDelta(loop, action) {
		return
	}
	loop.Set(loopVarDirectlyAnswerDeliveredWithoutTodoDelta, true)
	loop.subAgentAnswerSeen = loop.subAgentModelSeen
}

// ShouldAutoFinishAfterSimpleQueryDirectlyAnswer identifies the narrow host
// guard for greetings, status checks, and other classifier-approved trivial
// inquiries. No extra model round is useful when the answer was delivered and
// neither todo_delta nor the current task TODO history indicates work.
func ShouldAutoFinishAfterSimpleQueryDirectlyAnswer(loop *ReActLoop, action *aicommon.Action) bool {
	return action != nil &&
		!loop.isGoalAcceptanceMode() &&
		!directlyAnswerHasTodoDelta(loop, action) &&
		loop.isSimpleQueryWithoutWork() &&
		loop.SubAgentFinishBlockReason() == ""
}

// Share the trivial-turn boundary between automatic recall and completion.
// TODO history and goal-mode work still require the normal execution path.
func (loop *ReActLoop) isSimpleQueryWithoutWork() bool {
	if loop == nil || strings.TrimSpace(loop.Get("intent_hint")) != loopIntentHintSimpleQuery ||
		loop.ShouldBlockFinishAtIteration(loop.GetCurrentIterationIndex()) {
		return false
	}
	if items := aicommon.GetBlockingVerificationTodoItems(loop.GetConfig(), loop.GetCurrentTask()); len(items) > 0 {
		return false
	}
	if cfg := loop.GetConfig(); cfg != nil {
		open, _, closed := cfg.SnapshotCanonicalTodos(aicommon.BuildVerificationTodoScope(loop.GetCurrentTask()))
		if len(open) > 0 || len(closed) > 0 {
			return false
		}
	}
	return true
}

func DirectlyAnswerContinue(loop *ReActLoop, action *aicommon.Action, operator *LoopActionHandlerOperator) {
	if operator == nil {
		return
	}
	if loop == nil {
		operator.Continue()
		return
	}
	noteDirectlyAnswerDeliveredWithoutTodoDelta(loop, action)
	invoker := loop.GetInvoker()
	if directlyAnswerHasTodoDelta(loop, action) {
		if !utils.IsNil(invoker) {
			invoker.AddToTimeline(TimelineEntryAssistantOutputNote,
				"assistant output delivered; the loop continues to honor the scheduled todo_delta. "+
					"Register relevant discoveries from the answer, execute remaining work, and audit acceptance evidence before requesting finish.")
		}
		operator.Continue()
		return
	}
	if ShouldAutoFinishAfterSimpleQueryDirectlyAnswer(loop, action) {
		if !utils.IsNil(invoker) {
			invoker.AddToTimeline(TimelineEntryAssistantOutputNote,
				"simple_query answer delivered; CURRENT-TASK has no effective todo_delta or TODO history. "+
					"The host is closing this trivial exchange without another model iteration.")
		}
		operator.Exit()
		return
	}
	if !utils.IsNil(invoker) {
		maintenance := "add them through todo_delta"
		if loop.functionCallMode {
			maintenance = "add them through adjust_todolist"
		}
		invoker.AddToTimeline(TimelineEntryAssistantOutputNote,
			"assistant output delivered. Do not repeat or rephrase the same answer. "+
				"Audit the answer and recent observations for relevant objects not yet tracked in TODOs; "+maintenance+" and execute them. "+
				"An empty TODO list is not completion evidence. Continue the existing Current and verify acceptance goals before requesting finish. "+
				"The user does not need to reply 'continue'.")
	}
	operator.Continue()
}

// WrapDirectlyAnswerError attaches protocol-specific retry guidance while
// retaining the original console error. Native calls use answer_payload in
// arguments; text calls may use the original nonce-tagged FINAL_ANSWER block.
func WrapDirectlyAnswerError(loop *ReActLoop, err error) error {
	if err == nil {
		return nil
	}
	if loop == nil {
		// 极端兜底: loop 引用都没了, 仍按最小 hint 包一层, 维持错误链.
		return aicommon.WithRetryInstruction(err, "缺少循环上下文；按原提示词补全 answer_payload。")
	}
	if loop.functionCallMode {
		return aicommon.WithRetryInstruction(err, `原生 directly_answer 必须在 arguments.answer_payload 中提供非空字符串。换行写为 \n，双引号写为 \"；不要输出 AITAG 或 @action。示例：{"answer_payload":"# 结论\n验证结果"}。`)
	}
	nonce := strings.TrimSpace(loop.Get("last_ai_decision_nonce"))
	if nonce == "" {
		return aicommon.WithRetryInstruction(err, "AITAG 纠正：缺少 nonce；按原提示词补全 answer_payload，不要编造标签。")
	}
	return aicommon.WithRetryInstruction(err, fmt.Sprintf(
		"AITAG 纠正：补全 answer_payload；长文本、多行或 Markdown 必须用 AITAG。示例：\n"+
			"{\"@action\":\"directly_answer\"}\n<|FINAL_ANSWER_%s|>\n正文\n<|FINAL_ANSWER_END_%s|>", nonce, nonce))
}
