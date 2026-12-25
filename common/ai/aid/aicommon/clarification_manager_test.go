package aicommon

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestClarificationManagerLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var latestStates = make(map[string]string)
	cfg := NewTestConfig(
		ctx,
		WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
		WithPerTaskUserInteractiveLimitedTimes(10),
		WithEventHandler(func(e *schema.AiOutputEvent) {
			if e.Type == "ui_question" {
				var q interaction.QuestionRequest
				if json.Unmarshal(e.Content, &q) == nil {
					latestStates[q.ID] = q.State
				}
			}
		}),
	)
	if cfg.GetTimeline() == nil {
		require.NoError(t, cfg.SetTimeline(NewTimeline(cfg, nil)))
	}

	mgr := cfg.OpenClarificationManager("task-lifecycle")
	defer mgr.Close()
	seen := cfg.CurrentClarificationRevision(mgr)

	// 1. Ask Q1 and verify pending blocks finish; touch keeps waiting; answer wakes Wait immediately.
	res1, err := cfg.RequestQuestions(ctx, "task-lifecycle", uiQuestions(), false, 0)
	require.NoError(t, err)
	q1ID := res1.(map[string]any)["requestId"].(string)

	blockReason := mgr.FinishBlockReason(seen, true, false)
	require.Contains(t, blockReason, q1ID)
	require.Contains(t, blockReason, `clarification_op="wait"`)
	require.Contains(t, blockReason, `clarification_op="resolve"`)
	require.Contains(t, blockReason, `clarification_op="defer"`)

	require.NoError(t, cfg.UpdateQuestion(q1ID, "touch"))
	require.Contains(t, mgr.FinishBlockReason(seen, true, false), "正在填写")

	waitDone := make(chan *ClarificationObservation, 1)
	go func() {
		obs, waitErr := mgr.Wait(ctx, []string{q1ID}, 5*time.Second)
		require.NoError(t, waitErr)
		waitDone <- obs
	}()

	raw1, err := json.Marshal(interaction.Submission{
		ID:        "sub-1",
		Source:    "questionnaire",
		RequestID: q1ID,
		Answers:   []interaction.Answer{{QuestionID: "scope", Selected: []string{"a"}}},
	})
	require.NoError(t, err)
	require.NoError(t, cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw1)}, func(text string, _ string, origin *Config) (string, error) {
		require.NotNil(t, origin)
		_, appendErr := origin.AppendUserInputHistory(text, time.Now())
		return "", appendErr
	}))

	select {
	case obs := <-waitDone:
		require.Equal(t, "all_settled", obs.Reason)
		require.False(t, obs.TimedOut)
		require.Len(t, obs.Questions, 1)
		require.Equal(t, "submitted", obs.Questions[0].State)
	case <-time.After(2 * time.Second):
		t.Fatal("Wait did not wake immediately on answer submission")
	}

	// Unseen user reply still blocks finish until the model observes the new revision.
	require.Contains(t, mgr.FinishBlockReason(seen, true, false), "刚刚补充了输入或回答了追问")
	_, err = mgr.Resolve([]string{q1ID}, ClarificationResolutionResolved, "try overwrite")
	require.ErrorContains(t, err, "已提交回答")
	seen = cfg.CurrentClarificationRevision(mgr)
	require.Empty(t, mgr.FinishBlockReason(seen, true, false))

	// 2. Ask Q2 and self-resolve it ("resolved" cancels the UI question card).
	res2, err := cfg.RequestQuestions(ctx, "task-lifecycle", uiQuestions(), false, 0)
	require.NoError(t, err)
	q2ID := res2.(map[string]any)["requestId"].(string)
	require.NotEmpty(t, mgr.FinishBlockReason(seen, true, false))

	resolved, err := mgr.Resolve([]string{q2ID}, ClarificationResolutionResolved, "confirmed from config file")
	require.NoError(t, err)
	require.Equal(t, "cancelled", resolved[0].State)
	require.Equal(t, ClarificationResolutionResolved, resolved[0].Resolution)
	require.Equal(t, "cancelled", latestStates[q2ID])
	require.Empty(t, mgr.FinishBlockReason(seen, true, false))

	// 3. Ask Q3 and defer it ("deferred" keeps UI card pending, detaches from current task steering).
	res3, err := cfg.RequestQuestions(ctx, "task-lifecycle", uiQuestions(), false, 0)
	require.NoError(t, err)
	q3ID := res3.(map[string]any)["requestId"].(string)
	require.NotEmpty(t, mgr.FinishBlockReason(seen, true, false))

	deferred, err := mgr.Resolve(nil, ClarificationResolutionDeferred, "optional follow-up choice")
	require.NoError(t, err)
	require.Equal(t, q3ID, deferred[0].RequestID)
	require.Equal(t, "pending", deferred[0].State)
	require.Equal(t, ClarificationResolutionDeferred, deferred[0].Resolution)
	require.Empty(t, mgr.FinishBlockReason(seen, true, false))

	var queuedFollowup bool
	raw3, err := json.Marshal(interaction.Submission{
		ID:        "sub-3",
		Source:    "questionnaire",
		RequestID: q3ID,
		Answers:   []interaction.Answer{{QuestionID: "scope", Selected: []string{"a"}}},
	})
	require.NoError(t, err)
	require.NoError(t, cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw3)}, func(_ string, _ string, origin *Config) (string, error) {
		queuedFollowup = origin == nil
		return "followup-task-id", nil
	}))
	require.True(t, queuedFollowup, "a deferred question must enqueue a new task instead of steering the current task")
}

func TestClarificationManagerConcurrentFinishAndAnswer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := NewTestConfig(
		ctx,
		WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
		WithPerTaskUserInteractiveLimitedTimes(100),
	)
	if cfg.GetTimeline() == nil {
		require.NoError(t, cfg.SetTimeline(NewTimeline(cfg, nil)))
	}

	for i := 0; i < 32; i++ {
		taskID := "race-" + strconv.Itoa(i)
		mgr := cfg.OpenClarificationManager(taskID)
		observed := cfg.CurrentClarificationRevision(mgr)
		result, err := cfg.RequestQuestions(ctx, taskID, uiQuestions(), false, 0)
		require.NoError(t, err)
		reqID := result.(map[string]any)["requestId"].(string)

		raw, err := json.Marshal(interaction.Submission{
			ID:        taskID,
			Source:    "questionnaire",
			RequestID: reqID,
			Answers:   []interaction.Answer{{QuestionID: "scope", Selected: []string{"a"}}},
		})
		require.NoError(t, err)

		start := make(chan struct{})
		admittedExit := make(chan bool, 1)
		go func() {
			<-start
			// Simulate exit check when pending resolution is not blocking (e.g. race with a reply).
			admittedExit <- (mgr.FinishBlockReason(observed, false, true) == "")
		}()
		close(start)

		var queued bool
		err = cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw)}, func(text string, _ string, origin *Config) (string, error) {
			queued = origin == nil
			if queued {
				return "follow-up", nil
			}
			_, appendErr := origin.AppendUserInputHistory(text, time.Now())
			return "", appendErr
		})
		require.NoError(t, err)
		require.Equal(t, queued, <-admittedExit, "exit admission and current-task steering must never both win")

		latest := cfg.CurrentClarificationRevision(mgr)
		require.Equal(t, !queued, latest.NewerThan(observed))
		require.Empty(t, mgr.FinishBlockReason(latest, true, true))
	}
}
