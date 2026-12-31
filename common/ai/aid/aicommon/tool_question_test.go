package aicommon

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestToolQuestionReturnsValidatedSubmission(t *testing.T) {
	for _, tc := range []struct {
		name     string
		form     bool
		cancel   bool
		skipForm bool
		accepted bool
		values   map[string]any
		answers  []interaction.Answer
	}{
		{name: "form", form: true, accepted: true, values: map[string]any{"count": float64(3)}},
		{name: "choices", accepted: true, answers: []interaction.Answer{{QuestionID: "scope", Selected: []string{"a"}}}},
		{name: "skip", answers: []interaction.Answer{{QuestionID: "scope", Skipped: true}}},
		{name: "skip form", form: true, skipForm: true},
		{name: "cancel", form: true, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			events := make(chan *schema.AiOutputEvent, 32)
			cfg := NewTestConfig(ctx, WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`), WithPerTaskUserInteractiveLimitedTimes(1),
				WithEventHandler(func(event *schema.AiOutputEvent) { events <- event }))
			require.NoError(t, cfg.AcquireClarification("task", true))
			require.ErrorContains(t, cfg.CheckClarificationAllowed("task", true), "limit")

			request := interaction.QuestionRequest{}
			if tc.form {
				request.Form = clarificationForm(t)
			} else {
				request.Questions = uiQuestions()
			}
			type outcome struct {
				submission *interaction.Submission
				err        error
			}
			done := make(chan outcome, 1)
			go func() {
				submission, err := cfg.requestToolQuestion(ctx, ctx, "task", request)
				done <- outcome{submission, err}
			}()

			event := waitForOutputEvent(t, events, func(event *schema.AiOutputEvent) bool { return event.Type == "ui_question" })
			var q interaction.QuestionRequest
			require.NoError(t, json.Unmarshal(event.Content, &q))
			require.Equal(t, "blocking", q.Mode)
			require.Equal(t, interaction.ReplyToTool, q.ReplyTo.Kind)
			require.Equal(t, "task", q.TaskID)
			require.Equal(t, "pending", q.State)
			select {
			case <-done:
				t.Fatal("question returned before the user acted")
			default:
			}

			receipt := interaction.Submission{
				ID: "receipt", Source: "questionnaire", RequestID: q.ID, Values: tc.values, Answers: tc.answers,
			}
			if tc.skipForm {
				require.NoError(t, cfg.UpdateQuestion(q.ID, "skip"))
			} else if tc.cancel {
				require.NoError(t, cfg.UpdateQuestion(q.ID, "cancel"))
			} else {
				raw, err := json.Marshal(receipt)
				require.NoError(t, err)
				deliver := func(string, string, *Config) (string, error) {
					t.Fatal("tool answer should return to the invoking tool")
					return "", nil
				}
				require.NoError(t, cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw)}, deliver))
				require.NoError(t, cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw)}, deliver))
			}

			result := <-done
			if tc.skipForm {
				require.ErrorIs(t, result.err, aitool.ErrFormSkipped)
			} else {
				require.NoError(t, result.err)
			}
			if tc.accepted {
				require.Equal(t, &receipt, result.submission)
			} else {
				require.Nil(t, result.submission)
			}
			_, err := cfg.requestToolQuestion(ctx, ctx, "task", request)
			require.ErrorContains(t, err, "limit")
		})
	}
}

func TestToolFormTimeoutClosesTouchedQuestion(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	events := make(chan *schema.AiOutputEvent, 32)
	cfg := NewTestConfig(ctx, WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
		WithEventHandler(func(e *schema.AiOutputEvent) {
			if e.Type == "ui_question" {
				events <- e
			}
		}))
	question := interaction.QuestionRequest{Form: clarificationForm(t)}
	deadline, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := cfg.requestToolQuestion(deadline, ctx, "task", question); done <- err }()
	next := func() interaction.QuestionRequest {
		e := waitForOutputEvent(t, events, func(e *schema.AiOutputEvent) bool { return e.Type == "ui_question" })
		var q interaction.QuestionRequest
		require.NoError(t, json.Unmarshal(e.Content, &q))
		return q
	}
	q := next()
	require.NoError(t, cfg.UpdateQuestion(q.ID, "expire"))
	require.NoError(t, cfg.UpdateQuestion(q.ID, "touch"))
	require.True(t, next().Touched)
	require.ErrorIs(t, <-done, context.DeadlineExceeded)
	require.Equal(t, "expired", next().State)
	require.Nil(t, cfg.UISession().questions[q.ID].ctx)
	require.Nil(t, cfg.UISession().questions[q.ID].origin)
	require.NoError(t, cfg.UpdateQuestion(q.ID, "touch"))
	require.Empty(t, events)
	raw, err := json.Marshal(interaction.Submission{
		ID: "late", Source: "questionnaire", RequestID: q.ID, Values: map[string]any{"count": float64(3)},
	})
	require.NoError(t, err)
	require.ErrorContains(t, cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw)}, nil), "already closed")
}

func TestToolQuestionBudgetIndependentAndBounded(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		explicit, role, want int64
	}{
		{"two approvals and renewal", 0, 0, 3},
		{"explicit", 1, 0, 1},
		{"role", 0, 2, 2},
		{"stricter role", 4, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := NewTestConfig(context.Background())
			if tc.explicit > 0 {
				require.NoError(t, WithPerTaskUserInteractiveLimitedTimes(tc.explicit)(cfg))
			}
			if tc.role > 0 {
				cfg.SetClarificationPolicy(func() (bool, bool, int64) { return true, true, tc.role })
			}
			budget := clarificationBudget{taskID: "task", replyToTool: true}
			for i := int64(0); i < tc.want; i++ {
				require.NoError(t, cfg.acquireClarification(budget, true))
			}
			require.ErrorIs(t, cfg.acquireClarification(budget, true), mcp.ErrElicitationLimit)
			require.NoError(t, cfg.AcquireClarification("task", true))
			require.NoError(t, cfg.acquireClarification(clarificationBudget{taskID: "next", replyToTool: true}, true))
		})
	}
}

func TestToolQuestionCancelledBeforeEmission(t *testing.T) {
	cfg := NewTestConfig(context.Background(), WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	checks := 0
	cfg.SetClarificationPolicy(func() (bool, bool, int64) {
		checks++
		if checks == 2 {
			cancel()
		} // Admission after the initial eligibility check.
		return true, true, 1
	})
	_, err := cfg.requestToolQuestion(ctx, ctx, "task", interaction.QuestionRequest{Form: clarificationForm(t)})
	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, cfg.UISession().questions)
	require.NoError(t, cfg.checkClarificationAllowed(clarificationBudget{taskID: "task", replyToTool: true}, true))
}

func TestToolQuestionRenewalRequiresFreshSubmission(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	events := make(chan *schema.AiOutputEvent, 32)
	cfg := NewTestConfig(ctx, WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
		WithEventHandler(func(e *schema.AiOutputEvent) {
			if e.Type == "ui_question" {
				events <- e
			}
		}))
	require.NoError(t, cfg.AcquireClarification("task", true))
	request := interaction.QuestionRequest{Form: clarificationForm(t)}
	var previous *ypb.AIInputEvent
	for i := 0; i < 3; i++ {
		done := make(chan *interaction.Submission, 1)
		go func() {
			reply, err := cfg.requestToolQuestion(ctx, ctx, "task", request)
			if err != nil {
				t.Error(err)
			}
			done <- reply
		}()
		var pending interaction.QuestionRequest
		waitForOutputEvent(t, events, func(e *schema.AiOutputEvent) bool {
			return json.Unmarshal(e.Content, &pending) == nil && pending.State == "pending"
		})
		if previous != nil {
			require.NoError(t, cfg.AcceptQuestionAnswer(previous, nil))
			require.Equal(t, "pending", cfg.UISession().questions[pending.ID].Request.State)
		}
		receipt := interaction.Submission{ID: "receipt-" + pending.ID, Source: "questionnaire", RequestID: pending.ID, Values: map[string]any{"count": float64(i + 1)}}
		raw, err := json.Marshal(receipt)
		require.NoError(t, err)
		previous = &ypb.AIInputEvent{UserInteraction: string(raw)}
		require.NoError(t, cfg.AcceptQuestionAnswer(previous, nil))
		require.Equal(t, &receipt, <-done)
		require.Nil(t, cfg.UISession().questions[pending.ID].submission)
	}
	_, err := cfg.requestToolQuestion(ctx, ctx, "task", request)
	require.ErrorIs(t, err, mcp.ErrElicitationLimit)
}

func nextToolQuestion(t *testing.T, events <-chan *schema.AiOutputEvent) interaction.QuestionRequest {
	t.Helper()
	var q interaction.QuestionRequest
	e := waitForOutputEvent(t, events, func(e *schema.AiOutputEvent) bool { return e.Type == "ui_question" })
	require.NoError(t, json.Unmarshal(e.Content, &q))
	return q
}

func TestToolFormWithdrawalRefundsOnlyUnansweredRequests(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	taskCtx, cancelTask := context.WithCancel(ctx)
	defer cancelTask()
	events := make(chan *schema.AiOutputEvent, 16)
	cfg := NewTestConfig(ctx, WithDisableAutoSkills(true), WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
		WithEventHandler(func(e *schema.AiOutputEvent) {
			if e.Type == "ui_question" {
				events <- e
			}
		}))
	request := interaction.QuestionRequest{Form: clarificationForm(t)}
	budget := clarificationBudget{taskID: "task", replyToTool: true}
	for i := 0; i < 4; i++ {
		formCtx, withdraw := context.WithCancel(taskCtx)
		done := make(chan error, 1)
		go func() {
			_, err := cfg.requestToolQuestion(formCtx, taskCtx, "task", request)
			done <- err
		}()
		pending := nextToolQuestion(t, events)
		require.Equal(t, "pending", pending.State)
		if i == 3 {
			// The fourth form is admitted. Cancelling its parent is not a withdrawal.
			cancelTask()
		}
		withdraw()
		require.ErrorIs(t, <-done, context.Canceled)
		closed := nextToolQuestion(t, events)
		require.Equal(t, pending.ID, closed.ID)
		require.Equal(t, "cancelled", closed.State)
	}
	require.Equal(t, int64(1), cfg.clarificationCounts[budget])
}

func TestToolFormWithdrawalDuringSubmissionUpdatesUI(t *testing.T) {
	// ui_question is emitted before closing done and ui_receipt just after.
	// Both happen under the session lock, before the waiter can deliver.
	for _, trigger := range []schema.EventType{"ui_question", "ui_receipt"} {
		t.Run(string(trigger), func(t *testing.T) {
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			formCtx, withdraw := context.WithCancel(ctx)
			defer withdraw()
			events := make(chan *schema.AiOutputEvent, 4)
			cfg := NewTestConfig(ctx, WithDisableAutoSkills(true), WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
				WithPerTaskUserInteractiveLimitedTimes(1), WithEventHandler(func(e *schema.AiOutputEvent) {
					if e.Type == trigger && (e.Type == "ui_receipt" || e.GetContentJSONPath("$.state") == "submitted") {
						withdraw()
					}
					if e.Type == "ui_question" {
						events <- e
					}
				}))
			request := interaction.QuestionRequest{Form: clarificationForm(t)}
			done := make(chan error, 1)
			go func() {
				reply, err := cfg.requestToolQuestion(formCtx, ctx, "task", request)
				if reply != nil {
					t.Error("withdrawn form returned an answer")
				}
				done <- err
			}()
			pending := nextToolQuestion(t, events)
			require.Equal(t, "pending", pending.State)
			raw, err := json.Marshal(interaction.Submission{ID: "answer", RequestID: pending.ID, Source: "questionnaire", Values: map[string]any{"count": float64(3)}})
			require.NoError(t, err)
			require.NoError(t, cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw)}, nil))
			require.ErrorIs(t, <-done, context.Canceled)
			require.Equal(t, "submitted", nextToolQuestion(t, events).State)
			closed := nextToolQuestion(t, events)
			require.Equal(t, pending.ID, closed.ID)
			require.Equal(t, "cancelled", closed.State)
			q := cfg.UISession().questions[pending.ID]
			require.Equal(t, closed.State, q.Request.State)
			require.Nil(t, q.submission)
			require.Empty(t, q.answer)
			require.ErrorIs(t, cfg.checkClarificationAllowed(clarificationBudget{taskID: "task", replyToTool: true}, true), mcp.ErrElicitationLimit)
		})
	}
}
