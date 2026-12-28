package imcontrol

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/notify"
	"github.com/yaklang/yaklang/common/notify/credential"
	"github.com/yaklang/yaklang/common/notify/drivers/dingtalk"
)

// 交互 ID 和会话路由只保留在本地。客户端只拿到本次投递随机生成的两个 ID。
// 每次决策（包括 /yes、/no）在同一把锁下领取一次待处理请求。
type dingTalkReview struct {
	client                             *dingtalk.Client
	trackID, questionID, interactiveID string
	ready                              chan struct{}
	title, body                        string
	started                            bool
	sent                               bool // ready 关闭后可读
}

func (q *dingTalkReview) close(state, body string) {
	if !q.started {
		return
	}
	go func() {
		<-q.ready
		if q.sent {
			if err := q.client.CloseReviewCard(context.Background(), q.trackID, state, body); err != nil {
				log.Warnf("dingtalk: cannot update approval card: %v", err)
			}
		}
	}()
}

func (p *dingTalkPresenter) OnRunInteraction(rc *RunContext, req *IMInteractiveRequest) {
	if req == nil || req.ID == "" {
		return
	}
	r := rc.ding
	r.mu.Lock()
	if r.final || (r.review != nil && r.review.interactiveID == req.ID) {
		r.mu.Unlock()
		return
	}
	if r.review != nil {
		r.review.close("expired", "已有新的审批请求。")
	}
	q := &dingTalkReview{client: p.client, trackID: dingtalk.NewReviewID(), questionID: "q_" + uuid.NewString(), interactiveID: req.ID, ready: make(chan struct{})}
	q.title = strings.TrimSpace(req.Title)
	if q.title == "" {
		q.title = "需要确认"
	}
	q.body = cleanIMText(req.Content)
	if q.body == "" {
		q.body = "请确认是否继续本次操作。"
	}
	r.review = q
	r.buttons = nil
	r.notice = "等待发起人审批。也可发送 /yes 继续，或 /no 停止。"
	r.changed()
	r.mu.Unlock()
}

// V2 在原卡展示审批。仅在原卡不可用时投递独立表单，避免同一次审批出现两个入口。
func (r *dingTalkRun) showFallbackReview(q *dingTalkReview) {
	r.mu.Lock()
	if r.review != q || q.started {
		r.mu.Unlock()
		return
	}
	q.started = true
	r.mu.Unlock()
	title, body := q.title, q.body
	go func() {
		if r.target.StaffID != "" && r.target.SpaceID != "" {
			err := q.client.SendReviewCard(context.Background(), r.target, q.trackID, q.questionID, title, body+"\n\n仅发起人可审批，取消将停止任务。也可回复 /yes 或 /no。")
			q.sent = err == nil
			if err != nil {
				log.Warnf("dingtalk: approval card unavailable: %v", err)
			}
		}
		close(q.ready)
		r.mu.Lock()
		pending := r.review == q
		r.mu.Unlock()
		if !q.sent && pending {
			r.sendText(title + "\n\n" + body + "\n\n请发起人发送 /yes 继续，或 /no 停止任务。")
		}
	}()
}

// releaseReview 只关闭引擎明确释放的请求。已从钉钉提交的请求先前已被领取，
// 不再覆盖其结果，也不影响同一轮的新审批。
func (r *dingTalkRun) releaseReview(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.review == nil || r.review.interactiveID != id {
		return
	}
	r.review.close("expired", "本次审批已结束，无需再操作。")
	r.review = nil
	r.buttons = nil
	r.notice = "审批已结束，等待任务结果…"
	r.changed()
}

func (s *imSession) dingTalkRun() *dingTalkRun {
	s.presenterMu.RLock()
	defer s.presenterMu.RUnlock()
	if s.curRunCtx == nil {
		return nil
	}
	return s.curRunCtx.ding
}

