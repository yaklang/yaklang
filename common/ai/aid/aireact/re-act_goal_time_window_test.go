package aireact

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func newGoalTimeRefreshTask(t *testing.T, id string) *aicommon.AIStatefulTaskBase {
	t.Helper()
	return aicommon.NewStatefulTaskBase(id, "goal window test", context.Background(), nil, true)
}

// TestBeginGoalTimeForTaskStartsWindowAtTaskStart locks the intended
// production contract: the goal deadline is created on the task itself when it
// begins executing, not when the strategy was configured much earlier.
func TestBeginGoalTimeForTaskStartsWindowAtTaskStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := aicommon.NewConfig(ctx, aicommon.WithGoalDurationSeconds(3600))
	r := &ReAct{config: cfg}

	task := newGoalTimeRefreshTask(t, "task-window-start")
	r.beginGoalTimeForTask(task, true)

	window := task.GetGoalTimeWindow()
	require.NotNil(t, window)
	require.WithinDuration(t, time.Now().Add(time.Hour), window.Deadline(), 2*time.Second)
	require.WithinDuration(t, time.Now().Add(time.Hour), cfg.GetGoalDeadline(), 2*time.Second)
	require.False(t, cfg.IsGoalDeadlinePassed())

	cfg.EndGoalTimeForTask(task)
	require.True(t, cfg.GetGoalDeadline().IsZero(), "a finished task must not leave a deadline behind")
}

// TestBeginGoalTimeForTaskSkipsSubAgents ensures sub-agents cannot create or
// move the mainline window. A recovery task is a secondary window and must not
// replace the main task either.
func TestBeginGoalTimeForTaskSkipsSubAgents(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := aicommon.NewConfig(ctx, aicommon.WithGoalDurationSeconds(3600))
	r := &ReAct{config: cfg}

	subAgentTask := newGoalTimeRefreshTask(t, "task-sub-agent")
	subAgentTask.SetSubAgent(true)
	r.beginGoalTimeForTask(subAgentTask, true)
	require.Nil(t, subAgentTask.GetGoalTimeWindow(), "a sub-agent must not own a window")
	require.True(t, cfg.GetGoalDeadline().IsZero(), "a sub-agent must not move the mainline window")

	recoveryTask := newGoalTimeRefreshTask(t, "task-recovery")
	recoveryTask.SetTaskKind(aicommon.AITaskKind_Recovery)
	r.beginGoalTimeForTask(recoveryTask, false)
	require.NotNil(t, recoveryTask.GetGoalTimeWindow(), "a recovery task is registered as a secondary window")
	require.True(t, cfg.GetGoalDeadline().IsZero(), "a recovery task must not replace the mainline window")
}

// TestBeginGoalTimeForTaskRestartsWindowForEachNewTask verifies consecutive
// tasks each get their own window instead of sharing the first task's deadline.
func TestBeginGoalTimeForTaskRestartsWindowForEachNewTask(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := aicommon.NewConfig(ctx, aicommon.WithGoalDurationSeconds(600))
	r := &ReAct{config: cfg}

	firstTask := newGoalTimeRefreshTask(t, "task-first")
	r.beginGoalTimeForTask(firstTask, true)
	firstDeadline := firstTask.GetGoalTimeWindow().Deadline()
	require.WithinDuration(t, time.Now().Add(10*time.Minute), firstDeadline, 2*time.Second)

	// The first task ends; its deadline must disappear with it.
	cfg.EndGoalTimeForTask(firstTask)
	require.True(t, cfg.GetGoalDeadline().IsZero())

	secondTask := newGoalTimeRefreshTask(t, "task-second")
	r.beginGoalTimeForTask(secondTask, true)
	require.WithinDuration(t, time.Now().Add(10*time.Minute), secondTask.GetGoalTimeWindow().Deadline(), 2*time.Second)
	require.NotEqual(t, firstDeadline, secondTask.GetGoalTimeWindow().Deadline())
}

// TestGoalTimePatchTargetsOnlyTheOwningTask keeps the map routing contract:
// an empty TaskId patches the main task, while a non-empty TaskId patches only
// that active task and never leaks into another task.
func TestGoalTimePatchTargetsOnlyTheOwningTask(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := aicommon.NewConfig(ctx, aicommon.WithGoalDurationSeconds(600))
	r := &ReAct{config: cfg}

	mainTask := newGoalTimeRefreshTask(t, "task-main")
	secondaryTask := newGoalTimeRefreshTask(t, "task-secondary")
	r.beginGoalTimeForTask(mainTask, true)
	r.beginGoalTimeForTask(secondaryTask, false)

	target := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	require.NoError(t, cfg.ApplyGoalTimePatch(secondaryTask.GetId(), &ypb.AIGoalTimePatch{
		Action:       ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_SET_DEADLINE,
		DeadlineUnix: target.Unix(),
	}))
	require.Equal(t, target, secondaryTask.GetGoalTimeWindow().Deadline())
	require.WithinDuration(t, time.Now().Add(10*time.Minute), mainTask.GetGoalTimeWindow().Deadline(), 2*time.Second,
		"patching a secondary task must not move the main task")

	require.NoError(t, cfg.ApplyGoalTimePatch("", &ypb.AIGoalTimePatch{
		Action:          ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_SET_DURATION,
		DurationSeconds: 1800,
	}))
	require.WithinDuration(t, time.Now().Add(30*time.Minute), mainTask.GetGoalTimeWindow().Deadline(), 2*time.Second)
	require.Equal(t, target, secondaryTask.GetGoalTimeWindow().Deadline(),
		"an empty TaskId must only target the main task")

	require.Error(t, cfg.ApplyGoalTimePatch("missing-task", &ypb.AIGoalTimePatch{
		Action:          ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_SET_DURATION,
		DurationSeconds: 60,
	}))
}
