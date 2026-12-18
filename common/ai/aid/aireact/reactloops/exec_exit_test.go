package reactloops

import (
	"bytes"
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/mock"
)

func TestExecuteWithExistedTask_PanicCanRecoverUnlessCancelled(t *testing.T) {
	for _, scenario := range []string{"ordinary", "active_child", "user_cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var calls atomic.Int32
			cfg := aicommon.NewConfig(ctx,
				aicommon.WithDisableAutoSkills(true), aicommon.WithDisallowMCPServers(true), aicommon.WithWorkdir(t.TempDir()),
				aicommon.WithAICallback(func(c aicommon.AICallerConfigIf, _ *aicommon.AIRequest) (*aicommon.AIResponse, error) {
					response := c.NewAIResponse()
					if calls.Add(1) == 1 {
						response.EmitOutputStream(bytes.NewBufferString(`{"@action":"panic_action"}`))
					} else {
						response.EmitOutputStream(bytes.NewBufferString(`{"@action":"finish"}`))
					}
					response.Close()
					return response, nil
				}))
			inv := mock.NewMockInvoker(ctx)
			inv.SetConfig(cfg)
			original := aicommon.AIRuntimeInvokerGetter
			defer func() { aicommon.AIRuntimeInvokerGetter = original }()
			aicommon.AIRuntimeInvokerGetter = func(ctx context.Context, options ...aicommon.ConfigOption) (aicommon.AITaskInvokeRuntime, error) {
				child := mock.NewMockInvoker(ctx)
				child.SetConfig(aicommon.NewConfig(ctx, options...))
				return child, nil
			}
			task := aicommon.NewStatefulTaskBase("panic-parent", "investigate incident", ctx, cfg.GetEmitter(), true)
			loop, err := NewReActLoop("panic-exit", inv,
				WithFunctionCallMode(false),
				WithAllowToolCall(false), WithAllowRAG(false), WithAllowAIForge(false), WithAllowPlanAndExec(false), WithAllowUserInteract(false),
				WithRegisterLoopAction("require_tool", "unused tool routing", nil, nil, nil),
				WithDisableLoopPerception(true), WithDisablePeriodicVerification(true), WithDisableIncreaseIteration(true),
				WithRegisterLoopAction("panic_action", "exercise failure cleanup", nil, nil,
					func(loop *ReActLoop, _ *aicommon.Action, op *LoopActionHandlerOperator) {
						if scenario == "active_child" {
							started := make(chan string, 1)
							_, err := loop.SubmitSubAgents(task, []SubAgentJob{{Identifier: "child"}},
								SubAgentOptions{TimelineMode: SubAgentTimelineClean, LoopBuilder: blockingSubAgentBuilder(started, make(chan struct{}), "unused")}, "child")
							if err != nil {
								op.Fail(err)
								return
							}
							select {
							case <-started:
							case <-ctx.Done():
								op.Fail(ctx.Err())
								return
							}
						}
						if scenario == "user_cancelled" {
							task.SetUserCancelled()
							task.SetStatus(aicommon.AITaskState_Skipped)
						}
						panic("action failed unexpectedly")
					}))
			require.NoError(t, err)
			err = loop.ExecuteWithExistedTask(task)
			if scenario == "user_cancelled" {
				require.ErrorContains(t, err, "action failed unexpectedly")
				require.Equal(t, aicommon.AITaskState_Skipped, task.GetStatus())
				require.NotContains(t, task.GetResult(), "[Error]")
			} else {
				require.NoError(t, err)
				require.NotEqual(t, aicommon.AITaskState_Aborted, task.GetStatus())
			}
			if scenario == "active_child" {
				jobs, err := loop.GetSubAgentManager().Inspect(nil)
				require.NoError(t, err)
				require.Len(t, jobs, 1)
				require.Equal(t, "cancelled", jobs[0].State)
			}
		})
	}
}

func TestUserInputRevisionRequiresPrimaryDecision(t *testing.T) {
	loop, cfg := newPromptOverflowRetryTestLoop(t)
	timeline := cfg.GetTimeline()
	taskID := loop.GetCurrentTask().GetId()
	snapshot := func(mode aicommon.LoopPromptMode) *LoopPromptAssemblyResult {
		blocks := aicommon.RenderTimelineFrozenOpenWithOptions(timeline, aicommon.TimelinePromptOptions{PromoteUserInput: true})
		return &LoopPromptAssemblyResult{Mode: mode, TimelineItemIDs: blocks.ItemIDs}
	}
	stale := snapshot(aicommon.LoopPromptModeNormal)
	_, err := cfg.AppendUserInputHistory("answer one", time.Now())
	require.NoError(t, err)
	first, _ := timeline.UserInputRevision()
	require.NotZero(t, first)
	// A reply between rendering and dispatch is absent from this snapshot.
	loop.captureUserInputRevision(stale)
	loop.confirmUserInputRevision()
	require.Zero(t, loop.modelSeenUserRevision)
	timeline.FreezeAll()
	loop.captureUserInputRevision(snapshot(aicommon.LoopPromptModeCompressContext))
	loop.confirmUserInputRevision()
	require.Zero(t, loop.modelSeenUserRevision)
	loop.useSpeedPriorityAI = true
	loop.captureUserInputRevision(snapshot(aicommon.LoopPromptModeNormal))
	loop.confirmUserInputRevision()
	require.Zero(t, loop.modelSeenUserRevision)
	loop.useSpeedPriorityAI = false

	loop.captureUserInputRevision(snapshot(aicommon.LoopPromptModeNormal))
	require.Equal(t, first, loop.requestUserRevision)
	require.Error(t, cfg.TryFinishUserInput(taskID, loop.modelSeenUserRevision), "building a prompt is not a successful decision")
	_, err = cfg.AppendUserInputHistory("answer two", time.Now())
	require.NoError(t, err)
	loop.confirmUserInputRevision()
	require.Equal(t, first, loop.modelSeenUserRevision)
	require.Error(t, cfg.TryFinishUserInput(taskID, loop.modelSeenUserRevision))
	loop.captureUserInputRevision(snapshot(aicommon.LoopPromptModeNormal))
	loop.confirmUserInputRevision()
	require.NoError(t, cfg.TryFinishUserInput(taskID, loop.modelSeenUserRevision))
}
