package reactloops

import (
	"fmt"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/utils"
)

func buildExitBlockedByTodoMessage(actionName string, items []aicommon.VerificationTodoItem, functionCallMode bool) string {
	if len(items) == 0 {
		return ""
	}
	lines := make([]string, 0, len(items))
	for _, item := range items {
		lines = append(lines, aicommon.FormatVerificationTodoLine(item))
	}
	instruction := "only the action JSON's todo_delta field changes state"
	closeInstruction := "in the next action"
	if functionCallMode {
		instruction = "only adjust_todolist.arguments.todo_delta changes state; call it alone or alongside another action"
		closeInstruction = "in the next adjust_todolist call"
	}
	return fmt.Sprintf(
		"current task still has %d open TODO item(s); %s cannot exit yet. Do not retry finish, bulk-close items, or express TODO changes in prose or custom tags: %s. Continue unresolved work with a tool action. When existing observations already prove an item terminal, close that exact open ID through todo_delta.close with an evidence-backed outcome, non-empty reason, and refs %s.\nRemaining TODOs:\n%s",
		len(items),
		actionName,
		instruction,
		closeInstruction,
		strings.Join(lines, "\n"),
	)
}

func buildFinishBlockedByGoalModeMessage() string {
	return "目标模式的宿主完成门禁尚未开放。不要反复请求 finish 或清空未完成待办来过关；继续最有价值的验证与执行，仅在必要时用 directly_answer 汇报进度。"
}

func buildFinishBlockedByDeadlineMessage(remaining time.Duration) string {
	return fmt.Sprintf("目标时间窗尚未结束，剩余 %d 秒。不要反复请求 finish；继续深入探索、验证已有结果或处理剩余待办。", remaining.Round(time.Second)/time.Second)
}

