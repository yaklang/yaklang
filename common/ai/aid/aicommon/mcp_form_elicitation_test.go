package aicommon

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestMCPFormUsesBlockingClarificationAndReturnsStructuredValues(t *testing.T) {
	for _, action := range []string{"accept", "cancel"} {
		t.Run(action, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			events := make(chan *schema.AiOutputEvent, 32)
			cfg := NewTestConfig(ctx, WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`),
				WithEventHandler(func(event *schema.AiOutputEvent) { events <- event }))
			require.NoError(t, cfg.AcquireClarification("task", true))
			require.ErrorContains(t, cfg.CheckClarificationAllowed("task", true), "limit")
			type outcome struct {
				result mcp.FormElicitationResult
				err    error
			}
			done := make(chan outcome, 1)
			request := mcp.FormElicitationRequest{
				Message:         "请完成本地验证",
				RequestedSchema: clarificationForm(t).Schema,
			}
			id := "abcdef0123456789abcdef0123456789"
			if action == "accept" {
				request.Meta = map[string]any{mcp.YTrayBrowserHandoffMetadata: map[string]any{"id": id}}
			}
			go func() {
				result, err := cfg.requestMCPForm(ctx, "task", "ytray-browser", request)
				done <- outcome{result, err}
			}()
			event := waitForOutputEvent(t, events, func(event *schema.AiOutputEvent) bool { return event.Type == "ui_question" })
			var q interaction.QuestionRequest
			require.NoError(t, json.Unmarshal(event.Content, &q))
			require.Equal(t, "blocking", q.Mode)
			require.Equal(t, "task", q.TaskID)
			if action == "accept" {
				require.Equal(t, id, q.YTrayHandoffID)
				require.Equal(t, request.Message, q.Form.Title)
			} else {
				require.Empty(t, q.YTrayHandoffID)
				require.Contains(t, q.Form.Title, "ytray-browser")
			}
			select {
			case <-done:
				t.Fatal("form returned before the user acted")
			default:
			}
			if action == "accept" {
				raw, err := json.Marshal(interaction.Submission{
					ID: "receipt", Source: "questionnaire", RequestID: q.ID, Values: map[string]any{"count": 3},
				})
				require.NoError(t, err)
				deliver := func(string, string, *Config) (string, error) {
					t.Fatal("MCP form should not create another task or steer the model")
					return "", nil
				}
				require.NoError(t, cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw)}, deliver))
				require.NoError(t, cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw)}, deliver))
			} else {
				require.NoError(t, cfg.UpdateQuestion(q.ID, "cancel"))
			}
			result := <-done
			require.NoError(t, result.err)
			require.Equal(t, action, result.result.Action)
			if action == "accept" {
				require.Equal(t, map[string]any{"count": float64(3)}, result.result.Content)
			}
			_, err := cfg.requestMCPForm(ctx, "task", "ytray-browser", request)
			require.ErrorContains(t, err, "limit")
		})
	}
}
