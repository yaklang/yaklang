package dingtalk

import (
	"encoding/json"
	"strings"

	"github.com/yaklang/yaklang/common/notify"
)

// ButtonCallback 不包含任何客户端指定的命令或审批值。
type ButtonCallback struct {
	TrackID, ButtonID, SpaceID, CorpID string
}

// ReviewCallback 只接受平台事件信封中的操作人。表单仅能提供选项，
// 不能提供会话、用户、AI 交互 ID 或任意命令。
type ReviewCallback struct {
	TrackID, QuestionID, Decision, SpaceID, CorpID string
}

// 不同版本的 Stream 可能把 content / cardPrivateData / form 编成 JSON 字符串。
func decodeObject(raw json.RawMessage, dest any) bool {
	if len(raw) == 0 {
		return false
	}
	if raw[0] == '"' {
		var str string
		if json.Unmarshal(raw, &str) != nil {
			return false
		}
		raw = []byte(str)
	}
	return json.Unmarshal(raw, dest) == nil
}

func parseCardCallback(data string) *notify.InboundMessage {
	var event struct {
		UserID  string          `json:"userId"`
		CorpID  string          `json:"corpId"`
		SpaceID string          `json:"openSpaceId"`
		TrackID string          `json:"outTrackId"`
		Content json.RawMessage `json:"content"`
		Value   json.RawMessage `json:"value"`
		Data    json.RawMessage `json:"dataContent"`
		Private json.RawMessage `json:"cardPrivateData"`
	}
	if json.Unmarshal([]byte(data), &event) != nil || strings.TrimSpace(event.UserID) == "" {
		return nil
	}
	type privateData struct {
		TrackID string          `json:"outTrackId"`
		Actions []string        `json:"actionIds"`
		Params  json.RawMessage `json:"params"`
	}
	var private privateData
	for _, raw := range []json.RawMessage{event.Private, event.Content, event.Value, event.Data} {
		var block struct {
			privateData
			Private json.RawMessage `json:"cardPrivateData"`
		}
		if !decodeObject(raw, &block) {
			continue
		}
		candidate := block.privateData
		if len(block.Private) > 0 {
			candidate = privateData{}
			if !decodeObject(block.Private, &candidate) {
				return nil
			}
			if len(candidate.Params) == 0 {
				candidate.Params = block.Params
			}
		}
		if len(candidate.Actions) == 0 {
			continue
		}
		for _, id := range []string{block.TrackID, candidate.TrackID} {
			if id == "" {
				continue
			}
			if event.TrackID != "" && id != event.TrackID {
				return nil
			}
			event.TrackID = id
		}
		private = candidate
		break
	}
	if len(private.Actions) != 1 || private.Actions[0] == "" {
		return nil
	}
	if strings.HasPrefix(event.TrackID, v2Prefix) {
		token := private.Actions[0]
		var args struct {
			ButtonID string `json:"buttonId"`
		}
		if len(private.Params) > 0 && !decodeObject(private.Params, &args) {
			return nil
		}
		if token == "request" {
			token = args.ButtonID
		}
		if !strings.HasPrefix(token, "yak_") || (args.ButtonID != "" && token != args.ButtonID) {
			return nil
		}
		return &notify.InboundMessage{
			Platform: notify.PlatformDingTalk, IsCardAction: true, SenderID: strings.TrimSpace(event.UserID),
			ReplyContext: ButtonCallback{TrackID: event.TrackID, ButtonID: token, SpaceID: event.SpaceID, CorpID: event.CorpID},
		}
	}
	if !strings.HasPrefix(event.TrackID, reviewPrefix) {
		return nil
	}
	var params struct {
		Cancel any             `json:"user_cancel"`
		Form   json.RawMessage `json:"form"`
	}
	if !decodeObject(private.Params, &params) {
		return nil
	}
	decision := ""
	switch params.Cancel {
	case true, "true":
		decision = "stop"
	case nil, false, "false":
		var form struct {
			Decision json.RawMessage `json:"decision"`
		}
		if !decodeObject(params.Form, &form) {
			return nil
		}
		if json.Unmarshal(form.Decision, &decision) != nil {
			var choice struct {
				Value string `json:"value"`
			}
			if !decodeObject(form.Decision, &choice) {
				return nil
			}
			decision = choice.Value
		}
	}
	if decision != "continue" && decision != "stop" {
		return nil
	}
	return &notify.InboundMessage{
		Platform: notify.PlatformDingTalk, IsCardAction: true, SenderID: strings.TrimSpace(event.UserID),
		ReplyContext: ReviewCallback{TrackID: event.TrackID, QuestionID: private.Actions[0], Decision: decision, SpaceID: event.SpaceID, CorpID: event.CorpID},
	}
}