var loopAction_Finish = &LoopAction{
	ActionType:        "finish",
	NativeDescription: "Finish the current task only after the evidence and TODO completion checks pass. If TODO state must change, complete adjust_todolist before finish, in this batch or an earlier one. Never close or defer TODOs merely to pass finish.",
	Description: "Request completion of the current task. Exit immediately when no open TODO remains and the host completion gate permits it. " +
		"This is the normal terminator for non-trivial ReAct tasks; the only narrow host exception is a classifier-approved simple_query with no effective todo_delta or current-task TODO history. " +
		"Use it when evidence/results are already present in the timeline and no evidence-backed, in-scope, immediately executable next action would materially improve confidence, risk coverage, or impact assessment " +
		"(tool outputs are captured automatically and the system will synthesize a summary). " +
		"Do NOT precede this action with bash echo/cat/tee/printf calls that only restate facts " +
		"already produced by earlier tool calls — that wastes iterations. " +
		"CRITICAL: finish is a claim that the requested work is exhausted, not a TODO-reset command. If the current task still owns active TODO items, finish will be rejected until each is actually resolved, discriminatively dismissed, or externally blocked and deferred with evidence. " +
		"Never bulk-close, downgrade, or fabricate outcomes merely to pass finish. A deferred item remains unfinished history; if its continuation condition is now satisfied, create a new open continuation TODO with a new ID and execute it before trying finish again. " +
		"If the user needs a structured Markdown answer emitted to the chat, use 'directly_answer' first " +
		"(it delivers the answer but does NOT end the task), then call 'finish'. " +
		"Add 'human_readable_thought' only if a brief closing note is needed.",
	ActionHandler: func(loop *ReActLoop, action *aicommon.Action, operator *LoopActionHandlerOperator) {
		if reason := loop.SubAgentFinishBlockReason(); reason != "" {
			operator.Feedback(reason)
			operator.Continue()
			return
		}
		// A strategy hotpatch can switch away from acceptance while the model is
		// answering its review turn. Do not let that stale turn bypass new gates.
		if loop.isGoalAcceptanceMode() && loop.goalAcceptanceCriteria() == "" {
			loop.discardGoalAcceptanceReviewForWork()
		}
		if loop.isGoalAcceptanceMode() {
			if loop.invoker != nil {
				loop.invoker.AddToTimeline("[GOAL_ACCEPTANCE_CONFIRMED]",
					"the main model confirmed that the configured acceptance criteria are satisfied")
			}
			operator.Exit()
			return
		}
		if loop.ShouldBlockFinishAtIteration(loop.GetCurrentIterationIndex()) {
			msg := buildFinishBlockedByGoalModeMessage()
			loop.invoker.AddToTimeline("[GOAL_MODE_FINISH_BLOCKED]", msg)
			operator.Feedback(msg)
			operator.Continue()
			return
		}
		// Gate 2: Time window — reject finish until this task's deadline passes.
		if loop.ShouldBlockFinishByDeadline() {
			remaining := time.Duration(0)
			if deadline := loop.goalDeadline(); !deadline.IsZero() {
				remaining = time.Until(deadline)
			}
			msg := buildFinishBlockedByDeadlineMessage(remaining)
			loop.invoker.AddToTimeline("[GOAL_MODE_DEADLINE_BLOCKED]", msg)
			operator.Feedback(msg)
			operator.Continue()
			return
		}
		// Only a finish request with remaining work needs a TODO checkpoint.
		// Empty tasks must not spend another model turn confirming termination.
		if items := aicommon.GetBlockingVerificationTodoItems(loop.GetConfig(), loop.GetCurrentTask()); len(items) > 0 {
			msg := buildExitBlockedByTodoMessage("finish", items, loop.functionCallMode)
			loop.requestFinishTodoCheckpoint()
			loop.invoker.AddToTimeline("[FINISH_BLOCKED_BY_TODO]", msg)
			operator.Feedback(msg)
			operator.Continue()
			return
		}
		// Gate 3: In Plan mode with manual review, a plan that the model
		// presented as submitted must exist in the planning system. A text-only
		// plan is not a successful submission; the host turns it into a real
		// plan request so the review card and failure state stay truthful.
		if loop.tryHostSubmitPlanForPlanClaim(loop.Get("directly_answer_payload"), operator) {
			return
		}
		// Gate 4: Acceptance criteria — after every host hard gate passes, ask the
		// main model for one dedicated acceptance decision using the same context.
		if loop.armGoalAcceptanceReview() {
			msg := fmt.Sprintf(`【必须执行 Goal 验收】再次调用 finish 前，必须依据当前上下文中已有的目标、计划、工具调用和真实结果，逐项核对以下验收标准：

%s

只有每一条标准都有具体证据支持时，才能再次选择 finish 结束任务。任一标准缺失证据、尚未验证、结果矛盾或仍被阻塞时，必须选择实际工作 action 补齐缺口；不要用文字说明、TODO 状态变更或再次 finish 代替执行。`, loop.goalAcceptanceCriteria())
			if loop.invoker != nil {
				loop.invoker.AddToTimeline("[GOAL_ACCEPTANCE_REVIEW]", msg)
			}
			operator.Continue()
			return
		}
		if loop.invoker != nil {
			loop.invoker.AddToTimeline("finish", "AI requested finish with no open TODO remaining in the current task")
		}
		operator.Exit()
	},
}

// NativeDirectlyAnswerOptions keeps the full answer inside tool arguments.
// The function-call transaction does not parse an external FINAL_ANSWER tag.
func NativeDirectlyAnswerOptions() []aitool.ToolOption {
	return []aitool.ToolOption{
		aitool.WithStringParam("answer_payload",
			aitool.WithParam_Description("Complete answer to hand over formally to the user, including long Markdown or code when needed. When choosing directly_answer, leave ordinary content empty; do not preview, repeat or paraphrase this answer there."),
			aitool.WithParam_Required(true),
		),
	}
}

