package aicommon

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestUIRecoveryUsesReceiptAfterInterruptedSnapshotWrite(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AiOutputEvent{}).Error)
	cfg := NewTestConfig(context.Background(), WithPersistentSessionId("ui-session"),
		WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`))
	cfg.BaseCheckpointableStorage = NewCheckpointableStorageWithDB("ui-runtime", db)
	request := interaction.QuestionRequest{ID: "request", Mode: "async", State: "pending", Questions: uiQuestions()}
	receipt := interaction.Submission{ID: "receipt", Source: "questionnaire", RequestID: request.ID,
		Answers: []interaction.Answer{{QuestionID: "scope", Text: "只读"}}}
	message := UIUserMessage{ID: receipt.ID, Text: "已接受的回答", Metadata: receipt}
	for _, event := range []*schema.AiOutputEvent{
		{SessionId: "ui-session", Type: "ui_question", Content: utils.Jsonify(request)},
		{SessionId: "ui-session", Type: "user_message", Content: utils.Jsonify(message)},
		{SessionId: "another-session", Type: "ui_question", Content: utils.Jsonify(interaction.QuestionRequest{ID: "foreign"})},
	} {
		require.NoError(t, db.Create(event).Error)
	}
	require.NoError(t, cfg.RestoreUIInteractions())
	state := cfg.UISession()
	state.mu.Lock()
	require.Equal(t, "submitted", state.questions["request"].Request.State)
	require.NotContains(t, state.questions, "foreign")
	state.mu.Unlock()
	raw, _ := json.Marshal(receipt)
	calls := 0
	require.NoError(t, cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw)}, func(string, string, *Config) (string, error) {
		calls++
		return "", nil
	}))
	require.Zero(t, calls)
	receipt.Answers[0].Text = "different answer with reused id"
	raw, _ = json.Marshal(receipt)
	require.Error(t, cfg.AcceptQuestionAnswer(&ypb.AIInputEvent{UserInteraction: string(raw)}, nil))
}

func TestUIUnknownProtocolFallsBackAndCachedCapabilitiesAreNotReused(t *testing.T) {
	cfg := NewTestConfig(context.Background(), WithClientUI(`{"protocol":"future","questions":true}`))
	require.False(t, cfg.UIQuestionsEnabled())
	cached := &ypb.AIStartParams{ClientUI: `{"protocol":"memfit.ui/1","questions":true}`}
	// The conversion boundary is tested separately; the shared state must also
	// clear support when a connection negotiates no capabilities.
	require.NoError(t, WithClientUI(cached.ClientUI)(cfg))
	require.True(t, cfg.UIQuestionsEnabled())
	require.NoError(t, WithClientUI("")(cfg))
	require.False(t, cfg.UIQuestionsEnabled())
}

func TestUIHandoffTerminalPersistsAfterSessionCancellation(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AiOutputEvent{}).Error)
	ctx, cancel := context.WithCancel(context.Background())
	config := NewTestConfig(ctx, WithPersistentSessionId("handoff"))
	config.BaseCheckpointableStorage = NewCheckpointableStorageWithDB("handoff", db)
	cancel()
	_, err = config.EmitJSON(schema.EVENT_TYPE_BROWSER_HANDOFF, "browser", map[string]any{"state": "cancelled"})
	require.NoError(t, err)
	rows, err := db.Model(&schema.AiOutputEvent{}).Where("session_id = ? AND type = ?", "handoff", schema.EVENT_TYPE_BROWSER_HANDOFF).Rows()
	require.NoError(t, err)
	defer rows.Close()
	require.True(t, rows.Next())
}

func TestQuestionRecoveryPreservesRecipient(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AiOutputEvent{}).Error)
	cfg := NewTestConfig(context.Background(), WithPersistentSessionId("recipients"),
		WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`))
	cfg.BaseCheckpointableStorage = NewCheckpointableStorageWithDB("runtime", db)
	for _, tc := range []struct{ id, mode, recipient, state string }{
		{"legacy-blocking", "blocking", "", "pending"},
		{"legacy-async", "async", "", "pending"},
		{"legacy-expired", "async", "", "expired"},
		{"unknown-mode", "", "", "pending"},
		{"legacy-completed", "blocking", "", "submitted"},
		{"orphaned-tool", "blocking", interaction.ReplyToTool, "pending"},
		{"conversation", "blocking", interaction.ReplyToConversation, "pending"},
	} {
		q := interaction.QuestionRequest{ID: tc.id, Mode: tc.mode, State: tc.state, Form: clarificationForm(t),
			ReplyTo: interaction.QuestionRecipient{Kind: tc.recipient}}
		require.NoError(t, db.Create(&schema.AiOutputEvent{SessionId: "recipients", Type: "ui_question", Content: utils.Jsonify(q)}).Error)
	}
	require.NoError(t, cfg.RestoreUIInteractions())
	questions := cfg.UISession().questions
	require.Equal(t, "cancelled", questions["legacy-blocking"].Request.State)
	require.Equal(t, "cancelled", questions["orphaned-tool"].Request.State)
	require.Equal(t, "pending", questions["legacy-async"].Request.State)
	require.Equal(t, interaction.ReplyToConversation, questions["legacy-async"].Request.ReplyTo.Kind)
	require.Equal(t, interaction.ReplyToConversation, questions["legacy-expired"].Request.ReplyTo.Kind)
	require.Equal(t, "cancelled", questions["unknown-mode"].Request.State)
	require.Equal(t, "pending", questions["conversation"].Request.State)
	require.Equal(t, "submitted", questions["legacy-completed"].Request.State)
}

