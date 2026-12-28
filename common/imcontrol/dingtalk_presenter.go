package imcontrol

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/notify"
	"github.com/yaklang/yaklang/common/notify/drivers/dingtalk"
)

// 每轮独立的投递目标和写入协程。慢请求不阻塞 AI 事件读取，也不会让旧帧覆盖终帧。
type dingTalkPresenter struct {
	deps     PresenterDeps
	client   *dingtalk.Client
	interval time.Duration
}

func newDingTalkPresenter(deps PresenterDeps) *dingTalkPresenter {
	return &dingTalkPresenter{deps: deps, client: dingtalk.New(deps.Config.AsSendOptions()...), interval: 800 * time.Millisecond}
}

type dingTalkRun struct {
	p                       *dingTalkPresenter
	target                  dingtalk.CardTarget
	chatID, senderID, reply string
	trackID                 string
	quote, originalText     string
	toolID, toolName        string
	started                 time.Time
	input                   string
	paths                   []string
	wake                    chan struct{}
	done                    chan struct{}

	mu               sync.Mutex
	body             strings.Builder
	writerID         string
	notice           string
	final, failed    bool
	review           *dingTalkReview
	ended            time.Time
	stopped, retired bool
	buttons          map[string]string
	finalFrame       dingtalk.V2Frame
}

func (p *dingTalkPresenter) OnRunStart(rc *RunContext) {
	r := &dingTalkRun{
		p: p, chatID: rc.Session.chatID, senderID: rc.senderID, reply: rc.replyID,
		target:  dingtalk.CardTargetFromReply(rc.replyID),
		trackID: dingtalk.NewV2CardID(), started: time.Now(), quote: rc.quote, originalText: rc.originalText,
		wake: make(chan struct{}, 1), done: make(chan struct{}),
	}
	rc.ding = r
	r.changed()
	go r.deliver()
}

func dingTalkLabel(value string, limit int) string {
	value = strings.Join(strings.Fields(value), " ")
	if runes := []rune(value); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return value
}

// 只显示工具名称，不把参数、路径和工具日志推到群聊。
func (r *dingTalkRun) toolProgress(start bool, id string, data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.final {
		return
	}
	if start {
		var event struct {
			Tool struct {
				Name string `json:"name"`
			} `json:"tool"`
		}
		if json.Unmarshal(data, &event) != nil {
			return
		}
		r.toolID, r.toolName = id, dingTalkLabel(event.Tool.Name, 32)
	} else if r.toolID == id {
		r.toolID, r.toolName = "", ""
	}
	r.changed()
}

func (r *dingTalkRun) changed() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (p *dingTalkPresenter) OnRunDelta(rc *RunContext, ev RunEvent) {
	if ev.IsReason || ev.WriterID == "" || ev.Delta == "" {
		return
	}
	r := rc.ding
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.final {
		return
	}
	if r.body.Len() > 0 && r.writerID != ev.WriterID {
		r.body.WriteString("\n\n")
	}
	r.writerID = ev.WriterID
	r.body.WriteString(ev.Delta)
	if r.review == nil {
		r.notice = ""
	}
	r.changed()
}

func (p *dingTalkPresenter) OnRunSegmentFinished(rc *RunContext, ev RunEvent) {
	// 一个任务可能有多段输出，只有 result、错误或取消才结束卡片。
	if !ev.IsReason && ev.WriterID != "" {
		rc.ding.changed()
	}
}

func (p *dingTalkPresenter) OnRunResult(rc *RunContext, ev RunEvent) {
	var result struct {
		Result      string `json:"result"`
		AfterStream bool   `json:"after_stream"`
	}
	text := strings.TrimSpace(ev.Text)
	if strings.HasPrefix(text, "{") && json.Unmarshal([]byte(text), &result) == nil {
		text = result.Result
	}
	rc.ding.finish(text, result.AfterStream, false)
}

func (p *dingTalkPresenter) OnRunError(rc *RunContext, ev RunEvent) {
	text := ev.Text
	if ev.Err != nil {
		text = ev.Err.Error()
	}
	rc.ding.finish("执行失败："+text, false, true)
}

func (p *dingTalkPresenter) Flush(rc *RunContext) {
	rc.ding.finish("连接中断，本次任务已结束。", true, true)
}

func (r *dingTalkRun) finish(text string, keepStream, failed bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.final {
		return
	}
	if text != "" && (!keepStream || r.body.Len() == 0) {
		r.body.Reset()
		r.body.WriteString(text)
	}
	r.notice = ""
	r.final, r.failed = true, failed
	r.ended = time.Now()
	r.buttons = nil
	if r.review != nil {
		r.review.close("expired", "本次审批已结束。")
		r.review = nil
	}
	r.changed()
}