var loopAction_DirectlyAnswer = &LoopAction{
	ActionType:        "directly_answer",
	NativeDescription: "Hand the formal answer directly to the user via answer_payload. Ordinary content is also user-visible, but informal; when choosing this action, leave content empty instead of previewing, repeating or paraphrasing the answer. For ordinary tasks this delivers an answer without ending the loop; use finish after all work is complete. Do not repeat an unchanged answer. Adjust TODO state with adjust_todolist, alone or in the same batch.",
	NativeOptions:     NativeDirectlyAnswerOptions(),
	Description: "Emit a direct answer to the user via 'answer_payload' or FINAL_ANSWER tag. For simple direct answers, omit 'human_readable_thought'. " +
		"For ordinary tasks directly_answer ONLY delivers the answer; use 'finish' when the latest user input is fully answered and no open TODO remains. " +
		"A classifier-approved simple_query with no effective todo_delta and no current-task TODO history is closed by the host immediately after delivery. " +
		"Do not repeat an answer without an effective todo_delta or newly delivered sub-agent results; repeated or rephrased answers on unchanged evidence are rejected. " +
		"Carry a non-empty 'todo_delta' alongside a progress answer whenever it changes or schedules follow-up TODO state.",
	Options: []aitool.ToolOption{
		aitool.WithStringParam(
			"answer_payload",
			aitool.WithParam_Description(`USE THIS FIELD ONLY IF @action is 'directly_answer' AND answer is short (≤200 chars). For long answers, leave this empty and use '<|FINAL_ANSWER_...|>' tags after JSON. CRITICAL: answer_payload and <|FINAL_ANSWER_...|> are STRICTLY MUTUALLY EXCLUSIVE - never use both simultaneously.`),
		),
	},
	AITagStreamFields: []*LoopAITagField{
		{
			TagName:      "FINAL_ANSWER",
			VariableName: "tag_final_answer",
			AINodeId:     "re-act-loop-answer-payload",
			ContentType:  aicommon.TypeTextMarkdown,
		},
	},
	StreamFields: []*LoopStreamField{
		{
			FieldName:   "answer_payload",
			AINodeId:    "re-act-loop-answer-payload",
			ContentType: aicommon.TypeTextMarkdown,
		},
	},
	ActionVerifier: func(loop *ReActLoop, action *aicommon.Action) error {
		payload := action.GetString("answer_payload")
		if payload == "" {
			payload = action.GetInvokeParams("next_action").GetString("answer_payload")
		}

		if payload == "" {
			// Parsed tags are available before the asynchronous stream emitter
			// finishes populating loop variables.
			tagPayload := action.GetString("tag_final_answer")
			if tagPayload == "" {
				tagPayload = loop.Get("tag_final_answer")
			}
			if tagPayload != "" {
				payload = tagPayload
			}
		}
		if payload == "" {
			// 用 WrapDirectlyAnswerError 把纯文字错误升级为带 nonce AITAG 示例的
			// 复合错误, 让 RetryPromptBuilder 把 hint 注入下一轮 prompt, AI 在 1-2 次
			// 重试内就能用 FINAL_ANSWER tag 自纠正, 避免 5 次重试黑洞 + fatal abort.
			// 关键词: directly_answer ActionVerifier AITAG hint, 5 次重试黑洞修复
			return WrapDirectlyAnswerError(loop, utils.Error("answer_payload is required for ActionDirectlyAnswer but empty"))
		}
		return FinishDirectlyAnswerVerification(loop, action, payload)
	},
	ActionHandler: func(loop *ReActLoop, action *aicommon.Action, operator *LoopActionHandlerOperator) {
		invoker := loop.GetInvoker()
		payload := loop.Get(`directly_answer_payload`)
		if payload == "" {
			payload = loop.Get("tag_final_answer")
		}

		if payload == "" {
			operator.Fail("directly_answer action must have 'answer_payload' field")
			return
		}

		// 答复交付后由共享收口决定续跑、simple_query 自动结束，
		// 或提醒下一轮通过 todo_delta / finish 收敛，避免重复回答。
		invoker.EmitFileArtifactWithExt("directly_answer", ".md", payload)
		invoker.EmitResultAfterStream(payload)
		invoker.AddToTimeline(TimelineEntryAssistantOutput, fmt.Sprintf("user input: \n"+
			"%s\n"+
			"%s\n"+
			"%v",
			utils.PrefixLines(loop.GetCurrentTask().GetUserInput(), "  > "),
			TimelineAssistantOutputLabel,
			utils.PrefixLines(payload, "  | "),
		))
		// A delivered plan that was never handed to the planning system must
		// not end the turn as if it were submitted. This runs after delivery so
		// the model's own text is preserved, then the host creates the real
		// plan review or a visible planning failure.
		if loop.tryHostSubmitPlanForPlanClaim(payload, operator) {
			return
		}
		DirectlyAnswerContinue(loop, action, operator)
	},
}
