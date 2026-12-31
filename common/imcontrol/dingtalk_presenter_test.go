package imcontrol

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yaklang/yaklang/common/notify"
	"github.com/yaklang/yaklang/common/notify/credential"
	"github.com/yaklang/yaklang/common/notify/drivers/dingtalk"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type dingTestAgent struct {
	ctx context.Context
	in  chan *ypb.AIInputEvent
	out chan *ypb.AIOutputEvent
}

func (a *dingTestAgent) StartAIReAct(ctx context.Context) (AIReActStream, error) {
	a.ctx = ctx
	return a, nil
}
func (a *dingTestAgent) Send(ev *ypb.AIInputEvent) error { a.in <- ev; return nil }
func (a *dingTestAgent) Recv() (*ypb.AIOutputEvent, error) {
	select {
	case ev := <-a.out:
		return ev, nil
	case <-a.ctx.Done():
		return nil, a.ctx.Err()
	}
}
func (a *dingTestAgent) CloseSend() error { return nil }

type dingTestFrame struct {
	OutTrackID, CardTemplateID, Key string
	Content                         string
	IsFull, IsFinalize              bool
	OpenSpaceID                     string
	CardData                        struct{ CardParamMap map[string]string }
}

func waitDingEvent[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for card event")
		var zero T
		return zero
	}
}

// 完整经过 Stream 连接、任务输入、真实驱动 HTTP 请求和审批回调，仅模拟平台和 AI。
func TestDingTalkRunOverStream(t *testing.T) {
	t.Run("v2", func(t *testing.T) { testDingTalkRunOverStream(t, true) })
	t.Run("legacy", func(t *testing.T) { testDingTalkRunOverStream(t, false) })
}

