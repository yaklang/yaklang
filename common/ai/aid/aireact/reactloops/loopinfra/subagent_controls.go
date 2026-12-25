package loopinfra

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

func subAgentControlAction(name, description string) *reactloops.LoopAction {
	options := []aitool.ToolOption{
		aitool.WithStringArrayParam("job_ids", aitool.WithParam_Description("派发回执中的任务标识；省略时选择当前父任务的全部子任务，未知标识会报错。")),
	}
	if name == reactloops.SubAgentWaitAction {
		options = append(options, aitool.WithIntegerParam("timeout_ms", aitool.WithParam_Description(fmt.Sprintf("本次等待上限，单位毫秒，范围 0 至 %d，默认 30000；超时不取消子任务。", reactloops.SubAgentMaxWaitTimeout.Milliseconds()))))
	}
	return &reactloops.LoopAction{
		ActionType: name, Description: description, Options: options,
		ActionVerifier: func(loop *reactloops.ReActLoop, action *aicommon.Action) error {
			if getSubAgentDepth(loop) > 0 {
				return fmt.Errorf("sub-agent controls are parent-only")
			}
			// A malformed selector must never silently become "all jobs",
			// especially for cancellation.
			if raw, exists := action.GetParams()["job_ids"]; exists {
				encoded, err := json.Marshal(raw)
				var ids []string
				if err != nil || json.Unmarshal(encoded, &ids) != nil || ids == nil {
					return fmt.Errorf("job_ids must be an array of strings")
				}
				for _, id := range ids {
					if strings.TrimSpace(id) == "" {
						return fmt.Errorf("job_ids cannot contain an empty ID")
					}
				}
			}
			if name == reactloops.SubAgentWaitAction {
				if raw, exists := action.GetParams()["timeout_ms"]; exists {
					encoded, err := json.Marshal(raw)
					var timeout *int
					if err != nil || json.Unmarshal(encoded, &timeout) != nil || timeout == nil || *timeout < 0 || int64(*timeout) > reactloops.SubAgentMaxWaitTimeout.Milliseconds() {
						return fmt.Errorf("timeout_ms must be an integer between 0 and %d", reactloops.SubAgentMaxWaitTimeout.Milliseconds())
					}
				}
			}
			return nil
		},
		ActionHandler: func(loop *reactloops.ReActLoop, action *aicommon.Action, op *reactloops.LoopActionHandlerOperator) {
			manager := loop.GetSubAgentManager()
			if manager == nil {
				op.Feedback("当前父任务尚未派发子任务。")
				op.Continue()
				return
			}
			ids := action.GetStringSlice("job_ids")
			var result any
			var err error
			var observed []reactloops.SubAgentSnapshot
			switch name {
			case reactloops.SubAgentInspectAction:
				observed, err = manager.Inspect(ids)
				result = observed
			case reactloops.SubAgentCancelAction:
				observed, err = manager.Cancel(ids)
				result = observed
			case reactloops.SubAgentWaitAction:
				timeout := 30000
				if _, exists := action.GetParams()["timeout_ms"]; exists {
					timeout = action.GetInt("timeout_ms")
				}
				if timeout < 0 || int64(timeout) > reactloops.SubAgentMaxWaitTimeout.Milliseconds() {
					err = fmt.Errorf("timeout_ms must be between 0 and %d", reactloops.SubAgentMaxWaitTimeout.Milliseconds())
					break
				}
				// Validate before announcing a wait. The waiting status explains why
				// the parent is blocked; no separate wait stream is added to the log.
				observed, err = manager.Inspect(ids)
				if err != nil {
					break
				}
				seconds := float64(timeout) / 1000
				zh := fmt.Sprintf("等待 %d 个子任务 · %gs 后检查（有进展提前唤醒）", len(observed), seconds)
				en := fmt.Sprintf("Waiting for %d subtasks · check after %gs (woken early on progress)", len(observed), seconds)
				reactloops.EmitStatusI18n(loop, zh, en,
					aicommon.WithStatusCode("subagent.waiting"), aicommon.WithStatusState(aicommon.StatusStateWaiting),
					aicommon.WithStatusDetail(
						"当前没有可继续推进的主任务工作，收到子任务结果或共享证据后继续协调和验收。",
						"No independent parent work is available; continuing coordination and acceptance after sub-task results or shared evidence arrive.",
					))
				observation, waitErr := manager.Wait(op.GetTask().GetContext(), ids, time.Duration(timeout)*time.Millisecond, loop.SubAgentModelSeenRevision(), loop.SubAgentModelSeenEvidenceRevision())
				result, err = observation, waitErr
				if observation != nil {
					observed = observation.Jobs
				}
			}
			if err != nil {
				op.Feedback("Sub-agent observation: " + err.Error())
				zh := "子任务状态操作未完成，请查看任务当前状态。"
				reactloops.EmitStatusI18n(loop, zh, "The sub-task operation did not complete; check the current task state",
					aicommon.WithStatusCode("subagent.observation_failed"), aicommon.WithStatusState(aicommon.StatusStateWarning))
			} else {
				raw, _ := json.Marshal(result)
				op.Feedback(string(raw))
				zh, en, settled := subAgentObservationSummary(observed)
				if observation, ok := result.(*reactloops.SubAgentObservation); ok && observation.Reason == "evidence_available" {
					zh = "子任务已向主任务保存新证据，可据此继续协调。" + zh
					en = "New sub-task evidence is saved in the parent task; continue coordination. " + en
				}
				if observation, ok := result.(*reactloops.SubAgentObservation); ok && observation.TimedOut {
					zh = "本次等待已到时，子任务继续执行。" + zh
					en = "The observation deadline elapsed; child tasks continue. " + en
				}
				if name == reactloops.SubAgentCancelAction {
					zh = "已请求取消所选子任务。" + zh
					en = "Cancellation requested for the selected sub-tasks. " + en
				}
				// A wait is a transient status, not a report entry. Consecutive waits
				// must not keep appending identical summaries to the log stream.
				if name != reactloops.SubAgentWaitAction {
					loopInfraActionFinish(loop, loopInfraNodeSubReactReport, zh)
				}
				reactloops.EmitStatusI18n(loop, zh, en, aicommon.WithStatusCode("subagent.observed"),
					aicommon.WithStatusProgress(int64(settled), int64(len(observed)), "task"))
			}
			op.Continue()
		},
	}
}

