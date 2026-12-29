package loop_default

import (
	"bytes"
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/mock"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	_ "github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops/loopinfra"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/schema"
)

// postIterationTestInvoker 记录 post-iteration 总结钩子对 invoker 的调用，
// 用于断言最终总结是否生成。
type postIterationTestInvoker struct {
	*mock.MockInvoker

	mu                  sync.Mutex
	directAnswerQueries []string
	timelineEntries     map[string][]string
}

func newPostIterationTestInvoker(cb aicommon.AICallbackType) *postIterationTestInvoker {
	ctx := context.Background()
	base := mock.NewMockInvoker(ctx)
	base.SetConfig(aicommon.NewConfig(
		ctx,
		aicommon.WithAICallback(cb),
		aicommon.WithDisallowMCPServers(true),
		aicommon.WithDisableSessionTitleGeneration(true),
		aicommon.WithDisableIntentRecognition(true),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithGenerateReport(false),
		aicommon.WithDisableDynamicPlanning(true),
	))
	return &postIterationTestInvoker{
		MockInvoker:     base,
		timelineEntries: make(map[string][]string),
	}
}

func (i *postIterationTestInvoker) DirectlyAnswer(ctx context.Context, query string, tools []*aitool.Tool, opts ...any) (string, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.directAnswerQueries = append(i.directAnswerQueries, query)
	return "mocked final summary", nil
}

func (i *postIterationTestInvoker) AddToTimeline(entry, content string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.timelineEntries[entry] = append(i.timelineEntries[entry], content)
}

func (i *postIterationTestInvoker) AddToTimelineWithPromptProjection(entry, displayContent, _ string) {
	i.AddToTimeline(entry, displayContent)
}

func (i *postIterationTestInvoker) directAnswerCalls() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return len(i.directAnswerQueries)
}

func (i *postIterationTestInvoker) timelineValues(entry string) []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return append([]string(nil), i.timelineEntries[entry]...)
}

// newPostIterationTestLoop 通过注册的 default loop 工厂构建循环，
// 关闭与本次断言无关的能力，只保留 post-iteration 总结钩子的行为。
func newPostIterationTestLoop(t *testing.T, invoker *postIterationTestInvoker, extraOpts ...reactloops.ReActLoopOption) *reactloops.ReActLoop {
	t.Helper()
	opts := []reactloops.ReActLoopOption{
		reactloops.WithAllowRAG(false),
		reactloops.WithAllowToolCall(false),
		reactloops.WithAllowAIForge(false),
		reactloops.WithAllowPlanAndExec(false),
		reactloops.WithAllowUserInteract(false),
	}
	opts = append(opts, extraOpts...)
	loop, err := reactloops.CreateLoopByName(schema.AI_REACT_LOOP_NAME_DEFAULT, invoker, opts...)
	require.NoError(t, err)
	return loop
}

// scriptedCallback 按调用次序依次返回脚本化的 AI 响应。
// 无开放 TODO 时，首次 finish 即可退出。
func scriptedCallback(responses ...string) aicommon.AICallbackType {
	var mu sync.Mutex
	callCount := 0
	return func(i aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
		mu.Lock()
		idx := callCount
		callCount++
		mu.Unlock()
		if idx >= len(responses) {
			idx = len(responses) - 1
		}
		rsp := i.NewAIResponse()
		rsp.EmitOutputStream(bytes.NewBufferString(responses[idx]))
		rsp.Close()
		return rsp, nil
	}
}

