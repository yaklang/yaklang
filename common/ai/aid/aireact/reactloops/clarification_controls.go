package reactloops

import (
	"fmt"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
)

const (
	ClarificationAsyncAction      = "ask_for_clarification_async"
	ClarificationManageAction     = "manage_clarification"
	maxClarificationControlRounds = 20
)

func IsClarificationControlAction(name string) bool {
	return name == ClarificationManageAction
}

func (r *ReActLoop) GetClarificationManager() *aicommon.ClarificationManager {
	if r == nil {
		return nil
	}
	return r.clarificationManager
}

func (r *ReActLoop) HasClarificationControlAction() bool {
	if r == nil {
		return false
	}
	action, err := r.GetActionHandler(ClarificationManageAction)
	if err != nil || action == nil {
		return false
	}
	for _, filter := range r.actionFilters {
		if filter != nil && !filter(action) {
			return false
		}
	}
	return true
}

func (r *ReActLoop) beginTaskClarifications(task aicommon.AIStatefulTask) func() {
	if r == nil || task == nil || r.IsSubAgent() || task.IsSubAgent() {
		return func() {}
	}
	cfg, ok := r.config.(*aicommon.Config)
	if !ok || cfg == nil {
		return func() {}
	}
	mgr := cfg.AcquireClarificationManager(task.GetId())
	r.clarificationManager = mgr
	r.modelSeenClarificationRev = mgr.EffectiveSeenRevision(cfg.CurrentClarificationRevision(mgr))
	r.requestClarificationRev = r.modelSeenClarificationRev
	r.clarificationControlRounds = 0
	r.clarificationControlRev = 0
	return func() {
		mgr.Release()
		if r.clarificationManager == mgr {
			r.clarificationManager = nil
		}
	}
}

func (r *ReActLoop) effectiveSeenClarificationRevision() aicommon.ClarificationRevision {
	if r == nil {
		return aicommon.ClarificationRevision{}
	}
	if r.clarificationManager != nil {
		return r.clarificationManager.EffectiveSeenRevision(r.modelSeenClarificationRev)
	}
	return r.modelSeenClarificationRev
}

func (r *ReActLoop) prepareClarificationIteration(maxIterations int) {
	if r == nil || r.clarificationManager == nil {
		return
	}
	canSteer := !r.useSpeedPriorityAI && r.effectiveIterationCount+1 < maxIterations
	r.clarificationManager.SetSteeringAllowed(canSteer)
}

// snapshotClarificationPromptRevision captures causal input/reply cursors BEFORE
// rendering Timeline into the prompt so any reply committed during or after
// prompt assembly remains unacknowledged.
func (r *ReActLoop) snapshotClarificationPromptRevision(mode aicommon.LoopPromptMode) aicommon.ClarificationRevision {
	if r == nil {
		return aicommon.ClarificationRevision{}
	}
	if r.useSpeedPriorityAI || mode == aicommon.LoopPromptModeCompressContext {
		return r.effectiveSeenClarificationRevision()
	}
	if cfg, ok := r.config.(*aicommon.Config); ok && cfg != nil {
		return cfg.CurrentClarificationRevision(r.clarificationManager)
	}
	return r.effectiveSeenClarificationRevision()
}

func (r *ReActLoop) commitClarificationPromptAssembly(rev aicommon.ClarificationRevision, mode aicommon.LoopPromptMode) {
	if r == nil {
		return
	}
	if r.useSpeedPriorityAI || mode == aicommon.LoopPromptModeCompressContext {
		r.requestClarificationRev = r.effectiveSeenClarificationRevision()
		return
	}
	r.requestClarificationRev = rev
}

func (r *ReActLoop) confirmClarificationPromptRevision() {
	if r == nil || r.useSpeedPriorityAI || r.promptMode == aicommon.LoopPromptModeCompressContext {
		return
	}
	seen := r.effectiveSeenClarificationRevision()
	if r.requestClarificationRev.NewerThan(seen) {
		r.modelSeenClarificationRev = r.requestClarificationRev
		if r.clarificationManager != nil {
			r.clarificationManager.AdvanceSeenRevision(r.requestClarificationRev)
		}
		r.Delete(loopVarDirectlyAnswerDeliveredWithoutTodoDelta)
	} else {
		r.modelSeenClarificationRev = seen
	}
}

func (r *ReActLoop) HasUnacknowledgedUserInput() bool {
	return r != nil && r.requestClarificationRev.NewerThan(r.effectiveSeenClarificationRevision())
}

func (r *ReActLoop) ClarificationFinishBlockReason() string {
	if r == nil || r.clarificationManager == nil || r.useSpeedPriorityAI {
		return ""
	}
	return r.clarificationManager.FinishBlockReason(
		r.effectiveSeenClarificationRevision(),
		r.HasClarificationControlAction(),
		false,
	)
}

func (r *ReActLoop) tryFinishClarifications() string {
	if r == nil || r.clarificationManager == nil || r.useSpeedPriorityAI {
		return ""
	}
	return r.clarificationManager.FinishBlockReason(
		r.effectiveSeenClarificationRevision(),
		r.HasClarificationControlAction(),
		true,
	)
}

// admitLoopExit gates loop termination against both active sub-agents and
// active/recently-answered clarifications. User-initiated stops always win.
func (r *ReActLoop) admitLoopExit(operator *LoopActionHandlerOperator) string {
	if operator != nil && operator.userRequestedExit {
		if r.clarificationManager != nil {
			r.clarificationManager.Close()
		}
		return r.admitSubAgentExit(operator)
	}
	if reason := r.SubAgentFinishBlockReason(); reason != "" {
		return reason
	}
	if reason := r.tryFinishClarifications(); reason != "" {
		return reason
	}
	if reason := r.admitSubAgentExit(operator); reason != "" {
		if r.clarificationManager != nil {
			r.clarificationManager.Reopen()
		}
		return reason
	}
	return ""
}

func (r *ReActLoop) recordClarificationControl(name string, op *LoopActionHandlerOperator, delta *aicommon.TodoDelta) error {
	if op.GetExecutedToolCallCount() > 0 || (delta != nil && delta.HasChanges()) {
		r.clarificationControlRounds = 0
	}
	if !IsClarificationControlAction(name) {
		return nil
	}
	var rev uint64
	if r.clarificationManager != nil {
		rev = r.clarificationManager.StateRevision()
	}
	if rev != r.clarificationControlRev {
		r.clarificationControlRounds = 0
		r.clarificationControlRev = rev
		return nil
	}
	r.clarificationControlRounds++
	if r.clarificationControlRounds > maxClarificationControlRounds {
		return fmt.Errorf("连续等待或查看异步追问均未收到用户响应；请通过 manage_clarification（clarification_op=\"defer\" 或 \"resolve\"）显式处理未决提问后再汇报当前进展并收尾")
	}
	return nil
}
