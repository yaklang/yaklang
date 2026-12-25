package aicommon

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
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
				submission, err := cfg.requestToolQuestion(ctx, "task", request)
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
			_, err := cfg.requestToolQuestion(ctx, "task", request)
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
	go func() { _, err := cfg.requestToolQuestion(deadline, "task", question); done <- err }()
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
			require.ErrorContains(t, cfg.acquireClarification(budget, true), "limit")
			require.NoError(t, cfg.AcquireClarification("task", true))
			require.NoError(t, cfg.acquireClarification(clarificationBudget{taskID: "next", replyToTool: true}, true))
		})
	}
}
