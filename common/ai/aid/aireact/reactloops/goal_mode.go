package reactloops

import (
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
)

func (r *ReActLoop) IsGoalModeEnabled() bool {
	if r == nil || r.config == nil {
		return false
	}
	// Goal mode is a top-level-only strategy: it forces a minimum-iteration
	// finish gate, which must never apply to a forked sub agent (a sub agent
	// should be free to finish as soon as its single goal is done). Even if a
	// sub-agent config somehow had EnableGoalMode set, this guard forces it off.
	if r.IsSubAgent() {
		return false
	}
	if cfg, ok := r.config.(interface{ GetEnableGoalMode() bool }); ok {
		return cfg.GetEnableGoalMode()
	}
	return false
}

func (r *ReActLoop) GetGoalMinIterations() int {
	if r == nil || r.config == nil {
		return int(aicommon.DefaultGoalMinIterations)
	}
	if cfg, ok := r.config.(interface{ GetGoalMinIterations() int64 }); ok {
		return int(cfg.GetGoalMinIterations())
	}
	return int(aicommon.DefaultGoalMinIterations)
}

// GetMaxSubAgents returns the max simultaneous sub-agent concurrency for multi-agent mode.
// Like GoalMinIterations it reads from config with a normalized default; the
// absolute ceiling remains AbsoluteMaxSubAgentConcurrency.
func (r *ReActLoop) GetMaxSubAgents() int {
	if r == nil || r.config == nil {
		return int(aicommon.DefaultMaxSubAgentConcurrency)
	}
	if cfg, ok := r.config.(interface{ GetMaxSubAgents() int64 }); ok {
		return int(cfg.GetMaxSubAgents())
	}
	return int(aicommon.DefaultMaxSubAgentConcurrency)
}

// ShouldBlockFinishAtIteration reports whether the finish action should be
// blocked at the given iteration. finish is allowed for iteration >=
// GoalMinIterations; every earlier iteration is blocked.
func (r *ReActLoop) ShouldBlockFinishAtIteration(iteration int) bool {
	if !r.IsGoalModeEnabled() {
		return false
	}
	minIterations := r.GetGoalMinIterations()
	if minIterations == 0 {
		return false
	}
	if iteration <= 0 {
		return true
	}
	return iteration-r.subAgentControlIterations-r.clarificationControlIterations < minIterations
}

// ApplyGoalModeGate enforces the goal-mode finish gate for the given iteration
// on the operator that will be used to build this iteration's prompt. When the
// gate blocks finish, the operator's disallowLoopExit flag is set so that
// generateSchemaString removes the finish action from the schema.
//
// This is the single application point for the schema-level gate; it is called
// once per iteration right before prompt generation. DisallowNextLoopExit uses
// a Once, so repeated calls are idempotent.
func (r *ReActLoop) ApplyGoalModeGate(operator *LoopActionHandlerOperator, iteration int) {
	if r == nil || operator == nil {
		return
	}
	if r.ShouldBlockFinishAtIteration(iteration) {
		operator.DisallowNextLoopExit()
	}
}

// --- Gate 2: Time Window ---

// goalTimeWindow returns the window owned by this loop's task. A nested loop or
// a task that never started a goal window returns nil, so it is never gated by
// another task's deadline.
func (r *ReActLoop) goalTimeWindow() *aicommon.GoalTimeWindow {
	if r == nil || r.IsSubAgent() {
		return nil
	}
	task := r.GetCurrentTask()
	if task == nil {
		return nil
	}
	carrier, ok := task.(aicommon.GoalTimeWindowCarrier)
	if !ok {
		return nil
	}
	return carrier.GetGoalTimeWindow()
}

// goalDeadline returns this loop's task deadline. It is used by the finish
// action to report the remaining time without consulting session config.
func (r *ReActLoop) goalDeadline() time.Time {
	window := r.goalTimeWindow()
	if window == nil {
		return time.Time{}
	}
	return window.Deadline()
}

// ShouldBlockFinishByDeadline reports whether the finish should be blocked
// because this task's goal time window has not elapsed yet. The task-owned
// deadline is the only source of truth: a zero deadline means the time gate is
// closed, while the never-ending sentinel is a deadline that never passes.
// This check only observes the window and never starts or extends it.
func (r *ReActLoop) ShouldBlockFinishByDeadline() bool {
	if !r.IsGoalModeEnabled() {
		return false
	}
	window := r.goalTimeWindow()
	if window == nil {
		return false // this loop/task does not own a goal time window
	}
	deadline := window.Deadline()
	if deadline.IsZero() {
		return false // time window gate is closed
	}
	return !window.Passed(time.Now())
}

// --- Gate 3: Acceptance Criteria ---

// goalAcceptanceCriteria returns the configured criteria when goal acceptance
// applies to this loop. Sub-agents and non-goal-mode loops never enter the
// review state.
func (r *ReActLoop) goalAcceptanceCriteria() string {
	if r == nil || !r.IsGoalModeEnabled() {
		return ""
	}
	cfg, ok := r.config.(interface{ GetGoalAcceptanceCriteria() string })
	if !ok {
		return ""
	}
	return strings.TrimSpace(cfg.GetGoalAcceptanceCriteria())
}

// armGoalAcceptanceReview moves a finish request that passed all host gates
// into a one-turn main-model acceptance review. The next prompt keeps the normal
// dynamic section; the acceptance instruction is carried by Timeline.
func (r *ReActLoop) armGoalAcceptanceReview() bool {
	if r == nil || r.isGoalAcceptanceMode() || r.goalAcceptanceCriteria() == "" {
		return false
	}
	r.promptMode = aicommon.LoopPromptModeGoalAcceptance
	return true
}

func (r *ReActLoop) discardGoalAcceptanceReviewForWork() {
	if r != nil && r.isGoalAcceptanceMode() {
		r.promptMode = aicommon.LoopPromptModeNormal
	}
}

// prepareGoalAcceptanceActionBatch reports whether a review turn chose work
// instead of finish. The caller resets promptMode when the action batch ends.
func (r *ReActLoop) prepareGoalAcceptanceActionBatch(calls []LoopCall) bool {
	if r == nil || !r.isGoalAcceptanceMode() {
		return false
	}
	for _, call := range calls {
		if call.Action != nil && call.Action.Name() == loopAction_Finish.ActionType {
			return false
		}
	}
	if r.invoker != nil {
		r.invoker.AddToTimeline("[GOAL_ACCEPTANCE_CONTINUE]",
			"the main model selected a work action during goal acceptance review; returning to normal mode")
	}
	return true
}

func (r *ReActLoop) isGoalAcceptanceMode() bool {
	return r != nil && r.promptMode == aicommon.LoopPromptModeGoalAcceptance
}
