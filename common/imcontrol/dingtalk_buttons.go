package imcontrol

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/notify"
	"github.com/yaklang/yaklang/common/notify/drivers/dingtalk"
)

// 每次换页、审批或结束都更换随机 ID。同一阶段多次刷新正文保留原按钮，
// 避免用户按下按钮时正好到达下一帧，导致点击被视为过期。
func (r *dingTalkRun) rowLocked(items ...string) dingtalk.V2Block {
	b := dingtalk.V2Block{Type: 4}
	if r.buttons == nil {
		r.buttons = make(map[string]string)
	}
	for i := 0; i < len(items); i += 2 {
		action, label := items[i], items[i+1]
		token := r.buttons[action]
		if token == "" {
			token = "yak_" + strings.ReplaceAll(uuid.NewString(), "-", "")
			r.buttons[action] = token
		}
		b.Buttons = append(b.Buttons, dingtalk.NewV2Button(label, token, i == 0))
	}
	return b
}

func (r *dingTalkRun) footerLocked() []dingtalk.V2Block {
	return []dingtalk.V2Block{r.rowLocked("retry", "重新生成", "new", "新建会话", "settings", "设置")}
}

func (r *dingTalkRun) runFrameLocked(text string) dingtalk.V2Frame {
	f := dingtalk.V2Frame{Content: text, Final: r.final, Quote: r.quote}
	state := "正在生成"
	until := time.Now()
	switch {
	case r.final:
		until = r.ended
		state = "已完成"
		if r.failed {
			state = "执行失败"
		} else if r.stopped {
			state = "已请求停止"
		} else if r.retired {
			state = "已结束"
		}
		if !r.retired {
			f.Blocks = r.footerLocked()
		}
	case r.review != nil:
		state = "等待审批"
		q := r.review
		// 流式区域位于按钮组下方，暂停期间把已生成的内容放到按钮之前。
		f.Blocks = dingtalk.V2Markdown(text)
		f.Blocks = append(f.Blocks, dingtalk.V2Markdown("**"+q.title+"**\n\n"+q.body+"\n\n仅任务发起人可以操作。拒绝将停止任务。")...)
		f.Blocks = append(f.Blocks, r.rowLocked("allow", "允许执行", "deny", "拒绝执行"))
		f.Content = "也可发送 /yes 或 /no。"
	default:
		if r.body.Len() == 0 {
			state = "正在处理"
		}
		if r.toolName != "" {
			state = "调用工具 · " + r.toolName
		}
		f.Blocks = []dingtalk.V2Block{r.rowLocked("stop", "停止生成")}
	}
	elapsed := until.Sub(r.started).Round(time.Second)
	if elapsed < time.Second {
		elapsed = time.Second
	}
	f.Status = fmt.Sprintf("Yak Agent · %s · %s", state, elapsed)
	if r.final {
		r.finalFrame = f
		r.finalFrame.Blocks = nil
	}
	return f
}

// 失效只影响当前卡片，不改变同一会话下一次提问的权限或审批模式。
func (r *dingTalkRun) retire() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.retired = true
	r.buttons = nil
	r.mu.Unlock()
}

func (r *dingTalkRun) markStopped() {
	r.mu.Lock()
	r.stopped = true
	r.mu.Unlock()
	r.finish("已请求停止任务。", true, false)
}

func (r *dingTalkRun) actionLocked(token string) string {
	if !r.retired && token != "" {
		for action, id := range r.buttons {
			if id == token {
				return action
			}
		}
	}
	return ""
}

