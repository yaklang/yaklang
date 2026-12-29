package aicommon

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestSessionSnapshotClarifications_BlockingAsyncAndPostFinalDeferredReply(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var (
		emittedMu        sync.Mutex
		emittedQuestions []interaction.QuestionRequest
	)
	cfg := NewTestConfig(
		ctx,
		WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
		WithPerTaskUserInteractiveLimitedTimes(10),
		WithEventHandler(func(e *schema.AiOutputEvent) {
			if e != nil && e.Type == "ui_question" {
				var q interaction.QuestionRequest
				if json.Unmarshal(e.Content, &q) == nil && q.ID != "" {
					emittedMu.Lock()
					emittedQuestions = append(emittedQuestions, q)
					emittedMu.Unlock()
				}
			}
		}),
	)
	if cfg.GetTimeline() == nil {
		require.NoError(t, cfg.SetTimeline(NewTimeline(cfg, nil)))
	}
	latestEmittedQuestion := func() (interaction.QuestionRequest, bool) {
		emittedMu.Lock()
		defer emittedMu.Unlock()
		if len(emittedQuestions) == 0 {
			return interaction.QuestionRequest{}, false
		}
		return emittedQuestions[len(emittedQuestions)-1], true
	}

	task1 := NewStatefulTaskBase("task-1", "首轮任务", ctx, nil, true)
	task1.SetName("首轮任务")
	mgr := cfg.OpenClarificationManager("task-1")

	// 1. Blocking question skipped by user.
	blockingDone := make(chan any, 1)
	blockingErr := make(chan error, 1)
	go func() {
		res, err := cfg.RequestQuestions(ctx, "task-1", uiQuestions(), true, 0)
		if err != nil {
			blockingErr <- err
			return
		}
		blockingDone <- res
	}()

	var blockingID string
	require.Eventually(t, func() bool {
		last, ok := latestEmittedQuestion()
		if !ok {
			return false
		}
		blockingID = last.ID
		return blockingID != ""
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, cfg.UpdateQuestion(blockingID, "skip"))
	select {
	case err := <-blockingErr:
		require.NoError(t, err)
	case res := <-blockingDone:
		m, ok := res.(map[string]any)
		require.True(t, ok)
		require.Equal(t, "skipped", m["status"])
	case <-time.After(2 * time.Second):
		t.Fatal("blocking question did not unblock on skip")
	}

	// 2. Async question #1 self-resolved by AI.
	rawResolved, err := cfg.RequestQuestions(ctx, "task-1", uiQuestions(), false, 0)
	require.NoError(t, err)
	resolvedID := rawResolved.(map[string]any)["requestId"].(string)
	_, err = mgr.Resolve([]string{resolvedID}, ClarificationResolutionResolved, "已通过工具查询确认工作区")
	require.NoError(t, err)

	lastEmitted, ok := latestEmittedQuestion()
	require.True(t, ok)
	require.Equal(t, resolvedID, lastEmitted.ID)
	require.Equal(t, "cancelled", lastEmitted.State)
	require.Equal(t, ClarificationResolutionResolved, lastEmitted.Resolution)
	require.Equal(t, "已通过工具查询确认工作区", lastEmitted.ResolveReason)

	// 3. Async question #2 deferred to follow-up before task-1 finishes.
	rawDeferred, err := cfg.RequestQuestions(ctx, "task-1", uiQuestions(), false, 0)
	require.NoError(t, err)
	deferredID := rawDeferred.(map[string]any)["requestId"].(string)
	_, err = mgr.Resolve([]string{deferredID}, ClarificationResolutionDeferred, "主流程已交付，可选补充留待后续")
	require.NoError(t, err)
	mgr.Close()

	// Materialize terminal snapshot for task-1.
	task1.SetStatus(AITaskState_Completed)
	sessionSnap := cfg.MaterializeSessionSnapshot(task1, &SessionSnapshot{
		Revision:  cfg.NextSessionSnapshotRevision(),
		UpdatedAt: time.Now().Unix(),
		Execution: &SessionSnapshotExecution{TaskName: "首轮任务", Status: "completed"},
	})
	require.NotNil(t, sessionSnap.Clarifications)
	require.Equal(t, SessionSnapshotClarificationStats{
		Total:    3,
		Skipped:  1,
		Resolved: 1,
		Deferred: 1,
	}, sessionSnap.Clarifications.Stats)

	task1Snap := cfg.GetSessionTaskSnapshot("task-1")
	require.NotNil(t, task1Snap)
	require.True(t, task1Snap.IsFinal)
	require.NotNil(t, task1Snap.Clarifications)
	require.Len(t, task1Snap.Clarifications.Items, 3)
	require.Equal(t, "blocking", task1Snap.Clarifications.Items[0].Mode)
	require.Equal(t, "skipped", task1Snap.Clarifications.Items[0].State)
	require.Equal(t, ClarificationResolutionResolved, task1Snap.Clarifications.Items[1].Resolution)
	require.Equal(t, ClarificationResolutionDeferred, task1Snap.Clarifications.Items[2].Resolution)

	// 4. After task-1 is already terminal, user submits an answer to the deferred question!
	submission := interaction.Submission{
		ID:        "sub-deferred-1",
		Source:    "questionnaire",
		RequestID: deferredID,
		Answers: []interaction.Answer{
			{QuestionID: "scope", Selected: []string{"b"}},
		},
	}
	err = cfg.AcceptQuestionAnswer(
		&ypb.AIInputEvent{UserInteraction: string(utils.Jsonify(submission)), SyncID: "sync-1"},
		func(text, parentTaskID string, origin *Config) (string, error) {
			require.Nil(t, origin, "closed task-1 manager must enqueue follow-up task rather than steer")
			return "task-2", nil
		},
	)
	require.NoError(t, err)

	// GetSessionTaskSnapshot("task-1") must reflect the late answer and bump revision!
	updatedTask1Snap := cfg.GetSessionTaskSnapshot("task-1")
	require.NotNil(t, updatedTask1Snap)
	require.Greater(t, updatedTask1Snap.Revision, task1Snap.Revision)
	require.Equal(t, SessionSnapshotClarificationStats{
		Total:     3,
		Submitted: 1,
		Skipped:   1,
		Resolved:  1,
	}, updatedTask1Snap.Clarifications.Stats)
	require.Equal(t, "submitted", updatedTask1Snap.Clarifications.Items[2].State)
	require.Empty(t, updatedTask1Snap.Clarifications.Items[2].Resolution)
	require.Contains(t, updatedTask1Snap.Clarifications.Items[2].Answer, "前后端")
}