// TestDefaultLoop_PostIterationSkipsSummaryAfterDirectlyAnswer 是本次改动的回归测试：
// 循环以 directly_answer -> finish 收尾时，post-iteration 钩子必须通过
// GetLastValidAction 看到 finish 之前的 directly_answer，从而跳过最终总结。
// 旧实现使用 GetLastAction 只会看到 finish 记录，导致直接回答后仍多余地生成总结。
func TestDefaultLoop_PostIterationSkipsSummaryAfterDirectlyAnswer(t *testing.T) {
	invoker := newPostIterationTestInvoker(scriptedCallback(
		`{"@action": "directly_answer", "answer_payload": "最终答案"}`,
		`{"@action": "finish", "answer": "done"}`,
	))
	loop := newPostIterationTestLoop(t, invoker)

	err := loop.Execute("post-iteration-skip-task", context.Background(), "回答一个问题")
	require.NoError(t, err)

	require.Equal(t, 0, invoker.directAnswerCalls(),
		"last valid action is directly_answer; post-iteration summary must be skipped")
	require.Empty(t, invoker.timelineValues("final_summary"),
		"no final_summary timeline entry should be recorded after directly_answer")

	lastValid := loop.GetLastValidAction()
	require.NotNil(t, lastValid)
	require.Equal(t, schema.AI_REACT_LOOP_ACTION_DIRECTLY_ANSWER, lastValid.ActionType)
}

// TestDefaultLoop_PostIterationGeneratesSummaryAfterOtherAction 是对照场景：
// 收尾前最后一次有效 action 不是 directly_answer 时，post-iteration 钩子必须
// 调用 invoker.DirectlyAnswer 生成最终总结，并写入 final_summary 时间线。
func TestDefaultLoop_PostIterationGeneratesSummaryAfterOtherAction(t *testing.T) {
	invoker := newPostIterationTestInvoker(scriptedCallback(
		`{"@action": "record_note", "note": "做了一些工作"}`,
		`{"@action": "finish", "answer": "done"}`,
	))
	loop := newPostIterationTestLoop(t, invoker,
		reactloops.WithRegisterLoopAction(
			"record_note",
			"Record a note for testing",
			nil,
			nil,
			func(loop *reactloops.ReActLoop, action *aicommon.Action, operator *reactloops.LoopActionHandlerOperator) {
				operator.Continue()
			},
		),
	)

	err := loop.Execute("post-iteration-summary-task", context.Background(), "执行一个任务")
	require.NoError(t, err)

	require.Equal(t, 1, invoker.directAnswerCalls(),
		"last valid action is not directly_answer; post-iteration summary must be generated")
	require.Equal(t, buildPostSummaryPrompt("执行一个任务"), invoker.directAnswerQueries[0],
		"summary must use the post-summary prompt")
	require.Contains(t, invoker.timelineValues("final_summary"), "mocked final summary",
		"summary result must be recorded to the final_summary timeline entry")
}

func TestDefaultLoopFinalSummaryPreservesUserOutputConstraints(t *testing.T) {
	for _, query := range []string{"只输出几行简短收尾，不要生成正式报告", "生成完整报告", "不要生成本地文件"} {
		invoker := newPostIterationTestInvoker(scriptedCallback(`{"@action":"record_note"}`, `{"@action":"finish"}`))
		loop := newPostIterationTestLoop(t, invoker, reactloops.WithRegisterLoopAction("record_note", "record", nil, nil, func(_ *reactloops.ReActLoop, _ *aicommon.Action, op *reactloops.LoopActionHandlerOperator) {
			op.Continue()
		}))
		require.NoError(t, loop.Execute("output-constraints", context.Background(), query))
		require.Equal(t, 1, invoker.directAnswerCalls())
		require.Contains(t, invoker.directAnswerQueries[0], query)
		require.Contains(t, invoker.directAnswerQueries[0], "不是强制输出模板")
	}
}

func scriptedNativeToolCallback(batches ...[]*aispec.ToolCall) aicommon.AICallbackType {
	var mu sync.Mutex
	callCount := 0
	return func(i aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
		mu.Lock()
		idx := callCount
		callCount++
		mu.Unlock()
		if idx >= len(batches) {
			idx = len(batches) - 1
		}
		wire := aispec.NewDefaultAIConfig(req.GetExtraSpecOpts()...)
		rsp := i.NewAIResponse()
		if wire.ToolCallCallback != nil {
			wire.ToolCallCallback(batches[idx])
		}
		if wire.FinishReasonCallback != nil {
			wire.FinishReasonCallback("tool_calls", []byte(`{"finish_reason":"tool_calls"}`))
		}
		rsp.Close()
		return rsp, nil
	}
}

