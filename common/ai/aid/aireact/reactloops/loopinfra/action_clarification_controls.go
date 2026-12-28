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

func clarificationControlOptions(native bool) []aitool.ToolOption {
	return []aitool.ToolOption{
		aitool.WithStringParam(
			"clarification_op",
			aitool.WithParam_Description("操作类型：list 查看追问状态，wait 等待用户回答，resolve 自行解决并关闭提问卡，defer 保留提问卡留待后续任务并允许当前任务 finish"),
			aitool.WithParam_EnumString("list", "wait", "resolve", "defer"),
			aitool.WithParam_Required(native),
		),
		aitool.WithStringArrayParam(
			"request_ids",
			aitool.WithParam_Description("目标异步追问的 requestId 列表；省略时默认选择当前任务全部未决追问（list 返回全部已登记追问）。"),
		),
		aitool.WithIntegerParam(
			"timeout_ms",
			aitool.WithParam_Description(fmt.Sprintf("仅 wait 可用：等待上限（毫秒，范围 0 至 %d，默认 30000）；用户提交/跳过/取消后立即唤醒，超时不关闭提问。", aicommon.ClarificationMaxWaitTimeout.Milliseconds())),
		),
		aitool.WithStringParam(
			"resolve_reason",
			aitool.WithParam_Description("resolve 或 defer 必填：说明已通过上下文/工具自行确认的依据，或当前任务已完整交付将可选追问留待后续的原因。"),
		),
	}
}

type parsedClarificationControl struct {
	op         string
	requestIDs []string
	timeoutMS  int
	reason     string
}

func parseClarificationControlAction(action *aicommon.Action) (parsedClarificationControl, error) {
	out := parsedClarificationControl{timeoutMS: 30000}
	rawOp, hasOp := lookupCanonicalActionParam(action, "clarification_op")
	if !hasOp {
		return out, fmt.Errorf("clarification_op is required (one of: list, wait, resolve, defer)")
	}
	op, ok := rawOp.(string)
	if !ok {
		return out, fmt.Errorf("clarification_op must be a string")
	}
	op = strings.TrimSpace(op)
	switch op {
	case "list", "wait", "resolve", "defer":
		out.op = op
	default:
		return out, fmt.Errorf("unsupported clarification_op %q (expected list, wait, resolve, or defer)", op)
	}

	if rawIDs, exists := lookupCanonicalActionParam(action, "request_ids"); exists && rawIDs != nil {
		encoded, err := json.Marshal(rawIDs)
		var ids []string
		if err != nil || json.Unmarshal(encoded, &ids) != nil || ids == nil {
			return out, fmt.Errorf("request_ids must be an array of strings")
		}
		for _, id := range ids {
			trimmed := strings.TrimSpace(id)
			if trimmed == "" {
				return out, fmt.Errorf("request_ids cannot contain an empty ID")
			}
			out.requestIDs = append(out.requestIDs, trimmed)
		}
	}

	if rawTimeout, exists := lookupCanonicalActionParam(action, "timeout_ms"); exists && rawTimeout != nil {
		encoded, err := json.Marshal(rawTimeout)
		var timeout *int
		if err != nil || json.Unmarshal(encoded, &timeout) != nil || timeout == nil ||
			*timeout < 0 || int64(*timeout) > aicommon.ClarificationMaxWaitTimeout.Milliseconds() {
			return out, fmt.Errorf("timeout_ms must be an integer between 0 and %d", aicommon.ClarificationMaxWaitTimeout.Milliseconds())
		}
		out.timeoutMS = *timeout
	}

	if rawReason, exists := lookupCanonicalActionParam(action, "resolve_reason"); exists && rawReason != nil {
		reason, ok := rawReason.(string)
		if !ok {
			return out, fmt.Errorf("resolve_reason must be a string")
		}
		out.reason = strings.TrimSpace(reason)
	}
	if (out.op == "resolve" || out.op == "defer") && out.reason == "" {
		return out, fmt.Errorf("resolve_reason is required when clarification_op is %q", out.op)
	}
	return out, nil
}

