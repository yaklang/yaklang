package dingtalk

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/notify"
	"github.com/yaklang/yaklang/common/notify/internal/httpclient"
	"github.com/yaklang/yaklang/common/notify/internal/onboarding"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"rsc.io/qr"
)

// 钉钉应用扫码注册（device-code onboarding）官方流程。
//
// https://alidocs.dingtalk.com/i/p/e3RmQbVpR0ydkGaP/docs/NkDwLng8ZQ6mY37xSpRkYB5pJKMEvZBY
//
//	端点（base = https://oapi.dingtalk.com，JSON body）：
//	  POST /app/registration/init  body {"source":"DING_DWS_CLAW"}  -> {"nonce":"..."}
//	  POST /app/registration/begin body {nonce, welcome_message}    -> {device_code, verification_uri_complete, interval, expires_in, ...}
//	  POST /app/registration/poll  body {"device_code":"..."}      -> {status, client_id, client_secret, user_id, fail_reason}
//
// 用户扫码 → 钉钉页面创建/绑定机器人 → poll 返回 SUCCESS + client_id/client_secret，
// 即可直接用于 Stream 接收 + 发送，免去手动建应用填凭证。
const (
	registrationSource = "DING_DWS_CLAW"
	// 钉钉发布应用后自动发送，留空会回退到平台默认欢迎语。此时桌面端
	// 可能还没拿到凭证，不能提示用户发消息或用命令测试连接。
	registrationWelcome = "钉钉授权完成，正在连接 Yak Agent。请等连接成功后再发消息。可在电脑端「移动端控制」查看进度。"

	registrationInitPath  = "/app/registration/init"
	registrationBeginPath = "/app/registration/begin"
	registrationPollPath  = "/app/registration/poll"
)

// registrationBase 钉钉扫码注册默认域名（oapi，与新版 api.dingtalk.com 区分）。
// 用包变量而非常量，便于测试覆盖到本地 mock server。
var registrationBase = registrationBaseURL

// registrationBaseURL 钉钉扫码注册默认域名（oapi，与新版 api.dingtalk.com 区分）。
const registrationBaseURL = "https://oapi.dingtalk.com"