func TestDefaultLoop_PostIterationSkipsSummaryAfterDirectlyAnswerThenTodoClose(t *testing.T) {
	invoker := newPostIterationTestInvoker(scriptedNativeToolCallback(
		[]*aispec.ToolCall{
			{
				Index: 0,
				ID:    "call_todo_add",
				Type:  "function",
				Function: aispec.FuncReturn{
					Name:      "adjust_todolist",
					Arguments: `{"todo_delta":{"add":[{"id":"bind-workspace","text":"等待用户选择工作区后绑定"}],"current":"bind-workspace"}}`,
				},
			},
			{
				Index: 1,
				ID:    "call_answer",
				Type:  "function",
				Function: aispec.FuncReturn{
					Name:      "directly_answer",
					Arguments: `{"answer_payload":"未变更归属：本轮未选择工作区，回复候选名称或 ID 即可绑定。"}`,
				},
			},
		},
		[]*aispec.ToolCall{
			{
				Index: 0,
				ID:    "call_todo_close",
				Type:  "function",
				Function: aispec.FuncReturn{
					Name:      "adjust_todolist",
					Arguments: `{"todo_delta":{"close":[{"id":"bind-workspace","outcome":"deferred","reason":"用户跳过了工作区选择，等待下一轮指示"}]}}`,
				},
			},
			{
				Index: 1,
				ID:    "call_finish",
				Type:  "function",
				Function: aispec.FuncReturn{
					Name:      "finish",
					Arguments: `{}`,
				},
			},
		},
	))
	loop := newPostIterationTestLoop(t, invoker, reactloops.WithFunctionCallMode(true))

	err := loop.Execute("post-iteration-skip-after-todo-close", context.Background(), "把本对话加入工作区")
	require.NoError(t, err)
	require.Equal(t, 0, invoker.directAnswerCalls(),
		"trailing adjust_todolist close after directly_answer must not trigger a duplicate final_summary")
	require.Empty(t, invoker.timelineValues("final_summary"))
}

func TestDefaultLoop_PostIterationSkipsSummaryAfterDirectlyAnswerThenManageClarificationDefer(t *testing.T) {
	invoker := newPostIterationTestInvoker(scriptedCallback(
		`{"@action":"ask_for_clarification_async","questions":[{"id":"q1","title":"确认扫描范围","prompt":"是否包含测试子域名？","options":[{"id":"yes","label":"是"},{"id":"no","label":"否"}]}]}`,
		`{"@action":"directly_answer","answer_payload":"主域名资产梳理已完成；如需扩展至测试子域名可在上方提问卡继续选择。"}`,
		`{"@action":"manage_clarification","clarification_op":"defer","resolve_reason":"主域名交付已完成，测试子域名留待后续按需触发"}`,
		`{"@action":"finish"}`,
	))
	cfg := invoker.GetConfig().(*aicommon.Config)
	cfg.AllowRequireForUserInteract = true
	require.NoError(t, aicommon.WithPerTaskUserInteractiveLimitedTimes(10)(cfg))
	require.NoError(t, aicommon.WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`)(cfg))

	loop := newPostIterationTestLoop(t, invoker, reactloops.WithAllowUserInteract(true))
	err := loop.Execute("post-iteration-skip-after-clarification-defer", context.Background(), "梳理主域名资产")
	require.NoError(t, err)
	require.Equal(t, 0, invoker.directAnswerCalls(),
		"trailing manage_clarification(defer) after directly_answer must not trigger a duplicate final_summary")
	require.Empty(t, invoker.timelineValues("final_summary"))
}
