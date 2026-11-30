package notifytools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/notify"
	"github.com/yaklang/yaklang/common/notify/credential"
	dingtalkdriver "github.com/yaklang/yaklang/common/notify/drivers/dingtalk"
	feishudriver "github.com/yaklang/yaklang/common/notify/drivers/feishu"
)

// 凭证存储：IM 平台 AppID/AppSecret 在运行期由 ConfigureIMCredentials 工具注入，
// send_im_message 工具读取此处凭证发送。进程内单例。
var (
	credMu sync.RWMutex
	creds  = map[notify.PlatformType]*notify.SendConfig{}
)

func setCred(platform notify.PlatformType, cfg *notify.SendConfig) {
	credMu.Lock()
	defer credMu.Unlock()
	creds[platform] = cfg
}

func getCred(platform notify.PlatformType) *notify.SendConfig {
	credMu.RLock()
	defer credMu.RUnlock()
	return creds[platform]
}

// CreateNotifySendTools 构造 IM 远程通知相关的 AI 工具：
//   - send_im_message: 向飞书/钉钉等平台发送一条消息
//   - configure_im_credentials: 注入某平台的 AppID/AppSecret（凭证）
func CreateNotifySendTools() []*aitool.Tool {
	sendTool, err := aitool.New(
		"send_im_message",
		aitool.WithDescription(`Send a message to an IM platform (Feishu/Lark or DingTalk). Use this to proactively push results, alerts, or reports to a user or group chat. Prefer the enabled bot already configured in Yakit; its credentials are loaded automatically. Send when the user explicitly requests delivery or the active Forge/workflow clearly requires notification for its result; do not infer a recipient beyond the configured default. For Feishu, attachment_path can send one local HTML report as a file message, followed by the summary content as a separate message. For Feishu, if target_id is omitted, send to the bot owner's open_id. To send to a group, provide its chat_id as target_id and set receive_id_type to 'chat_id'. Do not ask the user to expose app_secret in chat. The configure_im_credentials tool is only a fallback for standalone setups without a saved bot configuration.`),
		aitool.WithVerboseName("Send IM Message"),
		aitool.WithVerboseNameZh("发送IM消息"),
		aitool.WithUsage("After preparing a report, call this tool when the user asks to send/push/notify through Feishu, or when the active Forge/workflow explicitly requires sending its result. For an HTML report, pass its local path in attachment_path and a concise summary in content; the tool sends the HTML file and summary as separate messages. Use msg_type=markdown for the summary. Prefer the saved Yakit Feishu bot and its owner as the default recipient. For a group, use the group chat_id and receive_id_type=chat_id. Report both returned message IDs or any partial failure."),
		aitool.WithKeywords([]string{"Feishu", "Lark", "IM message", "send notification", "send report", "飞书", "发送飞书", "飞书通知", "发送报告", "推送报告", "安全事件通报", "告警通知", "机器人消息"}),
		aitool.WithStringParam("platform",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description("Target IM platform. Currently supported: 'feishu' (Feishu/Lark), 'dingtalk' (DingTalk)."),
			aitool.WithParam_Enum("feishu", "dingtalk"),
		),
		aitool.WithStringParam("target_id",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Message recipient identifier. For Feishu, omitted means the saved bot owner's open_id; provide a chat_id to send to a group. For DingTalk, provide a staffId/outerUserId (single chat) or conversationId (group)."),
		),
		aitool.WithStringParam("content",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description("Message content. Plain text by default; when msg_type is 'markdown' this is the markdown body."),
		),
		aitool.WithStringParam("attachment_path",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Feishu only. Optional local .html/.htm report path to upload and send as a file attachment. The report is sent before the summary; the local path must be accessible to this Yak server."),
		),
		aitool.WithStringParam("msg_type",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Message type. Default 'text'. Options: 'text', 'markdown', 'card'."),
			aitool.WithParam_Enum("text", "markdown", "card"),
			aitool.WithParam_Default("text"),
		),
		aitool.WithStringParam("receive_id_type",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Feishu only. The type of target_id: 'open_id', 'chat_id', 'user_id', 'union_id', or 'email'. Default 'open_id'. Ignored by DingTalk."),
			aitool.WithParam_Default("open_id"),
		),
		aitool.WithBoolParam("is_group",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("DingTalk only. Set true to send to a group (target_id becomes the conversationId). Default false (single chat)."),
		),
		aitool.WithStringParam("card_title",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Optional title used when msg_type is 'card'."),
		),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			platform := notify.PlatformType(params.GetString("platform"))
			if platform == "" {
				return nil, stderrWrite(stderr, "platform is required")
			}
			cfg, bot, err := resolveSendConfig(platform)
			if err != nil {
				return nil, stderrWrite(stderr, err.Error())
			}
			attachmentPath := strings.TrimSpace(params.GetString("attachment_path"))
			var attachmentInfo os.FileInfo
			if attachmentPath != "" {
				if platform != notify.PlatformFeishu {
					return nil, stderrWrite(stderr, "attachment_path is currently supported only for Feishu")
				}
				ext := strings.ToLower(filepath.Ext(attachmentPath))
				if ext != ".html" && ext != ".htm" {
					return nil, stderrWrite(stderr, "attachment_path must point to an HTML report (.html or .htm)")
				}
				attachmentInfo, err = os.Stat(attachmentPath)
				if err != nil {
					return nil, stderrWrite(stderr, fmt.Sprintf("open HTML report %q: %v", attachmentPath, err))
				}
				if !attachmentInfo.Mode().IsRegular() || attachmentInfo.Size() <= 0 {
					return nil, stderrWrite(stderr, "attachment_path must point to a non-empty regular HTML report file")
				}
			}
			targetID := strings.TrimSpace(params.GetString("target_id"))
			receiveIDType := strings.TrimSpace(params.GetString("receive_id_type", "open_id"))
			if targetID == "" && platform == notify.PlatformFeishu && bot != nil {
				targetID = strings.TrimSpace(bot.OwnerID)
				receiveIDType = "open_id"
			}
			if targetID == "" {
				if platform == notify.PlatformFeishu {
					return nil, stderrWrite(stderr, "target_id is required; set the Feishu bot owner or provide a recipient/group ID")
				}
				return nil, stderrWrite(stderr, "target_id is required; provide a DingTalk recipient or conversation ID")
			}
			msgType := notify.MsgType(params.GetString("msg_type", "text"))
			msg := notifyToolMessage(msgType, params.GetString("content"), params.GetString("card_title"))
			reg := notify.NewRegistry()
			desc, err := descriptorForPlatform(platform)
			if err != nil {
				return nil, stderrWrite(stderr, err.Error())
			}
			reg.Register(desc)
			client := notify.NewClient(notify.WithRegistry(reg), notify.WithSendConfig(cfg))
			send := func(message *notify.Message) (*notify.Response, error) {
				return client.Do(context.Background(), &notify.Request{
					Platform: notify.Platform(platform),
					Action:   notify.ActionMessagesSend,
					Target: notify.Target{
						ID:     targetID,
						Kind:   notifyToolTargetKind(params.GetBool("is_group")),
						Native: notifyToolTargetNative(platform, receiveIDType),
					},
					Message: message,
				})
			}
			var attachmentResp *notify.Response
			if attachmentPath != "" {
				attachmentResp, err = send(&notify.Message{Files: []notify.Attachment{{
					Name:     filepath.Base(attachmentPath),
					MimeType: "text/html",
					Path:     attachmentPath,
					Size:     attachmentInfo.Size(),
				}}})
				if err != nil {
					return nil, stderrWrite(stderr, "send HTML attachment failed: "+err.Error())
				}
			}
			resp, err := send(msg)
			if err != nil {
				if attachmentResp != nil {
					return nil, stderrWrite(stderr, fmt.Sprintf("HTML attachment was sent (messageId=%s), but summary message failed: %v", attachmentResp.MessageID, err))
				}
				return nil, stderrWrite(stderr, err.Error())
			}
			out := map[string]any{
				"platform":  platform.String(),
				"messageId": resp.MessageID,
			}
			if attachmentResp != nil {
				out["attachmentMessageId"] = attachmentResp.MessageID
				out["attachmentName"] = filepath.Base(attachmentPath)
			}
			b, _ := json.Marshal(out)
			if attachmentResp != nil {
				log.Infof("send_im_message: %s -> %s (attachmentMessageId=%s, messageId=%s)", platform, targetID, attachmentResp.MessageID, resp.MessageID)
			} else {
				log.Infof("send_im_message: %s -> %s (messageId=%s)", platform, targetID, resp.MessageID)
			}
			return string(b), nil
		}),
	)
	if err != nil {
		log.Errorf("create send_im_message tool: %v", err)
	}

	credTool, err := aitool.New(
		"configure_im_credentials",
		aitool.WithDescription(`Fallback for standalone setups that have no saved Yakit bot configuration. Prefer the enabled bot configured in Yakit; do not ask the user to paste secrets into an ordinary chat. Credentials supplied here remain in process memory only.`),
		aitool.WithVerboseName("Configure IM Credentials"),
		aitool.WithVerboseNameZh("配置IM凭证"),
		aitool.WithStringParam("platform",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description("Platform to configure: 'feishu' or 'dingtalk'."),
			aitool.WithParam_Enum("feishu", "dingtalk"),
		),
		aitool.WithStringParam("app_id",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description("AppID. Feishu app_id, or DingTalk appKey."),
		),
		aitool.WithStringParam("app_secret",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description("AppSecret. Feishu app_secret, or DingTalk appSecret."),
		),
		aitool.WithStringParam("robot_secret",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("DingTalk custom group robot signing secret (optional)."),
		),
		aitool.WithStringParam("base_url",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Override the default platform API base URL (e.g. for Lark international: https://open.larksuite.com). Optional."),
		),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			platform := notify.PlatformType(params.GetString("platform"))
			if platform == "" {
				return nil, stderrWrite(stderr, "platform is required")
			}
			cfg := &notify.SendConfig{
				AppID:       params.GetString("app_id"),
				AppSecret:   params.GetString("app_secret"),
				RobotSecret: params.GetString("robot_secret"),
				BaseURL:     params.GetString("base_url"),
			}
			setCred(platform, cfg)
			return "ok: credentials configured for " + platform.String(), nil
		}),
	)
	if err != nil {
		log.Errorf("create configure_im_credentials tool: %v", err)
	}

	var tools []*aitool.Tool
	for _, t := range []*aitool.Tool{sendTool, credTool} {
		if t != nil {
			tools = append(tools, t)
		}
	}
	return tools
}

