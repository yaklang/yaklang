package loopinfra

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/mock"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/schema"
)

type backgroundProjectedInvoker struct{ *mock.MockInvoker }

func (i *backgroundProjectedInvoker) AddToTimelineWithPromptProjection(entry, display, _ string) {
	i.AddToTimeline(entry, display)
}

func TestBackgroundDispatchActions_RejectMalformedSelectors(t *testing.T) {
	inv := mock.NewMockInvoker(context.Background())
	loop := reactloops.NewMinimalReActLoop(inv.GetConfig(), inv)
	defer loop.Release()
	parse := func(payload string) *aicommon.Action {
		action, err := aicommon.ExtractAction(payload, reactloops.SubAgentCancelAction, reactloops.SubAgentWaitAction)
		require.NoError(t, err)
		return action
	}
	for _, selector := range []string{`"one-job"`, `null`, `[1]`, `[""]`, `{}`} {
		action := parse(`{"@action":"cancel_sub_react_agents","job_ids":` + selector + `}`)
		require.Error(t, loopAction_CancelSubAgents.ActionVerifier(loop, action), selector)
	}
	for _, timeout := range []string{`null`, `"30"`, `1.5`, `-1`, `600001`} {
		action := parse(`{"@action":"wait_sub_react_agents","timeout_ms":` + timeout + `}`)
		require.Error(t, loopAction_WaitSubAgents.ActionVerifier(loop, action), timeout)
	}
	for _, params := range []string{``, `,"job_ids":[]`, `,"job_ids":["one-job"],"timeout_ms":0`, `,"timeout_ms":60001`, `,"timeout_ms":600000`} {
		action := parse(`{"@action":"wait_sub_react_agents"` + params + `}`)
		require.NoError(t, loopAction_WaitSubAgents.ActionVerifier(loop, action))
	}
}