func testDingTalkRunOverStream(t *testing.T, v2 bool) {
	sockets := make(chan *websocket.Conn, 2)
	frames := make(chan dingTestFrame, 32)
	reviews := make(chan dingTestFrame, 8)
	statuses := make(chan dingTestFrame, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/gateway/connections/open":
			data, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(data), "/v1.0/card/instances/callback") || !strings.Contains(string(data), "/v1.0/im/bot/messages/get") {
				t.Error("missing Stream subscription")
			}
			fmt.Fprintf(w, `{"endpoint":"ws://%s/ws","ticket":"fake"}`, r.Host)
			return
		case "/ws":
			u := websocket.Upgrader{}
			socket, err := u.Upgrade(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			sockets <- socket
			return
		case "/v1.0/oauth2/accessToken":
			io.WriteString(w, `{"accessToken":"test","expireIn":7200}`)
			return
		case "/v1.0/robot/emotion/reply":
		case "/v1.0/card/instances", "/v1.0/card/instances/deliver", "/v1.0/card/instances/createAndDeliver", "/v1.0/card/streaming":
			var frame dingTestFrame
			if err := json.NewDecoder(r.Body).Decode(&frame); err != nil {
				t.Error(err)
				return
			}
			if frame.CardTemplateID == "675cde2f-f526-40cb-b828-f5b2b57b8b77.schema" && !v2 {
				w.WriteHeader(403)
				return
			}
			if frame.OutTrackID == "" {
				t.Error("missing card ID")
			}
			if frame.OpenSpaceID != "" && frame.OpenSpaceID != "dtv1.card//IM_ROBOT.staff" {
				t.Errorf("wrong private target %s", frame.OpenSpaceID)
			}
			switch {
			case strings.HasSuffix(r.URL.Path, "/streaming"):
				frames <- frame
			case strings.HasSuffix(r.URL.Path, "/createAndDeliver"):
				reviews <- frame
			case r.Method == http.MethodPut:
				statuses <- frame
			}
		default:
			t.Errorf("unexpected API %s", r.URL.Path)
		}
		io.WriteString(w, `{"success":true,"code":0}`)
	}))
	defer server.Close()
	setupIMAuthTestDB(t, &credential.BotConfig{Platform: "dingtalk", AppID: "bot", AppSecret: "test", BaseURL: server.URL, OwnerID: "staff", Enabled: true})
	agent := &dingTestAgent{in: make(chan *ypb.AIInputEvent, 16), out: make(chan *ypb.AIOutputEvent, 16)}
	e := New(Config{ReviewPolicy: "manual", Platforms: []string{"dingtalk"}})
	e.SetAIBackend(agent, nil)
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	sock := waitDingEvent(t, sockets)
	defer sock.Close()
	defer e.Stop()
	n := 0
	push := func(topic string, data any) {
		t.Helper()
		n++
		mid := fmt.Sprint(n)
		raw, _ := json.Marshal(data)
		if err := sock.WriteJSON(map[string]any{"type": "CALLBACK", "headers": map[string]string{"topic": topic, "messageId": mid}, "data": string(raw)}); err != nil {
			t.Fatal(err)
		}
		sock.SetReadDeadline(time.Now().Add(3 * time.Second))
		var ack struct{ Headers struct{ MessageID string } }
		if err := sock.ReadJSON(&ack); err != nil || ack.Headers.MessageID != mid {
			t.Fatalf("ACK %v: %v", ack, err)
		}
	}
	push("/v1.0/im/bot/messages/get", map[string]any{"conversationType": "1", "conversationId": "cid", "senderId": "opaque", "senderStaffId": "staff", "senderCorpId": "corp", "msgId": "user_input", "msgtype": "text", "text": map[string]string{"content": "写一份总结"}})
	if first := waitDingEvent(t, agent.in); !first.IsStart || first.Params.ReviewPolicy != "manual" {
		t.Fatal("manual policy missing")
	}
	waitDingEvent(t, agent.in)
	delta := func(s string) {
		agent.out <- &ypb.AIOutputEvent{Type: "stream", NodeId: "re-act-loop-answer-payload", EventUUID: "w", StreamDelta: []byte(s)}
	}
	delta("首先")
	first := waitDingEvent(t, frames)
	if first.Content != "首先" || first.IsFinalize || !first.IsFull {
		t.Fatalf("invalid initial frame %+v", first)
	}
	if v2 {
		if first.Key != "content" {
			t.Fatalf("wrong V2 stream key: %s", first.Key)
		}
		waitCard := func(label string) dingTestFrame {
			t.Helper()
			for {
				card := waitDingEvent(t, statuses)
				m := card.CardData.CardParamMap
				if strings.Contains(m["blockList"], label) || strings.Contains(m["statusLine"], label) || strings.Contains(m["content"], label) {
					return card
				}
			}
		}
		clickButton := func(card dingTestFrame, actor, label string) {
			t.Helper()
			var blocks []dingtalk.V2Block
			if err := json.Unmarshal([]byte(card.CardData.CardParamMap["blockList"]), &blocks); err != nil {
				t.Fatal(err)
			}
			for _, b := range blocks {
				if b.Type != 4 {
					continue
				}
				for _, button := range b.Buttons {
					if button.Text != label {
						continue
					}
					token := button.Event.Params.ActionID
					if button.Event.Type != "sendCardRequest" || token == "" || button.Event.Params.Params["buttonId"] != token {
						t.Fatal("invalid V2 button")
					}
					private := map[string]any{"actionIds": []string{token}, "params": button.Event.Params.Params}
					content, _ := json.Marshal(map[string]any{"cardPrivateData": private})
					push("/v1.0/card/instances/callback", map[string]any{"outTrackId": card.OutTrackID, "userId": actor, "corpId": "corp", "content": string(content)})
					return
				}
			}
			t.Fatalf("button %q missing", label)
		}
		ask := func(id string) dingTestFrame {
			agent.out <- &ypb.AIOutputEvent{Type: "tool_use_review_require", Content: []byte(fmt.Sprintf(`{"id":"%s","tool":"read_doc"}`, id))}
			f := waitCard("允许执行")
			if !strings.Contains(f.CardData.CardParamMap["blockList"], "read_doc") {
				t.Fatal("missing approval description")
			}
			return f
		}
		active := waitCard("停止生成")
		approval := ask("ask1")
		if approval.OutTrackID != active.OutTrackID {
			t.Fatal("approval switched cards")
		}
		clickButton(active, "staff", "停止生成")
		clickButton(approval, "other", "拒绝执行")
		clickButton(approval, "staff", "允许执行")
		if ev := waitDingEvent(t, agent.in); ev.InteractiveId != "ask1" || ev.InteractiveJSONInput != `{"suggestion":"continue"}` {
			t.Fatalf("wrong V2 decision: %v", ev)
		}
		clickButton(approval, "staff", "拒绝执行")
		delta("，这是回复。")
		agent.out <- &ypb.AIOutputEvent{Type: "result", Content: []byte(`{"after_stream":true}`)}
		done := waitCard("重新生成")
		m := done.CardData.CardParamMap
		if done.OutTrackID != first.OutTrackID || m["flowStatus"] != "3" || m["copy_content"] != "首先，这是回复。" || !strings.Contains(m["blockList"], "首先，这是回复。") || !strings.Contains(m["statusLine"], "已完成") {
			t.Fatalf("invalid end state %+v", m)
		}
		for f := waitDingEvent(t, frames); ; f = waitDingEvent(t, frames) {
			if f.IsFinalize {
				if f.Content != "" {
					t.Fatal("terminal stream duplicates markdown")
				}
				break
			}
		}
		clickButton(done, "staff", "设置")
		settings := waitCard("人工审批")
		clickButton(done, "staff", "新建会话")
		clickButton(settings, "staff", "托管 YOLO")
		confirm := waitCard("确认开启")
		clickButton(confirm, "staff", "取消")
		settings = waitCard("人工审批")
		clickButton(confirm, "staff", "确认开启")
		clickButton(settings, "staff", "协同 AI")
		patch := waitDingEvent(t, agent.in)
		if !patch.IsConfigHotpatch || patch.Params.ReviewPolicy != "ai" {
			t.Fatalf("policy did not update: %+v", patch)
		}
		settings = waitCard("已切换")
		clickButton(settings, "staff", "详细")
		settings = waitCard("已设为")
		_, mode, _ := e.GetConfigForPlatform("dingtalk")
		if mode != "detailed" {
			t.Fatal("configuration not applied")
		}
		clickButton(settings, "staff", "所有消息")
		settings = waitCard("群聊触发策略已切换")
		_, _, trigger := e.GetConfigForPlatform("dingtalk")
		if trigger != "allow_all" {
			t.Fatal("group trigger not applied")
		}
		clickButton(settings, "staff", "开启引用")
		settings = waitCard("引用回复已切换")
		clickButton(settings, "staff", "返回回答")
		done = waitCard("重新生成")
		clickButton(done, "other", "重新生成")
		clickButton(done, "staff", "重新生成")
		clickButton(done, "staff", "重新生成")
		if ev := waitDingEvent(t, agent.in); !ev.IsFreeInput || ev.FreeInput != "写一份总结" {
			t.Fatalf("wrong original input %v", ev)
		}
		retry := waitCard("停止生成")
		if retry.CardData.CardParamMap["quoteContent"] != "写一份总结" {
			t.Fatal("missing original question")
		}
		if retry.OutTrackID == first.OutTrackID {
			t.Fatal("retry reused old card")
		}
		agent.out <- &ypb.AIOutputEvent{Type: "tool_call_start", NodeId: "call-1", Content: []byte(`{"tool":{"name":"read_document"},"params":"private argument"}`)}
		progress := waitCard("read_document")
		if strings.Contains(progress.CardData.CardParamMap["statusLine"], "private argument") {
			t.Fatal("leaked tool arguments")
		}
		clickButton(retry, "staff", "停止生成")
		if ev := waitDingEvent(t, agent.in); ev.SyncType != "cancel_task" {
			t.Fatalf("stop failed: %+v", ev)
		}
		stopped := waitCard("已请求停止")
		clickButton(stopped, "staff", "重新生成")
		waitDingEvent(t, agent.in)
		reject := ask("ask2")
		clickButton(reject, "staff", "拒绝执行")
		if ev := waitDingEvent(t, agent.in); ev.SyncType != "cancel_task" {
			t.Fatalf("rejection failed: %+v", ev)
		}
		stopped = waitCard("已请求停止")
		clickButton(stopped, "staff", "新建会话")
		waitCard("已新建会话")
		select {
		case <-agent.ctx.Done():
		case <-time.After(time.Second):
			t.Fatal("old session still active")
		}
		if len(agent.in) != 0 || len(reviews) != 0 {
			t.Fatal("replayed action or duplicate form")
		}
		return
	}
	ask := func(id string) dingTestFrame {
		agent.out <- &ypb.AIOutputEvent{Type: "tool_use_review_require", Content: []byte(fmt.Sprintf(`{"id":"%s","tool":"read_doc"}`, id))}
		review := waitDingEvent(t, reviews)
		params := review.CardData.CardParamMap
		if params["question_id"] == "" || !strings.Contains(params["question_desc"], "read_doc") || !strings.Contains(params["form"], "停止任务") {
			t.Fatal("bad approval form")
		}
		return review
	}
	click := func(card dingTestFrame, actor, answer string) {
		content, _ := json.Marshal(map[string]any{"cardPrivateData": map[string]any{"actionIds": []string{card.CardData.CardParamMap["question_id"]}, "params": map[string]any{"form": map[string]string{"decision": answer}}}})
		push("/v1.0/card/instances/callback", map[string]any{"outTrackId": card.OutTrackID, "userId": actor, "corpId": "corp", "content": string(content)})
	}
	expectStatus := func(id, key, value string) {
		t.Helper()
		for {
			s := waitDingEvent(t, statuses)
			if s.OutTrackID == id && s.CardData.CardParamMap[key] == value {
				return
			}
		}
	}
	released := ask("desktop")
	agent.out <- &ypb.AIOutputEvent{Type: "review_release", Content: []byte(`{"id":"desktop"}`)}
	expectStatus(released.OutTrackID, "card_status", "expired")
	review := ask("i1")
	agent.out <- &ypb.AIOutputEvent{Type: "review_release", Content: []byte(`{"id":"desktop"}`)}
	click(released, "staff", "stop")
	click(review, "other", "stop")
	click(review, "staff", "continue")
	ev := waitDingEvent(t, agent.in)
	if ev.InteractiveId != "i1" || ev.InteractiveJSONInput != `{"suggestion":"continue"}` {
		t.Fatalf("wrong decision %v", ev)
	}
	expectStatus(review.OutTrackID, "card_status", "submitted")
	click(review, "staff", "stop")
	delta("，这是回复。")
	agent.out <- &ypb.AIOutputEvent{Type: "result", Content: []byte(`{"after_stream":true,"result":"不要重复"}`)}
	for {
		f := waitDingEvent(t, frames)
		if f.OutTrackID != first.OutTrackID {
			t.Fatal("answer switched cards")
		}
		if !f.IsFinalize {
			continue
		}
		if f.Content != "首先，这是回复。" {
			t.Fatalf("wrong final content %q", f.Content)
		}
		break
	}
	expectStatus(first.OutTrackID, "flowStatus", "3")
	select {
	case extra := <-agent.in:
		t.Fatalf("old card dispatched twice: %v", extra)
	default:
	}
}