var manageClarificationAction = &reactloops.LoopAction{
	ActionType: reactloops.ClarificationManageAction,
	Description: "管理当前任务已发出的异步追问（ask_for_clarification_async）。任务结束前若仍有未决异步追问，须通过本动作处理：" +
		"list 查看追问状态；wait 等待用户作答（默认 30 秒，用户作答后立即唤醒，适用于后续执行仍依赖答案的场景）；" +
		"resolve 自行解决并关闭前端提问卡片（已从上下文/工具确认答案或不再需要作答时使用，须填 resolve_reason）；" +
		"defer 保留前端提问卡并脱离当前任务（仅当当前独立交付物已全部完成、追问仅为可选后续补充时使用，须填 resolve_reason，用户稍后作答将自动作为新任务执行）。",
	Options:       clarificationControlOptions(false),
	NativeOptions: clarificationControlOptions(true),
	ActionVerifier: func(loop *reactloops.ReActLoop, action *aicommon.Action) error {
		if !loop.CanManageClarifications() {
			return fmt.Errorf("clarification management is unavailable in this loop")
		}
		req, err := parseClarificationControlAction(action)
		if err != nil {
			return err
		}
		if req.op == "wait" && !loop.CanWaitForClarification() {
			return fmt.Errorf("blocking wait on user clarification is disabled in this mode; continue independent work, or use clarification_op=\"resolve\" / \"defer\" when ready to finish")
		}
		return nil
	},
	ActionHandler: func(loop *reactloops.ReActLoop, action *aicommon.Action, op *reactloops.LoopActionHandlerOperator) {
		defer op.Continue()
		if err := action.WaitParseResult(toolBatchVerifierContext(loop)); err != nil {
			op.Feedback("invalid manage_clarification request")
			return
		}
		req, err := parseClarificationControlAction(action)
		if err != nil {
			op.Feedback(err.Error())
			return
		}
		if req.op == "wait" && !loop.CanWaitForClarification() {
			op.Feedback("当前模式禁止阻塞等待用户回答；请继续独立工作，或在当前工作全部完成后使用 clarification_op=\"resolve\" / \"defer\" 处理未决追问。")
			return
		}
		mgr := loop.GetClarificationManager()
		if mgr == nil {
			if cfg, ok := loop.GetConfig().(*aicommon.Config); ok && op.GetTask() != nil {
				mgr = cfg.GetClarificationManager(op.GetTask().GetId())
			}
		}
		if mgr == nil {
			op.Feedback("当前任务没有已登记的异步追问。")
			return
		}

		switch req.op {
		case "list":
			items, inspectErr := mgr.Inspect(req.requestIDs)
			if inspectErr != nil {
				op.Feedback(inspectErr.Error())
				return
			}
			raw, _ := json.Marshal(items)
			op.Feedback(string(raw))

		case "wait":
			observed, inspectErr := mgr.Inspect(req.requestIDs)
			if inspectErr != nil {
				op.Feedback(inspectErr.Error())
				return
			}
			pendingCount := 0
			for _, item := range observed {
				if item.NeedsResolution() {
					pendingCount++
				}
			}
			if pendingCount == 0 {
				raw, _ := json.Marshal(&aicommon.ClarificationObservation{
					Reason:    "all_settled",
					Questions: observed,
				})
				op.Feedback(string(raw))
				return
			}
			seconds := float64(req.timeoutMS) / 1000
			reactloops.EmitStatusI18n(
				loop,
				fmt.Sprintf("等待用户回答 %d 个追问 · %gs 后检查（作答后立即继续）", pendingCount, seconds),
				fmt.Sprintf("Waiting for %d clarification(s) · check after %gs (resumes immediately on reply)", pendingCount, seconds),
				aicommon.WithStatusCode("clarification.waiting"),
				aicommon.WithStatusState(aicommon.StatusStateWaiting),
				aicommon.WithStatusDetail(
					"独立前置工作已完成，正在等待用户确认或选择后再继续执行。",
					"Independent work is complete; waiting for user confirmation or selection before continuing.",
				),
			)
			waitCtx := loop.GetConfig().GetContext()
			if task := op.GetTask(); task != nil && task.GetContext() != nil {
				waitCtx = task.GetContext()
			}
			observation, waitErr := func() (*aicommon.ClarificationObservation, error) {
				suppressWatchdog := !loop.DisablePeriodicVerification
				loop.BeginToolActivity()
				if suppressWatchdog {
					loop.BeginVerificationWatchdogToolSuppression()
				}
				defer func() {
					if suppressWatchdog {
						loop.EndVerificationWatchdogToolSuppression()
					}
					loop.EndToolActivity()
				}()
				return mgr.Wait(waitCtx, req.requestIDs, time.Duration(req.timeoutMS)*time.Millisecond)
			}()
			if waitErr != nil {
				op.Feedback("clarification wait: " + waitErr.Error())
				reactloops.EmitStatusI18n(
					loop,
					"追问等待未完成，请检查任务当前状态。",
					"Clarification wait did not complete; check the current task state.",
					aicommon.WithStatusCode("clarification.observation_failed"),
					aicommon.WithStatusState(aicommon.StatusStateWarning),
				)
				return
			}
			raw, _ := json.Marshal(observation)
			op.Feedback(string(raw))
			if observation != nil && observation.TimedOut {
				reactloops.EmitStatusI18n(
					loop,
					"本次追问等待已到时，用户尚未提交回答。",
					"The wait interval elapsed; clarification is still awaiting user input.",
					aicommon.WithStatusCode("clarification.observed"),
				)
			} else {
				reactloops.EmitStatusI18n(
					loop,
					"用户追问状态已更新，继续执行。",
					"Clarification status updated; continuing execution.",
					aicommon.WithStatusCode("clarification.observed"),
				)
			}

		case "resolve":
			updated, resolveErr := mgr.Resolve(req.requestIDs, aicommon.ClarificationResolutionResolved, req.reason)
			if resolveErr != nil {
				op.Feedback(resolveErr.Error())
				return
			}
			raw, _ := json.Marshal(updated)
			op.Feedback(string(raw))

		case "defer":
			updated, deferErr := mgr.Resolve(req.requestIDs, aicommon.ClarificationResolutionDeferred, req.reason)
			if deferErr != nil {
				op.Feedback(deferErr.Error())
				return
			}
			raw, _ := json.Marshal(updated)
			op.Feedback(string(raw))
		}
	},
}