// 钉钉注册端点响应结构。
type registrationInitResp struct {
	Nonce   string `json:"nonce"`
	ErrCode int    `json:"errcode"`
	ErrMsg  string `json:"errmsg"`
}
type registrationBeginResp struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
	ErrCode                 int    `json:"errcode"`
	ErrMsg                  string `json:"errmsg"`
}
type registrationPollResp struct {
	Status       string `json:"status"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	UserID       string `json:"user_id"` // 完成授权的用户 staffId，旧版响应可能没有此字段
	FailReason   string `json:"fail_reason"`
	ErrCode      int    `json:"errcode"`
	ErrMsg       string `json:"errmsg"`
}

// registrationPost 调一次钉钉 onboarding 端点（JSON body）。
func registrationPost(ctx context.Context, base, path string, body any, out any) error {
	urlStr := base + path
	headers := map[string]string{"Content-Type": "application/json"}
	result, err := httpclient.Do("POST", urlStr, headers, nil, body,
		lowhttp.WithContext(ctx), lowhttp.WithTimeout(15*time.Second), lowhttp.WithSaveHTTPFlow(false))
	if err != nil {
		return fmt.Errorf("%w: %v", onboarding.ErrTemporary, err)
	}
	// poll 的响应可能包含应用密钥，不能将原始响应放进错误消息。
	if result.StatusCode == 429 || result.StatusCode >= 500 {
		return fmt.Errorf("%w: HTTP %d", onboarding.ErrTemporary, result.StatusCode)
	}
	if result.StatusCode != 200 {
		return fmt.Errorf("dingtalk onboarding %s: HTTP %d", path, result.StatusCode)
	}
	if err := json.Unmarshal(result.Body, out); err != nil {
		return fmt.Errorf("dingtalk onboarding %s: decode: %w", path, err)
	}
	return nil
}

// RunOnboarding 执行完整的钉钉扫码注册流程，通过 handler 流式推送状态。
//
// opts 预留，钉钉暂未使用。
// gRPC 层只通过 notify driver 的 onboarding:start stream 入口触发。
// timeoutSeconds<=0 时默认 600s。
func RunOnboarding(timeoutSeconds int, opts map[string]string, handler notify.OnboardingHandler) error {
	return runOnboarding(context.Background(), timeoutSeconds, opts, handler)
}

func runOnboarding(ctx context.Context, timeoutSeconds int, opts map[string]string, handler notify.OnboardingHandler) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if handler == nil {
		return fmt.Errorf("dingtalk onboarding handler is nil")
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 600
	}
	base := registrationBase

	// 1) init：拿 nonce
	var initRes registrationInitResp
	if err := registrationPost(ctx, base, registrationInitPath, map[string]string{
		"source": registrationSource,
	}, &initRes); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return handler(&notify.OnboardingStep{State: "error", Message: fmt.Sprintf("init failed: %v", err)})
	}
	if initRes.ErrCode != 0 {
		return handler(&notify.OnboardingStep{State: "error", Message: fmt.Sprintf("init errcode=%d: %s", initRes.ErrCode, initRes.ErrMsg)})
	}
	if initRes.Nonce == "" {
		return handler(&notify.OnboardingStep{State: "error", Message: "init: missing nonce"})
	}

	// 2) begin：拿 device_code + 扫码 URL
	var beginRes registrationBeginResp
	if err := registrationPost(ctx, base, registrationBeginPath, map[string]string{
		"nonce":           initRes.Nonce,
		"welcome_message": registrationWelcome,
	}, &beginRes); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return handler(&notify.OnboardingStep{State: "error", Message: fmt.Sprintf("begin failed: %v", err)})
	}
	if beginRes.ErrCode != 0 {
		return handler(&notify.OnboardingStep{State: "error", Message: fmt.Sprintf("begin errcode=%d: %s", beginRes.ErrCode, beginRes.ErrMsg)})
	}
	if beginRes.DeviceCode == "" || beginRes.VerificationURIComplete == "" {
		return handler(&notify.OnboardingStep{State: "error", Message: "begin: incomplete response"})
	}

	// 推送二维码给前端（URL + 渲染好的 PNG，前端零依赖直接 <img> 展示）
	qrPNG := renderQRPNG(beginRes.VerificationURIComplete)
	if err := handler(&notify.OnboardingStep{
		State: "qr",
		QrURL: beginRes.VerificationURIComplete,
		QrPNG: qrPNG,
	}); err != nil {
		return err
	}

	interval := beginRes.Interval
	if interval <= 0 {
		interval = 3
	}
	return onboarding.Poll(ctx, timeoutSeconds, beginRes.ExpiresIn, interval, handler, func(ctx context.Context) (*notify.OnboardingStep, error) {
		var pollRes registrationPollResp
		if err := registrationPost(ctx, base, registrationPollPath, map[string]string{
			"device_code": beginRes.DeviceCode,
		}, &pollRes); err != nil {
			return nil, err
		}
		return registrationStep(pollRes), nil
	})
}

func registrationStep(pollRes registrationPollResp) *notify.OnboardingStep {
	if pollRes.ErrCode != 0 {
		return &notify.OnboardingStep{State: "error", Message: fmt.Sprintf("poll errcode=%d: %s", pollRes.ErrCode, pollRes.ErrMsg)}
	}

	// 扫码后还可能需要创建、选择、发布或审批。继续用同一个 device_code
	// 轮询，只有 SUCCESS 且凭证齐全时才让桌面端保存机器人。
	var progress string
	switch strings.ToUpper(strings.TrimSpace(pollRes.Status)) {
	case "", "WAITING":
		progress = "等待钉钉扫码"
	case "SCANNED":
		progress = "已扫码，等待钉钉授权结果"
	case "CREATING":
		progress = "正在创建钉钉机器人"
	case "SELECTING":
		progress = "请在钉钉中选择要绑定的应用"
	case "PUBLISHING":
		progress = "正在发布钉钉应用"
	case "APPROVING":
		progress = "等待钉钉管理员审批"
	case "SUCCESS":
		if strings.TrimSpace(pollRes.ClientID) == "" || strings.TrimSpace(pollRes.ClientSecret) == "" {
			return &notify.OnboardingStep{State: "error", Message: "扫码成功但未获取到钉钉应用凭证"}
		}
		result := &notify.OnboardingResult{
			AppID:     pollRes.ClientID,
			AppSecret: pollRes.ClientSecret,
			Platform:  notify.PlatformDingTalk,
			OwnerID:   strings.TrimSpace(pollRes.UserID),
		}
		return &notify.OnboardingStep{State: "success", Result: result, Message: "onboarding succeeded"}
	case "FAIL":
		msg := pollRes.FailReason
		if msg == "" {
			msg = "钉钉扫码创建失败"
		}
		return &notify.OnboardingStep{State: "error", Message: msg}
	case "EXPIRED":
		return &notify.OnboardingStep{State: "expired", Message: "钉钉扫码已过期，请重新创建"}
	default:
		return &notify.OnboardingStep{State: "error", Message: fmt.Sprintf("未知状态: %s", pollRes.Status)}
	}
	return &notify.OnboardingStep{State: "pending", Message: progress}
}

// renderQRPNG 把内容渲染成二维码 PNG 字节（rsc.io/qr）。
// 失败时返回 nil，调用方应回退到用 QrURL 自行渲染或展示链接。
func renderQRPNG(content string) []byte {
	if content == "" {
		return nil
	}
	code, err := qr.Encode(content, qr.Q)
	if err != nil {
		log.Warnf("dingtalk onboarding: render qr failed: %v", err)
		return nil
	}
	return code.PNG()
}