type dingTalkSnapshot struct {
	text, rest    string
	final, failed bool
	review        *dingTalkReview
	frame         dingtalk.V2Frame
}

func (r *dingTalkRun) snapshot(v2 bool) dingTalkSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	text := r.body.String()
	if i := strings.LastIndex(text, "<|"); !r.final && i >= 0 && !strings.Contains(text[i:], "|>") {
		text = text[:i]
	}
	text = cleanIMText(text)
	if r.notice != "" && (r.review == nil || !v2) {
		text = strings.TrimSpace(text + "\n\n" + r.notice)
	}
	if text == "" && (r.review == nil || !v2) {
		text = "正在处理…"
		if r.final {
			text = "任务已完成。"
		}
	}
	out := dingTalkSnapshot{text: text, final: r.final, failed: r.failed, review: r.review}
	if len(text) > 20000 {
		if body := []rune(text); len(body) > 20000 {
			out.text, out.rest = string(body[:20000]), string(body[20000:])
		}
	}
	if v2 {
		out.frame = r.runFrameLocked(out.text)
	}
	return out
}

func (r *dingTalkRun) sendText(text string) {
	if r.p.deps.Send == nil {
		return
	}
	rest := []rune(text)
	for len(rest) > 0 {
		n := min(len(rest), 3500)
		if err := r.p.deps.Send(notify.PlatformDingTalk, r.chatID, r.reply, string(rest[:n])); err != nil {
			log.Warn("dingtalk: failed to send text fallback")
			return
		}
		rest = rest[n:]
	}
}

func (r *dingTalkRun) deliver() {
	defer close(r.done)
	ctx := context.Background()
	c := r.p.client
	id := r.trackID
	v2 := true
	if err := c.CreateV2Card(ctx, r.target, id); err != nil {
		log.Warnf("dingtalk: V2 delivery failed, using legacy card: %v", err)
		v2 = false
		id, err = c.CreateStreamCard(ctx, r.target)
		if err != nil {
			log.Warnf("dingtalk: stream card unavailable, using text: %v", err)
		}
	}
	// 先让客户端订阅新卡片。限频期间只保留最新快照。
	if id != "" {
		time.Sleep(min(r.p.interval, 500*time.Millisecond))
		if !v2 {
			_ = c.SetStreamStatus(ctx, id, "正在处理…", false, false)
		}
	}
	var next time.Time
	var last, lastState string
	for range r.wake {
		if delay := time.Until(next); delay > 0 {
			time.Sleep(delay)
		}
		out := r.snapshot(v2)
		if !v2 && out.review != nil {
			r.showFallbackReview(out.review)
		}
		if id == "" {
			if out.final {
				r.sendText(out.text + out.rest)
				return
			}
			continue
		}
		if !out.final && out.text == last && out.review == nil && last != "" && lastState == out.frame.Status {
			continue
		}
		if v2 {
			// 正文流和实例是两条接口。实例始终带完整内容，即使没有流式权限也能交互。
			if err := c.WriteV2Stream(ctx, id, out.frame); err != nil {
				log.Warnf("dingtalk: V2 stream update failed: %v", err)
			}
			if err := c.UpdateV2Card(ctx, id, out.frame); err != nil {
				log.Warnf("dingtalk: V2 instance update failed, switching to text: %v", err)
				r.mu.Lock()
				r.buttons = nil
				r.mu.Unlock()
				_ = c.UpdateV2Card(ctx, id, dingtalk.V2Frame{Content: "已切换为文字回复。", Status: "Yak Agent", Final: true})
				if out.review != nil {
					r.showFallbackReview(out.review)
				}
				if out.final {
					r.sendText(out.text + out.rest)
					return
				}
				id, v2 = "", false
				continue
			}
		} else {
			err := c.WriteStreamCard(ctx, id, out.text, out.final, out.failed)
			if out.final {
				if statusErr := c.SetStreamStatus(ctx, id, out.text, true, out.failed); err != nil && statusErr != nil {
					r.sendText(out.text + out.rest)
					return
				}
			} else if err != nil {
				log.Warnf("dingtalk: stream update failed, switching to text: %v", err)
				_ = c.SetStreamStatus(ctx, id, "已切换为文字回复。", true, false)
				id = ""
				continue
			}
		}
		if out.final {
			if out.rest != "" {
				r.sendText(out.rest)
			}
			return
		}
		last, lastState = out.text, out.frame.Status
		next = time.Now().Add(r.p.interval)
	}
}
