package yakgrpc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestServer_DeleteAIEvent(t *testing.T) {
	client := newProjectTestClient(t, &schema.AiOutputEvent{}, &schema.AiProcessAndAiEvent{})
	db := client.GetProjectDatabase()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	addEvent := func(session string) {
		t.Helper()
		require.NoError(t, yakit.CreateOrUpdateAIOutputEvent(db, &schema.AiOutputEvent{
			EventUUID: session + "-event", SessionId: session, Type: schema.EVENT_TYPE_THOUGHT,
			ProcessesId: []string{session + "-process"},
		}))
	}
	checkRows := func(sessions ...string) {
		t.Helper()
		var events, links []string
		require.NoError(t, db.Model(&schema.AiOutputEvent{}).Pluck("event_uuid", &events).Error)
		require.NoError(t, db.Model(&schema.AiProcessAndAiEvent{}).Pluck("event_id", &links).Error)
		var want []string
		for _, session := range sessions {
			want = append(want, session+"-event")
		}
		require.ElementsMatch(t, want, events)
		require.ElementsMatch(t, want, links)
	}

	addEvent("a")
	addEvent("b")
	checkRows("a", "b")
	deleted, err := client.DeleteAIEvent(ctx, &ypb.AIEventDeleteRequest{Filter: &ypb.AIEventFilter{SessionID: "a"}})
	require.NoError(t, err)
	require.Equal(t, int64(1), deleted.GetEffectRows())
	checkRows("b")

	cleared, err := client.DeleteAIEvent(ctx, &ypb.AIEventDeleteRequest{ClearAll: true})
	require.NoError(t, err)
	require.Equal(t, "clear", cleared.GetOperation())
	checkRows()
	addEvent("after-clear")
	checkRows("after-clear")
}