func TestToolReceiptRestoredWithoutPublishingAnswers(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.AiOutputEvent{}).Error)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan *schema.AiOutputEvent, 16)
	client := WithClientUI(`{"protocol":"memfit.ui/1","questions":true}`)
	live := NewTestConfig(ctx, client, WithPersistentSessionId("receipt"), WithEventHandler(func(e *schema.AiOutputEvent) { events <- e }))
	live.BaseCheckpointableStorage = NewCheckpointableStorageWithDB("live", db)
	form := clarificationForm(t)
	done := make(chan error, 1)
	go func() {
		_, err := live.requestToolQuestion(ctx, ctx, "task", interaction.QuestionRequest{Form: form})
		done <- err
	}()
	snapshot := func() *schema.AiOutputEvent {
		return waitForOutputEvent(t, events, func(e *schema.AiOutputEvent) bool { return e.Type == "ui_question" })
	}
	var pending questionSnapshot
	require.NoError(t, json.Unmarshal(snapshot().Content, &pending))
	submission := interaction.Submission{ID: "submit", Source: "questionnaire", RequestID: pending.ID, Values: map[string]any{"count": 3}}
	input := func() *ypb.AIInputEvent { return &ypb.AIInputEvent{UserInteraction: string(utils.Jsonify(submission))} }
	table := db.NewScope(&schema.AiOutputEvent{}).TableName()
	require.NoError(t, db.Exec("CREATE TRIGGER fail_question BEFORE INSERT ON "+table+
		" WHEN NEW.type = 'ui_question' BEGIN SELECT RAISE(FAIL, 'journal unavailable'); END").Error)
	require.ErrorContains(t, live.AcceptQuestionAnswer(input(), nil), "journal unavailable")
	require.Empty(t, done)
	require.NoError(t, db.Exec("DROP TRIGGER fail_question").Error)
	require.NoError(t, live.AcceptQuestionAnswer(input(), nil))
	require.NoError(t, <-done)
	terminal := snapshot()
	require.NotContains(t, string(terminal.Content), `"values":`)
	restored := NewTestConfig(ctx, client, WithPersistentSessionId("receipt"))
	restored.BaseCheckpointableStorage = NewCheckpointableStorageWithDB("reopened", db)
	require.NoError(t, restored.AcceptQuestionAnswer(input(), nil))
	submission.Values["count"] = 4
	require.ErrorContains(t, restored.AcceptQuestionAnswer(input(), nil), "different answers")
}
