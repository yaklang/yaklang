package coordinator

import (
	"bytes"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/promptloader"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
)

var workerInstruction = promptloader.MustLoad("ai/aid/coordinator/worker_instruction.txt")

// NewWorkerLoop is the only execution loop in the new PLAN architecture.
// It shares session evidence and the ordinary tool policy, but cannot spawn
// planners, specialized loops, blueprints or generic subagent runtimes.
func NewWorkerLoop(r aicommon.AIInvokeRuntime, opts ...reactloops.ReActLoopOption) (*reactloops.ReActLoop, error) {
	if cfg, ok := r.GetConfig().(*aicommon.Config); ok {
		_ = aicommon.WithAllowRequireForUserInteract(false)(cfg)
		cfg.SetClarificationPolicy(func() (bool, bool, int64) { return false, false, 0 })
		_ = aicommon.WithLiteForgeExecutor(executeNativeHelper)(cfg)
		_ = aicommon.WithAiAgreeRiskControl(NativeRiskReview)(cfg)
	}
	preset := append([]reactloops.ReActLoopOption{}, opts...)
	preset = append(preset,
		reactloops.WithFunctionCallActionVariants(),
		reactloops.WithAllowUserInteract(false),
		reactloops.WithAllowPlanAndExec(false), reactloops.WithAllowAIForge(false), reactloops.WithAllowToolCall(true),
		reactloops.WithPersistentInstruction(workerInstruction),
		reactloops.WithReactiveDataBuilder(func(_ *reactloops.ReActLoop, b *bytes.Buffer, _ string) (string, error) { return b.String(), nil }),
		reactloops.WithDisablePeriodicVerification(true),
		reactloops.WithDisableLoopPerception(true),
		reactloops.WithActionFilter(func(a *reactloops.LoopAction) bool {
			switch a.ActionType {
			case "submit_task_result", "finish", "save_evidence", "adjust_todolist", "require_tool", "directly_call_tool", "ask_for_clarification", "ask_for_clarification_async", "render_ui", "load_ui_components", "search_ui_components", schema.AI_REACT_LOOP_ACTION_LOADING_SKILLS, "change_skill_view_offset", "load_skill_resources", "search_capabilities":
				return true
			}
			return false
		}),
		actionSubmitTaskResult(),
	)
	loop, err := reactloops.NewReActLoop("pe_task", r, preset...)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"directly_answer", "request_plan", "request_plan_and_execution", "require_ai_blueprint", "dispatch_sub_react_agents", "inspect_sub_react_agents", "wait_sub_react_agents", "cancel_sub_react_agents", "report_generating", "load_capability"} {
		loop.RemoveAction(name)
	}
	if err := configureWorkerFinish(loop); err != nil {
		return nil, err
	}
	if err := configureWorkerDiscovery(loop); err != nil {
		return nil, err
	}
	return loop, nil
}

func tdaReadOnlyToolPolicy() reactloops.ReActLoopOption {
	return reactloops.WithToolInvokeGuard(func(name string, _ aitool.InvokeParams) (bool, string) {
		if name == "cybersecurity-risk" {
			return false, "TDA 威胁研判任务为只读任务，禁止向风险库写入记录；请仅基于 TDA 查询结果给出建议。"
		}
		return true, ""
	})
}