// 钉钉回调没有可靠的 chatID。只在当前引擎活跃的会话中查找，禁止根据
// 回调里的用户参数创建会话或绑定所有者。已结束的卡片和错误操作人直接忽略。
func (e *Engine) handleDingTalkCard(msg *notify.InboundMessage) {
	var trackID, spaceID, corpID string
	button, v2 := msg.ReplyContext.(dingtalk.ButtonCallback)
	cb, form := msg.ReplyContext.(dingtalk.ReviewCallback)
	switch {
	case v2 && button.ButtonID != "":
		trackID, spaceID, corpID = button.TrackID, button.SpaceID, button.CorpID
	case form && cb.QuestionID != "":
		trackID, spaceID, corpID = cb.TrackID, cb.SpaceID, cb.CorpID
	default:
		return
	}
	if msg.SenderID == "" || trackID == "" {
		return
	}
	e.mu.Lock()
	var sessions []*imSession
	for _, s := range e.sessions {
		if s.platform == string(notify.PlatformDingTalk) {
			sessions = append(sessions, s)
		}
	}
	e.mu.Unlock()
	for _, s := range sessions {
		r := s.dingTalkRun()
		if r == nil || r.target.StaffID != msg.SenderID ||
			(spaceID != "" && spaceID != r.target.SpaceID) ||
			(corpID != "" && r.target.CorpID != "" && corpID != r.target.CorpID) {
			continue
		}
		r.mu.Lock()
		match := v2 && trackID == r.trackID && r.actionLocked(button.ButtonID) != ""
		if form {
			match = !r.retired && r.review != nil && r.review.started && r.review.trackID == trackID && r.review.questionID == cb.QuestionID
		}
		r.mu.Unlock()
		if !match {
			continue
		}
		bot, err := credential.GetBotConfig(s.platform)
		if err != nil || bot == nil || !bot.Enabled || bot.AppID != r.p.deps.Config.AppID {
			return
		}
		if allowed, _ := e.checkPermission(s.platform, r.chatID, r.senderID); !allowed {
			return
		}
		if v2 {
			e.dingTalkButton(s, r, button.ButtonID)
		} else {
			e.submitDingTalkDecision(s, r, cb.Decision, cb.TrackID)
		}
		return
	}
}

// submitDingTalkDecision 与文字审批共用同一入口。检查原始轮次和审批卡，
// 防止点击旧卡时把决定应用到下一项请求。
func (e *Engine) submitDingTalkDecision(s *imSession, r *dingTalkRun, decision, trackID string) bool {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	return e.submitDingTalkDecisionLocked(s, r, decision, trackID)
}

func (e *Engine) submitDingTalkDecisionLocked(s *imSession, r *dingTalkRun, decision, trackID string) bool {
	if (decision != "continue" && decision != "stop") || s.dingTalkRun() != r {
		return false
	}
	r.mu.Lock()
	q := r.review
	if r.final || r.retired || q == nil || q.trackID != trackID {
		r.mu.Unlock()
		return false
	}
	r.review = nil
	r.buttons = nil
	r.mu.Unlock()

	var err error
	if decision == "stop" {
		err = sendCancelTask(s)
	} else {
		err = e.sendInteractiveResponse(s, q.interactiveID, map[string]any{"suggestion": "continue"})
	}
	if err != nil {
		q.close("expired", "操作提交失败，本卡已失效。")
		r.finish("审批提交失败，请重新发起任务。", false, true)
		return true
	}
	if decision == "stop" {
		q.close("cancelled", "已拒绝并请求停止任务。")
		r.markStopped()
	} else {
		q.close("submitted", "已确认，正在继续执行。")
		r.mu.Lock()
		if !r.final && r.review == nil && strings.HasPrefix(r.notice, "等待") {
			r.notice = "已确认，正在继续执行…"
			r.changed()
		}
		r.mu.Unlock()
	}
	return true
}

func (e *Engine) dingTalkReviewCommand(s *imSession, msg *notify.InboundMessage, decision string) {
	r := s.dingTalkRun()
	if r != nil {
		r.mu.Lock()
		q := r.review
		r.mu.Unlock()
		if q != nil {
			if msg.SenderID == "" || msg.SenderID != r.senderID {
				e.reply(msg, "仅本次任务的发起人可以审批。")
				return
			}
			if e.submitDingTalkDecision(s, r, decision, q.trackID) {
				return
			}
		}
	}
	e.reply(msg, "当前没有等待确认的操作。")
}
