package loop_default

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/promptloader"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

var instruction = promptloader.MustLoad("ai/aid/aireact/reactloops/loop_default/prompts/instruction.txt")

var outputExample = promptloader.MustLoad("ai/aid/aireact/reactloops/loop_default/prompts/output_example.txt")

var codingInstruction = promptloader.MustLoad("mainloop/coding/instruction.txt")
var codingOutputExample = promptloader.MustLoad("mainloop/coding/output_example.txt")

func promptOptions(cfg aicommon.AICallerConfigIf) []reactloops.ReActLoopOption {
	if typed, ok := cfg.(*aicommon.Config); ok && typed.AgentMode == ypb.AgentModeCoding {
		return []reactloops.ReActLoopOption{
			reactloops.WithPersistentInstruction(codingInstruction),
			// Coding examples must not append unrelated registered focus-mode examples.
			reactloops.WithOutputExampleContextProvider(func(*reactloops.ReActLoop, string) (string, error) {
				return codingOutputExample, nil
			}),
		}
	}
	return []reactloops.ReActLoopOption{
		reactloops.WithPersistentInstruction(instruction),
		reactloops.WithOutputExample(outputExample),
	}
}

var reactiveDataTemplate = promptloader.MustLoad("ai/aid/aireact/reactloops/loop_default/prompts/reactive_data.txt")

const reActPostSummary = `
请根据实际执行记录给出收尾答复，严格遵守当前用户请求的语言、长度、格式和文件输出限制，禁止 Emoji。
用户要求几行简短说明时，只输出几行；用户要求完整报告时才展开结构化报告。不要把以下内部核对项变成用户必须阅读的章节，不要因收尾而额外创建用户禁止的文件。
以下是回答前的内部事实核对，不是强制输出模板：

先核对本次目标、完成情况和核心产出。finish 是模型的完成声明, 不自动证明目标已完成; 存在未执行工作或外部阻塞时必须如实写未完成或部分完成。

验收结果与已关闭工作：

将每项用户验收要求对应到实际产出和 Observation/交付物位置。存在 TODO 历史时逐项对应 id、outcome、关闭所依据的证据; 不另写一套故事, 不把 deferred 算作执行完成。当前上下文缺少 TODO 明细时, 内部标记“TODO 明细未提供, 无法逐项核对”; 不得推断本次没有 TODO 或未启用 todo_delta, 不编造 id 或工具调用。

仍未完成的工作：

核对 timeline、evidence、工具结果和已投递答复中, 属于当前目标却没有作为开放 TODO 被执行关闭的具体对象, 以及仍受外部阻塞的 deferred 项。逐项核对对象、原目标、缺少的执行/验证、阻塞及恢复条件。对用户只按其要求的篇幅说明影响结论的未完成项。存在漏项时说明为何未在 finish 前 add 并执行, 本次不得称为全部完成; 没有则无需额外输出空章节。

禁止设置“可选后续”“不属于本次完成条件”“下一步建议”等章节来降级范围内未执行的工作。不要用“主产出已交付”“深度优先”“置信已够”解释遗漏, 不虚构检查结果。严格保留提交接口的实际 receipt/status；unmatched、accepted=false 或失败不能总结为 accepted。

`

func buildPostSummaryPrompt(userInput string) string {
	return fmt.Sprintf("%s\n当前任务的原始用户请求（其中的输出约束必须保留）：\n%s", reActPostSummary, userInput)
}

// resolveMaxIterations computes the iteration ceiling for a loop from the
// caller config. When goal mode is enabled it raises a too-small ceiling to
// GoalMinIterations + buffer via EnsureGoalModeMaxIterations, so the finish
// gate can actually open before the loop exhausts its iterations. This is the
// single loop-level resolution point; the gRPC entry point
// (ConvertYPBAIStartParamsToReActConfig) performs the same bump on the config
// field as an idempotent safety net, so both programmatic and gRPC entry paths
// are covered regardless of which one runs first.
func resolveMaxIterations(cfg aicommon.AICallerConfigIf) int {
	if cfg == nil {
		return 100
	}
	maxIterations := cfg.GetMaxIterationCount()
	if typedCfg, ok := cfg.(*aicommon.Config); ok && typedCfg.GetEnableGoalMode() {
		maxIterations = aicommon.EnsureGoalModeMaxIterations(maxIterations, typedCfg.GetGoalMinIterations())
	}
	if maxIterations <= 0 {
		return 100
	}
	return int(maxIterations)
}

func buildDefaultReactiveDataBuilder() reactloops.ReActLoopOption {
	return reactloops.WithReactiveDataBuilder(func(loop *reactloops.ReActLoop, feedbacker *bytes.Buffer, nonce string) (string, error) {
		feedback := feedbacker.String()
		// Native tool results already carry the choices in the conversation.
		// Text feedback alone would lose them after one independent action.
		if !loop.FunctionCallModeEnabled() {
			if pending := loop.PendingWorkspaceSelection(loop.GetCurrentTask()); pending != "" && !strings.Contains(feedback, pending) {
				feedback += "\n" + pending
			}
		}
		renderMap := map[string]any{
			"Nonce":            nonce,
			"FeedbackMessages": feedback,
		}
		return utils.RenderTemplate(reactiveDataTemplate, renderMap)
	})
}

