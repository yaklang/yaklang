package dingtalk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/notify/internal/httpclient"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
)

// 公共模板分别遵循 DingTalk Channel SDK 的流式协议和钉钉官方
// OpenClaw 连接器的原生表单协议。模板变量只支持字符串。
const (
	streamTemplate    = "02fcf2f4-5e02-4a85-b672-46d1f715543e.schema"
	reviewTemplate    = "c2a6355b-9724-4f7e-9653-d33fcb3311bb.schema"
	instancesPath     = "/v1.0/card/instances"
	topicCardCallback = "/v1.0/card/instances/callback"
	reviewPrefix      = "yak_review_"
)

// CardTarget 固定在触发本轮任务的消息上。群聊和单聊使用不同类型的标识。
type CardTarget struct {
	SpaceID, StaffID, CorpID, RobotCode string
	group                               bool
}

func CardTargetFromReply(reply string) CardTarget {
	var rc replyContext
	if json.Unmarshal([]byte(reply), &rc) != nil {
		return CardTarget{}
	}
	target := CardTarget{StaffID: rc.SenderStaffID, CorpID: rc.SenderCorpID, RobotCode: rc.RobotCode, group: rc.IsGroup}
	if rc.IsGroup {
		if rc.ConversationID != "" {
			target.SpaceID = "dtv1.card//IM_GROUP." + rc.ConversationID
		}
	} else if rc.SenderStaffID != "" {
		target.SpaceID = "dtv1.card//IM_ROBOT." + rc.SenderStaffID
	}
	return target
}

func (c *Client) cardCall(ctx context.Context, method, path string, body any) error {
	cfg := c.loadConfig()
	token, err := c.tokens.getToken()
	if err != nil {
		return fmt.Errorf("dingtalk card: cannot get app access token")
	}
	timeout := cfg.Timeout
	if timeout <= 0 || timeout > 10*time.Second {
		timeout = 10 * time.Second
	}
	opts := append(buildHTTPOpts(cfg.Proxy, timeout), lowhttp.WithContext(ctx), lowhttp.WithSaveHTTPFlow(false))
	headers := jsonHeaders()
	headers["x-acs-dingtalk-access-token"] = token
	res, err := httpclient.Do(method, strings.TrimRight(c.base(), "/")+path, headers, nil, body, opts...)
	if err != nil {
		return fmt.Errorf("dingtalk card %s %s: transport failure", method, path)
	}
	// 即使 HTTP 200，deliver 的每个目标仍可能单独失败。不要把回复正文或密钥写入日志。
	var reply any
	if res.StatusCode/100 != 2 || (len(res.Body) > 0 && (json.Unmarshal(res.Body, &reply) != nil || cardRejected(reply))) {
		return fmt.Errorf("dingtalk card %s %s rejected (HTTP %d)", method, path, res.StatusCode)
	}
	return nil
}

func cardRejected(result any) bool {
	switch v := result.(type) {
	case map[string]any:
		if ok, exists := v["success"].(bool); exists && !ok {
			return true
		}
		for _, key := range []string{"errcode", "code"} {
			if code := v[key]; code != nil {
				switch strings.ToLower(fmt.Sprint(code)) {
				case "", "0", "200", "ok", "success":
				default:
					return true
				}
			}
		}
		return cardRejected(v["result"]) || cardRejected(v["deliverResults"])
	case []any:
		for _, item := range v {
			if cardRejected(item) {
				return true
			}
		}
	case bool:
		return !v
	}
	return false
}

func (c *Client) deliverCard(ctx context.Context, target CardTarget, id, template string, params map[string]string) error {
	if target.SpaceID == "" {
		return fmt.Errorf("dingtalk card: missing recipient")
	}
	create := map[string]any{
		"outTrackId": id, "cardTemplateId": template, "callbackType": "STREAM",
		"cardData":              map[string]any{"cardParamMap": params},
		"imGroupOpenSpaceModel": map[string]bool{"supportForward": false},
		"imRobotOpenSpaceModel": map[string]bool{"supportForward": false},
	}
	robotCode := target.RobotCode
	if robotCode == "" {
		robotCode = c.loadConfig().AppID
	}
	delivery := map[string]any{"outTrackId": id, "openSpaceId": target.SpaceID, "userIdType": 1}
	model := map[string]any{"robotCode": robotCode, "extension": map[string]string{"dynamicSummary": "true"}}
	if target.group {
		delivery["imGroupOpenDeliverModel"] = model
	} else {
		model["spaceType"] = "IM_ROBOT"
		delivery["imRobotOpenDeliverModel"] = model
	}
	if template == reviewTemplate {
		for k, v := range delivery {
			create[k] = v
		}
		return c.cardCall(ctx, http.MethodPost, instancesPath+"/createAndDeliver", create)
	}
	if err := c.cardCall(ctx, http.MethodPost, instancesPath, create); err != nil {
		return err
	}
	return c.cardCall(ctx, http.MethodPost, instancesPath+"/deliver", delivery)
}

func (c *Client) updateCard(ctx context.Context, id string, params map[string]string) error {
	return c.cardCall(ctx, http.MethodPut, instancesPath, map[string]any{
		"outTrackId": id, "cardData": map[string]any{"cardParamMap": params},
		"cardUpdateOptions": map[string]bool{"updateCardDataByKey": true},
	})
}

func (c *Client) CreateStreamCard(ctx context.Context, target CardTarget) (string, error) {
	id := "yak_stream_" + uuid.NewString()
	err := c.deliverCard(ctx, target, id, streamTemplate, map[string]string{"config": `{"autoLayout":true}`, "flowStatus": "1"})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (c *Client) SetStreamStatus(ctx context.Context, id, text string, final, failed bool) error {
	status := "2"
	if failed {
		status = "5"
	} else if final {
		status = "3"
	}
	return c.updateCard(ctx, id, map[string]string{
		"flowStatus": status, "msgContent": text, "staticMsgContent": "",
		"sys_full_json_obj": `{"order":["msgContent"]}`, "config": `{"autoLayout":true}`,
	})
}

func (c *Client) WriteStreamCard(ctx context.Context, id, text string, final, failed bool) error {
	return c.cardCall(ctx, http.MethodPut, "/v1.0/card/streaming", map[string]any{
		"outTrackId": id, "guid": uuid.NewString(), "key": "msgContent", "content": text,
		"isFull": true, "isFinalize": final, "isError": failed,
	})
}

func NewReviewID() string { return reviewPrefix + uuid.NewString() }

// SendReviewCard 使用必选单选框，不提供默认选项，避免空表单被视为同意。
func (c *Client) SendReviewCard(ctx context.Context, t CardTarget, id, question, title, body string) error {
	const form = `{"fields":[{"name":"decision","type":"CHECKBOX_GROUP","label":"本次操作","required":true,"options":[{"text":"确认继续","value":"continue"},{"text":"停止任务","value":"stop"}]}]}`
	return c.deliverCard(ctx, t, id, reviewTemplate, map[string]string{
		"question_id": question, "question_title": title, "question_desc": body,
		"card_status": "pending", "form_btn_text": "提交决定", "form": form,
		"selected_text": "", "selected_values": "[]",
	})
}

func (c *Client) CloseReviewCard(ctx context.Context, id, state, description string) error {
	label := map[string]string{"submitted": "已确认", "cancelled": "已停止", "expired": "已失效"}[state]
	return c.updateCard(ctx, id, map[string]string{"card_status": state, "form_btn_text": label, "question_desc": description, "question_title": label, "form": `{"fields":[]}`})
}