func stderrWrite(stderr io.Writer, msg string) error {
	_, err := stderr.Write([]byte(msg))
	return err
}

// resolveSendConfig reuses the persistent bot binding when available. This keeps
// the secret out of model arguments and makes an explicitly disabled bot
// unavailable for outbound sends. The in-memory config remains a fallback for
// standalone use where no persistent bot has been saved.
func resolveSendConfig(platform notify.PlatformType) (*notify.SendConfig, *credential.BotConfig, error) {
	bot, err := credential.GetBotConfig(platform.String())
	if err == nil && bot != nil {
		if !bot.Enabled {
			return nil, bot, fmt.Errorf("%s bot is disabled in Yakit; enable it before sending", platform)
		}
		if strings.TrimSpace(bot.AppID) == "" || strings.TrimSpace(bot.AppSecret) == "" {
			return nil, bot, fmt.Errorf("%s bot credentials are incomplete in Yakit", platform)
		}
		return bot.ToSendConfig(), bot, nil
	}
	if err != nil {
		if cfg := getCred(platform); cfg != nil {
			return cfg, nil, nil
		}
		return nil, nil, fmt.Errorf("load %s bot configuration: %w", platform, err)
	}
	if cfg := getCred(platform); cfg != nil {
		return cfg, nil, nil
	}
	return nil, nil, fmt.Errorf("no credentials configured for %s; bind an enabled bot in Yakit first", platform)
}

