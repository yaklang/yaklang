package dingtalk

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// V2 公共模板。运行中 content 是独立的流式区域，完成态只渲染 blockList。
// https://github.com/DingTalk-Real-AI/dingtalk-openclaw-connector/tree/main/docs/assets
const (
	v2Template = "675cde2f-f526-40cb-b828-f5b2b57b8b77.schema"
	v2Prefix   = "yak_v2_"
)

func NewV2CardID() string { return v2Prefix + uuid.NewString() }

type V2Block struct {
	Type     int        `json:"type"`
	Markdown string     `json:"markdown,omitempty"`
	Buttons  []V2Button `json:"btns,omitempty"`
}

type V2Button struct {
	Text   string `json:"text"`
	Color  string `json:"color"`
	Status string `json:"status"`
	Event  struct {
		Type   string `json:"type"`
		Params struct {
			ActionID string            `json:"actionId"`
			Params   map[string]string `json:"params"`
		} `json:"params"`
	} `json:"event"`
}

// 按钮只携带一次性随机标识，具体操作、输入及审批 ID 全部保留在引擎中。
func NewV2Button(label, token string, primary bool) V2Button {
	b := V2Button{Text: label, Color: "gray", Status: "normal"}
	if primary {
		b.Color = "blue"
	}
	b.Event.Type = "sendCardRequest"
	b.Event.Params.ActionID = token
	b.Event.Params.Params = map[string]string{"buttonId": token}
	return b
}

type V2Frame struct {
	Content, Status, Quote string
	Blocks                 []V2Block
	Final                  bool
}

// 按 UTF-8 字节数切分，优先沿段落断开，避免长中文回复在单个 Markdown 组件截断。
func V2Markdown(text string) []V2Block {
	const limit = 5800
	var blocks []V2Block
	for len(text) != 0 {
		n := len(text)
		if n > limit {
			n = limit
			if i := strings.LastIndexByte(text[:n], '\n'); i >= n/2 {
				n = i + 1
			}
			for !utf8.RuneStart(text[n]) {
				n--
			}
		}
		blocks = append(blocks, V2Block{Markdown: text[:n]})
		text = text[n:]
	}
	return blocks
}

func (c *Client) CreateV2Card(ctx context.Context, target CardTarget, id string) error {
	return c.deliverCard(ctx, target, id, v2Template, map[string]string{
		"blockList": "[]", "content": "", "copy_content": "", "flowStatus": "1", "statusLine": "Yak Agent · 正在处理…", "hasAction": "false",
	})
}

// 终帧先清空流式区域，随后通过实例更新一次性提交正文和操作栏。
// 动态按钮组已经包含停止操作，禁用模板自带的固定中止菜单以免重复。
func (c *Client) WriteV2Stream(ctx context.Context, id string, frame V2Frame) error {
	content := frame.Content
	if frame.Final {
		content = ""
	}
	return c.cardCall(ctx, http.MethodPut, "/v1.0/card/streaming", map[string]any{
		"outTrackId": id, "guid": uuid.NewString(), "key": "content", "content": content,
		"isFull": true, "isFinalize": frame.Final, "isError": false,
	})
}

func (c *Client) UpdateV2Card(ctx context.Context, id string, frame V2Frame) error {
	status, copyText := "2", ""
	blocks := frame.Blocks
	if frame.Final {
		status, copyText = "3", frame.Content
		blocks = append(V2Markdown(frame.Content), blocks...)
	}
	if blocks == nil {
		blocks = []V2Block{}
	}
	raw, err := json.Marshal(blocks)
	if err != nil {
		return err
	}
	return c.updateCard(ctx, id, map[string]string{
		"blockList": string(raw), "content": frame.Content, "copy_content": copyText,
		"statusLine": frame.Status, "quoteContent": frame.Quote, "flowStatus": status, "hasAction": "false",
	})
}
