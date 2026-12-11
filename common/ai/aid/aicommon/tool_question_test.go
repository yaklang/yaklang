package aicommon

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestToolQuestionReturnsValidatedSubmission(t *testing.T) {
	for _, tc := range []struct {
		name     string
		form     bool
		cancel   bool
		accepted bool
		values   map[string]any
		answers  []interaction.Answer
	}{
		{name: "form", form: true, accepted: true, values: map[string]any{"count": float64(3)}},
		{name: "choices", accepted: true, answers: []interaction.Answer{{QuestionID: "scope", Selected: []string{"a"}}}},
		{name: "skip", answers: []interaction.Answer{{QuestionID: "scope", Skipped: true}}},
		{name: "cancel", form: true, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			events := make(chan *schema.AiOutputEvent, 32)
			cfg := NewTestConfig(ctx, WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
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
			if tc.cancel {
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
			require.NoError(t, result.err)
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