func TestDingTalkStreamFallbackAndStop(t *testing.T) {
	for _, mode := range []string{"denied", "stream_failed", "long", "stop"} {
		t.Run(mode, func(t *testing.T) {
			frames := make(chan dingTestFrame, 12)
			switched := make(chan bool, 1)
			closed := make(chan string, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "accessToken") {
					io.WriteString(w, `{"accessToken":"test","expireIn":7200}`)
					return
				}
				var f dingTestFrame
				json.NewDecoder(r.Body).Decode(&f)
				if strings.HasPrefix(f.OutTrackID, "yak_v2_") || mode == "denied" || (mode == "stream_failed" && strings.HasSuffix(r.URL.Path, "streaming")) {
					w.WriteHeader(403)
					io.WriteString(w, `{"code":"Forbidden"}`)
					return
				}
				if strings.HasSuffix(r.URL.Path, "streaming") {
					frames <- f
				}
				if f.CardData.CardParamMap["msgContent"] == "已切换为文字回复。" {
					switched <- true
				}
				if r.Method == http.MethodPut && f.CardData.CardParamMap["card_status"] != "" {
					closed <- f.CardData.CardParamMap["card_status"]
				}
				io.WriteString(w, `{"success":true}`)
			}))
			defer srv.Close()
			var sent strings.Builder
			deps := PresenterDeps{Config: &notify.SendConfig{AppID: "app", AppSecret: "secret", BaseURL: srv.URL}, Send: func(_ notify.PlatformType, chat, reply, text string) error { sent.WriteString(text); return nil }}
			p := newDingTalkPresenter(deps)
			p.interval = time.Millisecond
			s := &imSession{chatID: "cid", platform: "dingtalk", stream: &fakeReActStream{}, started: true}
			rc := &RunContext{Session: s, RunID: "run", replyID: `{"ConversationID":"cid","SenderStaffID":"staff"}`, senderID: "staff"}
			p.OnRunStart(rc)
			s.curRunCtx = rc
			answer := "测试文字"
			if mode == "long" {
				answer = strings.Repeat("中", 20008)
			}
			if mode == "stop" {
				p.OnRunInteraction(rc, &IMInteractiveRequest{ID: "i", Content: "是否继续？"})
				q := rc.ding.review
				waitDingEvent(t, q.ready)
				if !q.sent {
					t.Fatal("approval not sent")
				}
				e := New(Config{})
				if !e.submitDingTalkDecision(s, rc.ding, "stop", q.trackID) || e.submitDingTalkDecision(s, rc.ding, "continue", q.trackID) {
					t.Fatal("decision was not single use")
				}
				if waitDingEvent(t, closed) != "cancelled" {
					t.Fatal("approval state not updated")
				}
				ev := s.stream.(*fakeReActStream).sent
				if len(ev) != 1 || ev[0].SyncType != "cancel_task" {
					t.Fatal("task not stopped")
				}
			} else {
				p.OnRunDelta(rc, RunEvent{WriterID: "a", Delta: answer})
				if mode == "stream_failed" {
					waitDingEvent(t, switched)
				}
				p.OnRunResult(rc, RunEvent{Text: `{"after_stream":true}`})
			}
			p.Flush(rc)
			waitDingEvent(t, rc.ding.done)
			if mode == "long" {
				var frame dingTestFrame
				for !frame.IsFinalize {
					frame = waitDingEvent(t, frames)
				}
				if len([]rune(frame.Content)) != 20000 || frame.Content+sent.String() != answer {
					t.Fatal("long message truncated")
				}
			} else if mode != "stop" && sent.String() != answer {
				t.Fatalf("fallback %q", sent.String())
			}
		})
	}
}