// Only display factual lifecycle counts; a delivered answer is not a terminal
// child result, and a finished child is not necessarily a successful one.
func subAgentObservationSummary(jobs []reactloops.SubAgentSnapshot) (string, string, int) {
	counts := make(map[string]int)
	for _, job := range jobs {
		counts[job.State]++
	}
	var zh, en []string
	settled := 0
	for _, state := range []struct{ key, zh, en string }{
		{"queued", "排队中", "queued"}, {"preparing", "准备中", "preparing"},
		{"running", "执行中", "running"}, {"cancelling", "取消中", "cancelling"},
		{"completed", "已完成", "completed"}, {"failed", "失败", "failed"},
		{"cancelled", "已取消", "cancelled"}, {"timed_out", "执行超时", "execution timed out"},
	} {
		count := counts[state.key]
		if count == 0 {
			continue
		}
		zh = append(zh, fmt.Sprintf("%d 个%s", count, state.zh))
		en = append(en, fmt.Sprintf("%d %s", count, state.en))
		switch state.key {
		case "completed", "failed", "cancelled", "timed_out":
			settled += count
		}
	}
	if len(jobs) == 0 {
		return "没有选中的子任务。", "No sub-tasks selected.", 0
	}
	return "子任务状态：" + strings.Join(zh, "，") + "。", "Sub-tasks: " + strings.Join(en, ", ") + ".", settled
}

var loopAction_InspectSubAgents = subAgentControlAction(reactloops.SubAgentInspectAction,
	"立即查看子任务的排队、执行和终态，返回实际活动及已保存结果引用。无新进展时避免反复查询，优先推进可执行的协调工作。")
var loopAction_WaitSubAgents = subAgentControlAction(reactloops.SubAgentWaitAction,
	"等待子任务结果或显式 save_evidence 新发现，默认最多 30 秒；所选任务共享新证据、完成或父任务取消时提前返回。超时只返回当前进展，子任务继续执行。无可推进的协调或验收工作时使用，返回后再决定下一步。")
var loopAction_CancelSubAgents = subAgentControlAction(reactloops.SubAgentCancelAction,
	"请求取消所选子任务。排队任务不再执行，运行任务停止前保持取消中；确认终态并接收结果后再结束主任务。")
