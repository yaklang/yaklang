package aicommon

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func newGoalTimeTestTask(id string) *AIStatefulTaskBase {
	return NewStatefulTaskBase(id, "goal time test", context.Background(), nil, true)
}

// TestGoalTimeManagerRoutesPatchesByTaskID locks the map contract: an empty
// TaskId targets only the main task, a non-empty TaskId targets exactly that
// active task, and unknown tasks are rejected.
func TestGoalTimeManagerRoutesPatchesByTaskID(t *testing.T) {
	c := NewTestConfig(context.Background())
	require.NoError(t, WithGoalDurationSeconds(600)(c))

	mainTask := newGoalTimeTestTask("main-task")
	secondaryTask := newGoalTimeTestTask("secondary-task")
	require.True(t, c.BeginGoalTimeForTask(mainTask, true))
	require.False(t, c.BeginGoalTimeForTask(secondaryTask, false))

	target := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	require.NoError(t, c.ApplyGoalTimePatch(secondaryTask.GetId(), &ypb.AIGoalTimePatch{
		Action:       ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_SET_DEADLINE,
		DeadlineUnix: target.Unix(),
	}))
	require.Equal(t, target, secondaryTask.GetGoalTimeWindow().Deadline())
	require.WithinDuration(t, time.Now().Add(10*time.Minute), mainTask.GetGoalTimeWindow().Deadline(), 2*time.Second,
		"patching a secondary task must not move the main task")

	require.NoError(t, c.ApplyGoalTimePatch("", &ypb.AIGoalTimePatch{
		Action:          ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_SET_DURATION,
		DurationSeconds: 1800,
	}))
	require.WithinDuration(t, time.Now().Add(30*time.Minute), mainTask.GetGoalTimeWindow().Deadline(), 2*time.Second)
	require.Equal(t, target, secondaryTask.GetGoalTimeWindow().Deadline(),
		"an empty TaskId must only target the main task")

	require.Error(t, c.ApplyGoalTimePatch("missing-task", &ypb.AIGoalTimePatch{
		Action:          ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_SET_DURATION,
		DurationSeconds: 60,
	}))
}

// TestGoalTimePatchRequiresAnActiveMainTask makes the no-task rejection
// explicit: the session no longer keeps a global deadline that an idle patch
// can silently move.
func TestGoalTimePatchRequiresAnActiveMainTask(t *testing.T) {
	c := NewTestConfig(context.Background())
	require.NoError(t, WithGoalDurationSeconds(600)(c))

	require.ErrorContains(t, WithGoalTimePatch(&ypb.AIGoalTimePatch{
		Action:          ypb.AIGoalTimeAction_AI_GOAL_TIME_ACTION_SET_DURATION,
		DurationSeconds: 60,
	})(c), "no active task")
}

// TestGoalTimeTaskEndClearsMainWindow keeps task lifetime and deadline lifetime
// identical: a finished task leaves no deadline for the next task to inherit.
func TestGoalTimeTaskEndClearsMainWindow(t *testing.T) {
	c := NewTestConfig(context.Background())
	require.NoError(t, WithGoalDurationSeconds(600)(c))

	task := newGoalTimeTestTask("main-task")
	require.True(t, c.BeginGoalTimeForTask(task, true))
	require.False(t, c.GetGoalDeadline().IsZero())
	require.True(t, c.GetGoalTimeState().Started)

	previousRevision := c.GetGoalTimeState().Revision
	var snapshots []GoalTimeState
	c.SetAgentPolicySnapshotEmitHandler(func() {
		snapshots = append(snapshots, c.GetGoalTimeState())
	})
	secondary := newGoalTimeTestTask("secondary-task")
	require.False(t, c.BeginGoalTimeForTask(secondary, false))
	c.EndGoalTimeForTask(secondary)
	require.Empty(t, snapshots)

	c.EndGoalTimeForTask(task)
	require.True(t, c.GetGoalDeadline().IsZero())
	finished := c.GetGoalTimeState()
	require.False(t, finished.Started)
	require.False(t, finished.Active)
	require.Equal(t, previousRevision+1, finished.Revision)
	require.Equal(t, []GoalTimeState{finished}, snapshots)
	c.EndGoalTimeForTask(task)
	require.Len(t, snapshots, 1)
}

// TestGoalTimeSnapshotIncludesMainTaskIdentity covers the additive fields that
// tell new clients which task owns the countdown.
func TestGoalTimeSnapshotIncludesMainTaskIdentity(t *testing.T) {
	c := NewTestConfig(context.Background())
	require.NoError(t, WithGoalDurationSeconds(600)(c))
	require.NoError(t, WithEnableGoalMode(true)(c))

	task := newGoalTimeTestTask("main-task")
	require.True(t, c.BeginGoalTimeForTask(task, true))

	limit := c.BuildAgentPolicySnapshot().Goal.TimeLimit
	require.True(t, limit.Enabled)
	require.True(t, limit.Active)
	require.Equal(t, task.GetId(), limit.TaskID)
	require.Greater(t, limit.StartedAt, int64(0))
	require.Equal(t, GoalTimeLimitModeDeadline, limit.Mode)

	info := c.SimpleInfoMap()
	require.Equal(t, true, info["GoalTimeActive"])
	require.Equal(t, task.GetId(), info["GoalTimeTaskID"])
	require.Equal(t, true, info["GoalTimeStarted"])
}

// TestGoalTimeTaskRetryKeepsWindow verifies that re-entering the same task does
// not restart its countdown.
func TestGoalTimeTaskRetryKeepsWindow(t *testing.T) {
	c := NewTestConfig(context.Background())
	require.NoError(t, WithGoalDurationSeconds(600)(c))

	task := newGoalTimeTestTask("main-task")
	require.True(t, c.BeginGoalTimeForTask(task, true))
	firstDeadline := task.GetGoalTimeWindow().Deadline()

	require.False(t, c.BeginGoalTimeForTask(task, true))
	require.Equal(t, firstDeadline, task.GetGoalTimeWindow().Deadline())
}

// TestGoalTimeSecondaryTaskDoesNotReplaceMain keeps the snapshot tied to the
// main task while still allowing TaskId-addressed commands on async work.
func TestGoalTimeSecondaryTaskDoesNotReplaceMain(t *testing.T) {
	c := NewTestConfig(context.Background())
	require.NoError(t, WithGoalDurationSeconds(600)(c))

	mainTask := newGoalTimeTestTask("main-task")
	secondaryTask := newGoalTimeTestTask("secondary-task")
	require.True(t, c.BeginGoalTimeForTask(mainTask, true))
	require.False(t, c.BeginGoalTimeForTask(secondaryTask, false))

	require.WithinDuration(t, time.Now().Add(10*time.Minute), c.GetGoalDeadline(), 2*time.Second)
	require.Equal(t, mainTask.GetId(), c.GetGoalTimeState().TaskID)

	c.EndGoalTimeForTaskIfSecondary(secondaryTask)
	require.Equal(t, mainTask.GetId(), c.GetGoalTimeState().TaskID)
	c.EndGoalTimeForTaskIfSecondary(mainTask)
	require.Equal(t, mainTask.GetId(), c.GetGoalTimeState().TaskID,
		"ending the main task through the secondary helper must be a no-op")
}
