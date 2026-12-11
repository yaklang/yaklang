package reactloops

import (
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/utils"
)

// loopVarPlanReviewRequested marks that this loop already handed the current
// request to the planning system. The host submission guard never retries a
// plan request that was already attempted, even when the coordinator failed:
// the failure event and the model's follow-up answer own that outcome.
const LoopVarPlanReviewRequested = "plan_review_requested"

// planSubmissionClaimMarkers are phrases a model uses when it presents a plan
// as already submitted or waiting for approval. In Plan mode with manual
// review such a claim is only truthful after the planning system accepted a
// plan. Keep the markers specific to submission/approval claims; a plan
// discussion without a claim is ordinary content.
var planSubmissionClaimMarkers = []string{
	"已提交",
	"提交成功",
	"已保存",
	"已上报",
	"待审批",
	"待批准",
	"等待审批",
	"等待批准",
	"等待您审批",
	"等待您批准",
	"提交审批",
	"提交了计划",
	"计划已提交",
	"计划已保存",
	"已经提交",
	"审批通过后",
	"批准后执行",
	"submitted for approval",
	"submitted the plan",
	"plan submitted",
	"plan has been submitted",
	"plan saved",
	"saved the plan",
	"awaiting approval",
	"waiting for approval",
	"pending approval",
}

// planReviewRequestMarkers are directive phrases in the user's own request
// that ask for a plan review loop. They are deliberately narrow: only an
// explicit "submit the plan for approval / do not execute before approval"
// request makes a text-only plan a contract violation. General plan-mode
// questions stay ordinary chat.
var planReviewRequestMarkers = []string{
	"提交审批",
	"提交计划",
	"提交执行计划",
	"等待批准",
	"等待审批",
	"先审批",
	"先批准",
	"先提交",
	"先给出计划",
	"先制定计划",
	"先拟",
	"只生成计划",
	"仅生成计划",
	"只输出计划",
	"仅输出计划",
	"只做计划",
	"只规划",
	"仅规划",
	"未经批准",
	"未获批准",
	"批准前",
	"审批前",
	"不要执行",
	"别执行",
	"不要直接执行",
	"先别执行",
	"别急着执行",
	"审批后再执行",
	"批准后再执行",
	"submit for approval",
	"submit the plan",
	"submit a plan",
	"plan first",
	"do not execute",
	"don't execute",
	"before executing",
	"requires approval",
	"needs approval",
	"waiting for approval",
	"pending approval",
}

var planContextMarkers = []string{
	"计划",
	"方案",
	"规划",
	"步骤",
	"plan",
	"roadmap",
	"steps",
}

func containsAnyMarker(text string, markers []string) bool {
	if text == "" {
		return false
	}
	lower := strings.ToLower(text)
	for _, marker := range markers {
		if strings.Contains(lower, strings.ToLower(marker)) {
			return true
		}
	}
	return false
}

// answerClaimsPlanSubmission reports whether a delivered assistant answer
// claims that a plan was submitted, saved, or is waiting for approval. The
// answer must also talk about a plan so approvals of unrelated artifacts do
// not trip the guard.
func answerClaimsPlanSubmission(answer string) bool {
	if !containsAnyMarker(answer, planContextMarkers) {
		return false
	}
	return containsAnyMarker(answer, planSubmissionClaimMarkers)
}

// userRequestsPlanReview reports whether the user explicitly asked for a plan
// to be submitted for approval before execution.
func userRequestsPlanReview(userInput string) bool {
	return containsAnyMarker(userInput, planReviewRequestMarkers)
}

// planReviewRequiredByHost reports whether this loop runs in the Plan mode
// that owns a manual approval card and no plan request has been sent yet.
func (r *ReActLoop) planReviewRequiredByHost() bool {
	if r == nil {
		return false
	}
	if r.allowPlanAndExec != nil && !r.allowPlanAndExec() {
		return false
	}
	cfg, ok := r.GetConfig().(*aicommon.Config)
	if !ok || cfg == nil || !cfg.GetEnablePlanAndExec() || !cfg.ForceManualPlanReview {
		return false
	}
	task := r.GetCurrentTask()
	if utils.IsNil(task) || task.IsAsyncMode() {
		return false
	}
	if r.Get(LoopVarPlanReviewRequested) != "" {
		return false
	}
	if provider, ok := r.GetInvoker().(interface {
		GetCurrentPlanExecutionTask() aicommon.AIStatefulTask
	}); ok && !utils.IsNil(provider.GetCurrentPlanExecutionTask()) {
		return false
	}
	return true
}

// tryHostSubmitPlanForPlanClaim intercepts a text-only plan that the model
// presents as submitted or that the user explicitly asked to review. The host
// submits the requirement to the real planning system, so the turn either
// produces an operable plan review or a visible planning failure instead of a
// fake success. Returns true when the guard took over the action outcome.
func (r *ReActLoop) tryHostSubmitPlanForPlanClaim(answer string, operator *LoopActionHandlerOperator) bool {
	if !r.planReviewRequiredByHost() {
		return false
	}
	task := r.GetCurrentTask()
	userInput := strings.TrimSpace(task.GetUserInput())
	if !userRequestsPlanReview(userInput) && !answerClaimsPlanSubmission(answer) {
		return false
	}
	payload := strings.TrimSpace(r.Get("plan_request_payload"))
	if payload == "" {
		payload = userInput
	}
	if payload == "" {
		return false
	}
	invoker := r.GetInvoker()
	if utils.IsNil(invoker) {
		return false
	}
	r.Set(LoopVarPlanReviewRequested, true)
	invoker.AddToTimeline("[PLAN_MODE_HOST_SUBMIT]",
		"the assistant presented a plan for approval without requesting the planning system; "+
			"the host is submitting the user requirement to the planning system so plan review is real")
	if err := invoker.PlanAndExecute(task.GetContext(), payload); err != nil {
		operator.Fail(err)
		return true
	}
	operator.Exit()
	return true
}