func descriptorForPlatform(platform notify.PlatformType) (notify.Descriptor, error) {
	switch platform {
	case notify.PlatformFeishu:
		return feishudriver.Descriptor(), nil
	case notify.PlatformDingTalk:
		return dingtalkdriver.Descriptor(), nil
	default:
		return notify.Descriptor{}, fmt.Errorf("unknown platform %s", platform)
	}
}

func notifyToolMessage(msgType notify.MsgType, content, title string) *notify.Message {
	switch msgType {
	case notify.MsgMarkdown:
		return &notify.Message{Type: notify.MessageMarkdown, Markdown: content}
	case notify.MsgCard:
		return &notify.Message{Type: notify.MessageCard, Text: content, Card: &notify.Card{Title: title, Content: content}}
	default:
		return &notify.Message{Type: notify.MessageText, Text: content}
	}
}

func notifyToolTargetKind(isGroup bool) notify.TargetKind {
	if isGroup {
		return notify.TargetChat
	}
	return notify.TargetUser
}

func notifyToolTargetNative(platform notify.PlatformType, receiveIDType string) notify.NativeOptions {
	if platform != notify.PlatformFeishu || receiveIDType == "" {
		return nil
	}
	return notify.NativeOptions{"receive_id_type": receiveIDType}
}