func TestDingTalkReviewFallbackAndConcurrentDecision(t *testing.T) {
	sent := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "accessToken") {
			io.WriteString(w, `{"accessToken":"test","expireIn":7200}`)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	p := newDingTalkPresenter(PresenterDeps{
		Config: &notify.SendConfig{AppID: "app", AppSecret: "secret", BaseURL: srv.URL},
		Send:   func(_ notify.PlatformType, chat, reply, text string) error { sent <- text; return nil },
	})
	stream := &fakeReActStream{}
	s := &imSession{chatID: "cid", platform: "dingtalk", stream: stream, started: true}
	rc := &RunContext{Session: s, senderID: "staff", replyID: `{"ConversationID":"cid","SenderStaffID":"staff"}`}
	s.curRunCtx = rc
	p.OnRunStart(rc)
	p.OnRunInteraction(rc, &IMInteractiveRequest{ID: "review1", Content: "保存文档？"})
	if notice := waitDingEvent(t, sent); !strings.Contains(notice, "/yes") || !strings.Contains(notice, "/no") || !strings.Contains(notice, "保存文档") {
		t.Fatalf("invalid fallback %q", notice)
	}
	e := New(Config{})
	q := rc.ding.review
	e.dingTalkReviewCommand(s, &notify.InboundMessage{SenderID: "staff"}, "continue")
	if len(stream.sent) != 1 || stream.sent[0].InteractiveId != "review1" {
		t.Fatal("text approval failed")
	}
	p.OnRunInteraction(rc, &IMInteractiveRequest{ID: "review2", Content: "保存下一份？"})
	waitDingEvent(t, sent)
	if e.submitDingTalkDecision(s, rc.ding, "stop", q.trackID) {
		t.Fatal("old card applied to next approval")
	}
	id := rc.ding.review.trackID
	results := make(chan bool, 16)
	for i := 0; i < cap(results); i++ {
		go func() { results <- e.submitDingTalkDecision(s, rc.ding, "continue", id) }()
	}
	wins := 0
	for i := 0; i < cap(results); i++ {
		if waitDingEvent(t, results) {
			wins++
		}
	}
	if wins != 1 || len(stream.sent) != 2 || stream.sent[1].InteractiveId != "review2" {
		t.Fatal("decision must be delivered exactly once")
	}
	p.OnRunResult(rc, RunEvent{Text: "done"})
	waitDingEvent(t, rc.ding.done)
	if got := waitDingEvent(t, sent); got != "done" {
		t.Fatalf("wrong final message %q", got)
	}
}

func TestDingTalkOldStreamDoesNotCloseNewRun(t *testing.T) {
	old, active := &fakeReActStream{}, &fakeReActStream{}
	rc := &RunContext{ding: &dingTalkRun{wake: make(chan struct{}, 1)}}
	s := &imSession{stream: active, started: true, curRunCtx: rc, presenter: &dingTalkPresenter{}}
	New(Config{}).readAgentOutput(s, old)
	if !s.started || s.stream != active || rc.ding.final {
		t.Fatal("old stream closed the current run")
	}
}