func TestBackgroundDispatchActions_ActualLoop(t *testing.T) {
	for _, functionCall := range []bool{false, true} {
		t.Run(fmt.Sprintf("function_call_%v", functionCall), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			release := make(chan struct{})
			started := make(chan struct{}, 1)
			var once sync.Once
			releaseChild := func() { once.Do(func() { close(release) }) }
			defer releaseChild()
			var requests atomic.Int32
			capture := &capturedEvents{}
			var loop *reactloops.ReActLoop
			assertWaitVisibility := func(waits int) {
				t.Helper()
				loop.GetEmitter().WaitForStream()
				var report strings.Builder
				for _, event := range capture.byType(schema.EVENT_TYPE_STREAM) {
					if event.NodeId == "sub_react_agents_wait" {
						t.Fatalf("waiting must not create a dedicated stream event: %s", event.Content)
					}
					if event.NodeId != loopInfraNodeSubReactReport {
						continue
					}
					text := string(event.Content) + string(event.StreamDelta)
					require.NotContains(t, text, "正在等待")
					require.NotContains(t, text, "本次等待已到时")
					report.WriteString(text)
				}
				require.Contains(t, report.String(), "已派发 1 个子任务")
				require.NotContains(t, report.String(), `"job_id"`)
				waiting := 0
				observed := 0
				for _, event := range capture.byType(schema.EVENT_TYPE_STRUCTURED) {
					if strings.Contains(string(event.Content), `"node_id":"sub_react_agents_wait"`) {
						t.Fatalf("waiting must not finish a dedicated wait stream: %s", event.Content)
					}
					if event.NodeId != "status" {
						continue
					}
					var payload aicommon.StatusPayload
					require.NoError(t, json.Unmarshal(event.Content, &payload))
					switch payload.Code {
					case "subagent.waiting":
						waiting++
						require.Equal(t, aicommon.StatusStateWaiting, payload.State)
						require.Equal(t, "等待 1 个子任务 · 0.001s 后检查（有进展提前唤醒）", payload.Value)
						require.NotNil(t, payload.ValueI18n)
						require.Equal(t, "Waiting for 1 subtasks · check after 0.001s (woken early on progress)", payload.ValueI18n.En)
						require.Contains(t, payload.Detail, "当前没有可继续推进的主任务工作")
					case "subagent.observed":
						observed++
					}
				}
				require.Equal(t, waits, waiting, "each wait emits one waiting status")
				require.Equal(t, waits, observed, "each wait emits one result status")
			}
			childName := fmt.Sprintf("background-action-child-%v", functionCall)
			require.NoError(t, reactloops.RegisterLoopFactory(childName, func(inv aicommon.AIInvokeRuntime, opts ...reactloops.ReActLoopOption) (*reactloops.ReActLoop, error) {
				child := reactloops.NewMinimalReActLoop(inv.GetConfig(), inv)
				for _, opt := range opts {
					opt(child)
				}
				reactloops.WithInitTask(func(_ *reactloops.ReActLoop, task aicommon.AIStatefulTask, op *reactloops.InitTaskOperator) {
					started <- struct{}{}
					select {
					case <-release:
						task.SetResult("ACTUAL_CHILD_EVIDENCE")
					case <-task.GetContext().Done():
					}
					op.Done()
				})(child)
				return child, nil
			}))
			cfg := aicommon.NewConfig(ctx, aicommon.WithDisableAutoSkills(true), aicommon.WithDisallowMCPServers(true),
				aicommon.WithEventHandler(capture.appendEvent),
				aicommon.WithWorkdir(t.TempDir()), aicommon.WithEnableMultiAgentMode(true), aicommon.WithEnableFunctionCallMode(functionCall),
				aicommon.WithAICallback(func(c aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
					body := ""
					var step int32
					if strings.Contains(req.GetPrompt(), "你负责为子智能体编写任务书。") {
						body = `{"@action":"object","goal":"inspect payment log","result_contract":"return evidence"}`
					} else {
						step = requests.Add(1)
						require.False(t, req.IsToolCallArgumentsStreamEnabled())
						switch step {
						case 1:
							body = fmt.Sprintf(`{"@action":"dispatch_sub_react_agents","dispatches":[{"goal":"inspect payment","loop_name":%q}]}`, childName)
						case 2:
							body = `{"@action":"read_deployment"}`
						case 3:
							body = `{"@action":"wait_sub_react_agents","timeout_ms":1}`
						case 4:
							// Consecutive waits must not create dedicated wait streams or
							// append repeated wait summaries to the report stream.
							assertWaitVisibility(1)
							require.Contains(t, req.GetPrompt(), "observation_timeout")
							body = `{"@action":"wait_sub_react_agents","timeout_ms":1}`
						case 5:
							assertWaitVisibility(2)
							require.Contains(t, req.GetPrompt(), "observation_timeout")
							snapshots, err := loop.GetSubAgentManager().Inspect(nil)
							require.NoError(t, err)
							require.Len(t, snapshots, 1)
							require.NotContains(t, []string{"completed", "cancelled", "failed"}, snapshots[0].State)
							releaseChild()
							require.Eventually(t, func() bool {
								items, _ := loop.GetSubAgentManager().Inspect(nil)
								return len(items) == 1 && items[0].ResultRevision > 0
							}, time.Second, time.Millisecond)
							body = `{"@action":"finish"}` // result was not in this request; must be refused
						case 6:
							require.Contains(t, req.GetPrompt(), "ACTUAL_CHILD_EVIDENCE")
							body = `{"@action":"finish"}`
						default:
							t.Errorf("unexpected parent call %d", step)
							return nil, context.Canceled
						}
					}
					response := c.NewAIResponse()
					if functionCall && step > 0 {
						var params map[string]any
						require.NoError(t, json.Unmarshal([]byte(body), &params))
						name, ok := params["@action"].(string)
						require.True(t, ok)
						delete(params, "@action")
						arguments, err := json.Marshal(params)
						require.NoError(t, err)
						spec := aispec.NewDefaultAIConfig(req.GetExtraSpecOpts()...)
						spec.ToolCallCallback([]*aispec.ToolCall{{Index: 0, ID: fmt.Sprintf("call_%d", step), Type: "function",
							Function: aispec.FuncReturn{Name: name, Arguments: string(arguments)}}})
						spec.FinishReasonCallback("tool_calls", nil)
					} else {
						response.EmitOutputStream(bytes.NewBufferString(body))
					}
					response.Close()
					return response, nil
				}))
			inv := &backgroundProjectedInvoker{MockInvoker: mock.NewMockInvoker(ctx)}
			inv.SetConfig(cfg)
			original := aicommon.AIRuntimeInvokerGetter
			defer func() { aicommon.AIRuntimeInvokerGetter = original }()
			aicommon.AIRuntimeInvokerGetter = func(ctx context.Context, opts ...aicommon.ConfigOption) (aicommon.AITaskInvokeRuntime, error) {
				child := mock.NewMockInvoker(ctx)
				child.SetConfig(aicommon.NewConfig(ctx, opts...))
				return child, nil
			}
			var err error
			loop, err = reactloops.NewReActLoop("background-action-parent", inv,
				reactloops.WithFunctionCallMode(functionCall),
				reactloops.WithReactiveDataBuilder(func(_ *reactloops.ReActLoop, feedback *bytes.Buffer, _ string) (string, error) {
					return feedback.String(), nil
				}),
				reactloops.WithAllowToolCall(false), reactloops.WithAllowRAG(false), reactloops.WithAllowAIForge(false),
				reactloops.WithAllowPlanAndExec(false), reactloops.WithAllowUserInteract(false),
				reactloops.WithDisableLoopPerception(true), reactloops.WithDisablePeriodicVerification(true), reactloops.WithDisableIncreaseIteration(true),
				reactloops.WithRegisterLoopAction("read_deployment", "read independent deployment config", nil, nil,
					func(_ *reactloops.ReActLoop, _ *aicommon.Action, op *reactloops.LoopActionHandlerOperator) {
						select {
						case <-started:
						case <-ctx.Done():
							t.Error("child not started")
						}
						select {
						case <-release:
							t.Error("parent local work ran after child completion")
						default:
						}
						op.Continue()
					}))
			require.NoError(t, err)
			require.NoError(t, loop.Execute("actual-background-parent", ctx, "delegate payment analysis and read deployment configuration"))
			require.EqualValues(t, 6, requests.Load())
		})
	}
}

func TestSubAgentObservationSummaryDistinguishesTerminalStates(t *testing.T) {
	jobs := []reactloops.SubAgentSnapshot{
		{State: "completed"}, {State: "failed"}, {State: "cancelled"},
		{State: "timed_out"}, {State: "cancelling"}, {State: "running", LatestOutput: "answer already emitted"},
	}
	zh, en, settled := subAgentObservationSummary(jobs)
	require.Equal(t, 4, settled)
	require.Contains(t, zh, "1 个已完成")
	require.Contains(t, zh, "1 个执行中")
	require.Contains(t, zh, "1 个取消中")
	require.Contains(t, zh, "1 个执行超时")
	require.Contains(t, en, "1 failed")
	require.NotContains(t, zh, "answer already emitted")
}