// NewLoop creates a named specialization of the general-purpose loop.
// It retains the default actions, initialization, prompts and completion hooks.
func NewLoop(name string, r aicommon.AIInvokeRuntime, opts ...reactloops.ReActLoopOption) (*reactloops.ReActLoop, error) {
	preset := []reactloops.ReActLoopOption{
		reactloops.WithFunctionCallActionVariants(),
		reactloops.WithAllowRAG(true),
		reactloops.WithAllowToolCall(true),
		reactloops.WithAllowAIForge(true),
		reactloops.WithAllowPlanAndExec(true),
		reactloops.WithPlanExecActionType(schema.AI_REACT_LOOP_ACTION_REQUEST_PLAN_EXECUTION),
		reactloops.WithInitTask(buildInitTask(r)),
		reactloops.WithAllowUserInteract(r.GetConfig().GetAllowUserInteraction()),
		reactloops.WithMaxIterations(resolveMaxIterations(r.GetConfig())),
		buildDefaultReactiveDataBuilder(),
		reactloops.WithOnPostIteraction(func(loop *reactloops.ReActLoop, iteration int, task aicommon.AIStatefulTask, isDone bool, reason any, operator *reactloops.OnPostIterationOperator) {
			if !isDone {
				return
			}
			lastAction := loop.GetLastValidAction()
			if lastAction == nil {
				log.Warnf("iteration %d: skip final summary because last action is empty", iteration)
				return
			}
			if lastAction.ActionType == schema.AI_REACT_LOOP_ACTION_DIRECTLY_ANSWER {
				log.Infof("iteration %d: action is directly answer, exiting loop and returning final answer", iteration)
				return
			}
			if lastAction.ActionType == schema.AI_REACT_LOOP_ACTION_REQUEST_PLAN || lastAction.ActionType == schema.AI_REACT_LOOP_ACTION_REQUEST_PLAN_EXECUTION {
				// Coordinator owns the review panel and final report. Another
				// model summary here delays the root task's terminal event.
				return
			}
			pending := loop.PendingWorkspaceSelection(task)
			if pending == "" && strings.TrimSpace(loop.Get("intent_hint")) == "simple_query" {
				log.Infof("iteration %d: simple query task, skip post-iteration summary", iteration)
				return
			}

			query := buildPostSummaryPrompt(task.GetUserInput())
			if pending != "" {
				query = "本轮工作区归属未变。答复中列出候选名称和 ID，没有候选则直接说明，等待用户下一轮指示。\n" + pending + "\n" + query
			}
			directlySummary, _ := loop.GetInvoker().DirectlyAnswer(task.GetContext(), query, nil, nil)
			if directlySummary != "" {
				loop.GetInvoker().AddToTimeline("final_summary", directlySummary)
			}
		}),
	}

	preset = append(preset, promptOptions(r.GetConfig())...)
	preset = append(preset, opts...)
	loop, err := reactloops.NewReActLoop(name, r, preset...)
	return loop, err
}

func init() {
	err := reactloops.RegisterLoopFactory(
		schema.AI_REACT_LOOP_NAME_DEFAULT,
		func(r aicommon.AIInvokeRuntime, opts ...reactloops.ReActLoopOption) (*reactloops.ReActLoop, error) {
			return NewLoop(schema.AI_REACT_LOOP_NAME_DEFAULT, r, opts...)
		},
		reactloops.WithLoopDescription("General-purpose assistant mode for mixed tasks, combining reasoning, tools, RAG, and AI forges."),
		reactloops.WithLoopDescriptionZh("通用助手模式：适合处理混合型任务，综合使用推理、工具、RAG 与 AI 蓝图完成工作。"),
		reactloops.WithLoopUsagePrompt("Use as the primary fallback mode when the request does not require a specialized focused mode. Suitable for broad problem solving, multi-step coordination, and direct responses."),
		reactloops.WithLoopOutputExample(`
* When the task is general and no specialized focused mode is needed:
  {"@action": "default", "human_readable_thought": "The request is broad, so I will continue in the default assistant mode and solve it step by step"}
`),
		reactloops.WithLoopIsHidden(true),
		reactloops.WithVerboseName("Default Assistant"),
		reactloops.WithVerboseNameZh("默认助手模式"),
	)
	if err != nil {
		log.Errorf("build default react loop failed: %v", err)
	}
}

// BaseOptions supplies shared prompt materials and iteration limits without
// selecting a role, initialization policy, or PLAN implementation.
func BaseOptions(cfg aicommon.AICallerConfigIf) []reactloops.ReActLoopOption {
	return append(promptOptions(cfg),
		reactloops.WithMaxIterations(resolveMaxIterations(cfg)),
		buildDefaultReactiveDataBuilder(),
	)
}
