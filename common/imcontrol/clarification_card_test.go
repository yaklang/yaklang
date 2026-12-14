package imcontrol

import (
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/notify"
)

func TestExpirePendingInteractionIfStale(t *testing.T) {
	base := time.Date(2026, 12, 4, 18, 42, 54, 0, time.Local)
	current := base
	oldNow := now
	now = func() time.Time { return current }
	defer func() { now = oldNow }()

	sess := &imSession{}
	sess.setPendingInteraction(&IMInteractiveRequest{
		ID:      "clarify-e04",
		Type:    "require_user_interactive",
		Title:   "补充信息",
		Content: "请提供受影响主机",
	}, "om_old_e04")

	// Within TTL: should remain active.
	current = base.Add(10 * time.Minute)
	if sess.expirePendingInteractionIfStale(30 * time.Minute) {
		t.Fatal("fresh pending interaction should not expire")
	}
	if id, _, _, ok := sess.pendingClarification(); !ok || id != "clarify-e04" {
		t.Fatalf("pendingClarification = (%q, %v), want (clarify-e04, true)", id, ok)
	}

	// Past TTL (e.g. days later): should expire and clear pending state.
	current = base.Add(31 * time.Minute)
	if !sess.expirePendingInteractionIfStale(30 * time.Minute) {
		t.Fatal("stale pending interaction should expire")
	}
	if _, _, _, ok := sess.pendingClarification(); ok {
		t.Fatal("expired pending interaction should be cleared")
	}
}

func TestAnswerClarificationRotatesFeishuManagedCard(t *testing.T) {
	t1 := time.Date(2026, 12, 4, 18, 42, 54, 0, time.Local)
	t2 := time.Date(2026, 12, 4, 18, 50, 0, 0, time.Local)
	current := t1
	oldNow := now
	now = func() time.Time { return current }
	defer func() { now = oldNow }()

	e := New(Config{})
	msg1 := &notify.InboundMessage{
		Platform:     notify.PlatformFeishu,
		ChatID:       "oc_dm",
		ChatType:     "private",
		SenderID:     "ou_user",
		ReplyContext: "om_user_e04",
	}
	key := imSessionKey(msg1)
	e.touchSession(key, msg1)

	e.mu.Lock()
	sess := e.sessions[key]
	e.mu.Unlock()

	stream := &fakeReActStream{}
	sess.streamMu.Lock()
	sess.stream = stream
	sess.started = true
	sess.streamMu.Unlock()

	var sentCount int
	var patchedIDs []string
	cardIDs := []string{"om_card_old_e04", "om_card_new_reply"}
	p := newFeishuRunPresenter(PresenterDeps{
		SendCard: func(msg *notify.Message, c *notify.SendConfig) (string, error) {
			id := cardIDs[sentCount]
			sentCount++
			return id, nil
		},
		PatchCard: func(messageID string, msg *notify.Message, c *notify.SendConfig) error {
			patchedIDs = append(patchedIDs, messageID)
			return nil
		},
	})
	sess.presenterMu.Lock()
	sess.presenter = p
	sess.presenterMu.Unlock()

	// Turn 1: old E04 card starts and pauses on clarification.
	oldRunCtx := &RunContext{Session: sess, RunID: "run-e04"}
	p.OnRunStart(oldRunCtx)
	sess.presenterMu.Lock()
	sess.curRunCtx = oldRunCtx
	sess.presenterMu.Unlock()
	p.OnRunInteraction(oldRunCtx, &IMInteractiveRequest{
		ID:      "clarify-1",
		Type:    "require_user_interactive",
		Title:   "补充信息",
		Content: "请提供目标主机",
	})

	// User sends a new reply message later; clarification should close old card and create a new card.
	current = t2
	msg2 := &notify.InboundMessage{
		Platform:     notify.PlatformFeishu,
		ChatID:       "oc_dm",
		ChatType:     "private",
		SenderID:     "ou_user",
		ReplyContext: "om_user_reply",
	}
	e.touchSession(key, msg2)
	e.answerClarification(msg2, sess, "clarify-1", "请对E01事件执行处置")

	if sentCount != 2 {
		t.Fatalf("SendCard count = %d, want 2 (old card + new rotated card)", sentCount)
	}
	sess.presenterMu.RLock()
	newRunCtx := sess.curRunCtx
	sess.presenterMu.RUnlock()
	if newRunCtx == nil || newRunCtx.CardMsgID != "om_card_new_reply" {
		t.Fatalf("curRunCtx.CardMsgID = %q, want om_card_new_reply", newRunCtx.CardMsgID)
	}

	// Subsequent safety review confirmation must patch the NEW card, not the old E04 card.
	patchedIDs = nil
	p.OnRunInteraction(newRunCtx, &IMInteractiveRequest{
		ID:      "review-e01",
		Type:    "tool_use_review_require",
		Title:   "安全处置参数确认",
		Content: "工具：ae_ip_block_unblock",
	})
	if len(patchedIDs) != 1 || patchedIDs[0] != "om_card_new_reply" {
		t.Fatalf("review confirmation patched %v, want [om_card_new_reply]", patchedIDs)
	}
}