func (e *Engine) dingTalkButton(s *imSession, r *dingTalkRun, token string) {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if s.dingTalkRun() != r {
		return
	}
	r.mu.Lock()
	action := r.actionLocked(token)
	q, final := r.review, r.final
	r.mu.Unlock()
	if action == "" {
		return
	}
	e.mu.Lock()
	current := e.sessions[s.sessionKey] == s
	chatType, threadID := s.chatType, s.threadID
	if current {
		s.lastActiveAt = time.Now()
	}
	e.mu.Unlock()
	if !current {
		return
	}

	if q != nil {
		if action == "allow" || action == "deny" {
			decision := "continue"
			if action == "deny" {
				decision = "stop"
			}
			e.submitDingTalkDecisionLocked(s, r, decision, q.trackID)
		}
		return
	}
	if !final {
		if action == "stop" {
			if err := sendCancelTask(s); err != nil {
				r.sendText("中断失败，请稍后重试 /stop。")
				return
			}
			r.markStopped()
		}
		return
	}
	// 终帧投递完毕再更新操作区，避免慢请求覆盖设置或重新启用旧按钮。
	<-r.done
	r.mu.Lock()
	if r.actionLocked(token) != action {
		r.mu.Unlock()
		return
	}
	frame := r.finalFrame
	r.mu.Unlock()
	msg := &notify.InboundMessage{Platform: notify.PlatformDingTalk, ChatID: r.chatID, SenderID: r.senderID, ChatType: chatType, ThreadID: threadID, ReplyContext: r.reply, Text: r.originalText}
	switch action {
	case "retry", "new":
		r.retire()
		if action == "retry" {
			frame.Status = "Yak Agent · 已重新发起"
			e.dispatchInputLocked(s, msg, r.input, r.paths)
		} else {
			s.resetForNew()
			e.writeSessionIMMeta(s)
			frame.Status = "Yak Agent · 已新建会话，直接发送下一条消息即可"
		}
		if err := r.p.client.UpdateV2Card(context.Background(), r.trackID, frame); err != nil {
			log.Warnf("dingtalk: cannot clear previous buttons: %v", err)
			if action == "new" {
				r.sendText("已新建会话，直接发送下一条消息即可。")
			}
		}
	default:
		if allowed, reason := e.checkOwnerPermission(s.platform, r.senderID); !allowed {
			r.sendText(reason)
			return
		}
		e.dingTalkSettings(r, msg, action, frame)
	}
}

// 与飞书设置卡复用校验、会话热更新和平台配置。所有操作均由服务端按钮表选择。
func (e *Engine) dingTalkSettings(r *dingTalkRun, msg *notify.InboundMessage, action string, frame dingtalk.V2Frame) {
	sub, option, _ := strings.Cut(action, "/")
	var feedback string
	switch sub {
	case "settings", "back", "confirm_yolo":
	case "set_review_policy", "set_granularity", "set_group_trigger", "toggle_reply_quote":
		msg.ActionValue = map[string]any{"sub": sub, "option": option}
		feedback, _ = e.applyConfigCardAction(msg)
	default:
		return
	}
	quote, mode, trigger := e.GetConfigForPlatform(string(msg.Platform))
	policy, _, _ := e.reviewConfigForMessage(msg)
	r.mu.Lock()
	if r.retired {
		r.mu.Unlock()
		return
	}
	r.buttons = nil
	switch action {
	case "back":
		frame.Blocks = r.footerLocked()
	case "confirm_yolo":
		frame.Blocks = []dingtalk.V2Block{
			{Markdown: "**切换到托管 YOLO？**\n\n当前会话中的工具将自动执行。仅在受控环境中使用。"},
			r.rowLocked("settings", "取消", "set_review_policy/yolo", "确认开启"),
		}
	default:
		if feedback != "" {
			feedback += "\n\n"
		}
		frame.Blocks = []dingtalk.V2Block{
			{Markdown: feedback + "**当前会话 · 执行审批**　" + reviewPolicyLabel(policy)},
			r.rowLocked("set_review_policy/manual", "人工审批", "set_review_policy/ai", "协同 AI", "confirm_yolo", "托管 YOLO"),
			{Markdown: "**钉钉 · 回复模式**　" + replyGranularityLabel(mode)},
			r.rowLocked("set_granularity/standard", "标准", "set_granularity/summary", "精简", "set_granularity/detailed", "详细"),
			{Markdown: "**钉钉 · 群聊触发**　" + groupTriggerLabel(trigger)},
			r.rowLocked("set_group_trigger/must_at", "必须 @", "set_group_trigger/allow_all", "所有消息"),
			r.rowLocked("back", "返回回答", "toggle_reply_quote", map[bool]string{true: "关闭引用", false: "开启引用"}[quote]),
		}
	}
	r.mu.Unlock()
	if err := r.p.client.UpdateV2Card(context.Background(), r.trackID, frame); err != nil {
		log.Warnf("dingtalk: settings update failed: %v", err)
		r.sendText(strings.TrimSpace(feedback + "\n\n设置卡刷新失败，可用 /config 查看当前设置。"))
	}
}
