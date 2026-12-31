package feishu

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/notify"
	"github.com/yaklang/yaklang/common/notify/internal/onboarding"
	"rsc.io/qr"
)

// 飞书/Lark 应用注册（device-code onboarding）官方流程。
//
// 端点：POST <base>/oauth/v1/app/registration  (form-encoded)
//
//	action=init  -> 检查是否支持 client_secret
//	action=begin -> 拿 device_code + verification_uri_complete(扫码URL) + interval + expire_in
//	action=poll  -> 轮询，成功返回 client_id/client_secret
//
// 默认域名：飞书 https://accounts.feishu.cn，Lark 海外版 https://accounts.larksuite.com
// 通过 BaseURL 切换（前端可让用户选飞书/Lark）。
const (
	accountsFeishuBase = "https://accounts.feishu.cn"
	accountsLarkBase   = "https://accounts.larksuite.com"
	onboardingPath     = "/oauth/v1/app/registration"
)

type registrationInitResp struct {
	SupportedAuthMethods []string `json:"supported_auth_methods"`
	Error                string   `json:"error"`
	ErrorDescription     string   `json:"error_description"`
}
type registrationBeginResp struct {
	DeviceCode              string `json:"device_code"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	Interval                int    `json:"interval"`
	ExpireIn                int    `json:"expire_in"`
	Error                   string `json:"error"`
	ErrorDescription        string `json:"error_description"`
}
type registrationPollResp struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	UserInfo     struct {
		OpenID      string `json:"open_id"`
		TenantBrand string `json:"tenant_brand"`
	} `json:"user_info"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

// accountsBase 根据 isLark 选择 onboarding 域名。
func accountsBase(isLark bool) string {
	if isLark {
		return accountsLarkBase
	}
	return accountsFeishuBase
}

// registrationCall 调一次 onboarding 端点（form-encoded）。
func registrationCall(ctx context.Context, base, action string, params map[string]string, out any) error {
	form := url.Values{}
	form.Set("action", action)
	for k, v := range params {
		form.Set(k, v)
	}
	urlStr := base + onboardingPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, urlStr, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", onboarding.ErrTemporary, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return fmt.Errorf("%w: HTTP %d", onboarding.ErrTemporary, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: %v", onboarding.ErrTemporary, err)
	}
	// OAuth 可能用 HTTP 400 表示 authorization_pending 等协议状态。
	// 没有协议错误码的失败响应不能当作授权成功或继续等待。
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &failure) != nil || failure.Error == "" {
			return fmt.Errorf("feishu onboarding %s: HTTP %d", action, resp.StatusCode)
		}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode %s response (HTTP %d): %w", action, resp.StatusCode, err)
	}
	return nil
}

// RunOnboarding 执行完整的飞书/Lark 扫码注册流程，通过 handler 流式推送状态。
//
// opts 里用 "is_lark"="true" 切换 Lark 海外版域名。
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
		return fmt.Errorf("onboarding handler is nil")
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 600
	}
	isLark := strings.EqualFold(opts["is_lark"], "true")
	platform := notify.PlatformFeishu
	if isLark {
		platform = notify.PlatformType("lark")
	}
	return runRegistration(ctx, accountsBase(isLark), platform, timeoutSeconds, opts, handler)
}

func runRegistration(ctx context.Context, base string, platform notify.PlatformType, timeoutSeconds int, opts map[string]string, handler notify.OnboardingHandler) error {
	// 1) init：检查环境是否支持 client_secret
	var initRes registrationInitResp
	if err := registrationCall(ctx, base, "init", nil, &initRes); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return handler(&notify.OnboardingStep{State: "error", Message: fmt.Sprintf("init failed: %v", err)})
	}
	if initRes.Error != "" {
		return handler(&notify.OnboardingStep{State: "error", Message: fmt.Sprintf("%s: %s", initRes.Error, initRes.ErrorDescription)})
	}
	if len(initRes.SupportedAuthMethods) > 0 && !containsAuthMethod(initRes.SupportedAuthMethods, "client_secret") {
		return handler(&notify.OnboardingStep{State: "error", Message: "current environment does not support client_secret auth"})
	}

	// 2) begin：拿 device_code + 扫码 URL
	var beginRes registrationBeginResp
	beginParams := map[string]string{
		"archetype":         "PersonalAgent",
		"auth_method":       "client_secret",
		"request_user_info": "open_id",
	}
	if err := registrationCall(ctx, base, "begin", beginParams, &beginRes); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return handler(&notify.OnboardingStep{State: "error", Message: fmt.Sprintf("begin failed: %v", err)})
	}
	if beginRes.Error != "" {
		return handler(&notify.OnboardingStep{State: "error", Message: fmt.Sprintf("%s: %s", beginRes.Error, beginRes.ErrorDescription)})
	}
	if beginRes.DeviceCode == "" || beginRes.VerificationURIComplete == "" {
		return handler(&notify.OnboardingStep{State: "error", Message: "incomplete onboarding response"})
	}

	// 推送二维码给前端（URL + 渲染好的 PNG，前端零依赖直接 <img> 展示）。
	// IM 消息事件和卡片按钮回调都需要在扫码注册时申请；否则新建应用可能
	// 只能展示卡片，不能在客户端输入消息或把按钮点击推给后端。
	qrURL, err := buildFeishuOnboardingQRURL(beginRes.VerificationURIComplete, opts)
	if err != nil {
		return handler(&notify.OnboardingStep{State: "error", Message: fmt.Sprintf("build qr url failed: %v", err)})
	}
	qrPNG := renderQRPNG(qrURL)
	if err := handler(&notify.OnboardingStep{
		State: "qr",
		QrURL: qrURL,
		QrPNG: qrPNG,
	}); err != nil {
		return err
	}

	interval := beginRes.Interval
	if interval <= 0 {
		interval = 5
	}
	return onboarding.Poll(ctx, timeoutSeconds, beginRes.ExpireIn, interval, handler, func(ctx context.Context) (*notify.OnboardingStep, error) {
		var pollRes registrationPollResp
		if err := registrationCall(ctx, base, "poll", map[string]string{"device_code": beginRes.DeviceCode}, &pollRes); err != nil {
			return nil, err
		}
		if pollRes.Error == "" && (pollRes.ClientID != "" || pollRes.ClientSecret != "") {
			if strings.TrimSpace(pollRes.ClientID) == "" || strings.TrimSpace(pollRes.ClientSecret) == "" {
				return &notify.OnboardingStep{State: "error", Message: "扫码成功但未获取到完整的飞书应用凭证"}, nil
			}
			result := onboardingResultFromPoll(platform, pollRes)
			return &notify.OnboardingStep{State: "success", Result: result, Message: "onboarding succeeded"}, nil
		}
		switch pollRes.Error {
		case "", "authorization_pending":
			return &notify.OnboardingStep{State: "pending", Message: "等待扫码确认"}, nil
		case "slow_down":
			return nil, onboarding.ErrSlowDown
		case "access_denied":
			return &notify.OnboardingStep{State: "error", Message: "用户已拒绝授权"}, nil
		case "expired_token":
			return &notify.OnboardingStep{State: "expired", Message: "授权已过期，请刷新二维码重试"}, nil
		default:
			return &notify.OnboardingStep{State: "error", Message: fmt.Sprintf("%s: %s", pollRes.Error, pollRes.ErrorDescription)}, nil
		}
	})
}

func onboardingResultFromPoll(platform notify.PlatformType, pollRes registrationPollResp) *notify.OnboardingResult {
	return &notify.OnboardingResult{
		AppID:     pollRes.ClientID,
		AppSecret: pollRes.ClientSecret,
		Platform:  platform,
		OwnerID:   strings.TrimSpace(pollRes.UserInfo.OpenID),
	}
}

func containsAuthMethod(values []string, expected string) bool {
	for _, v := range values {
		if strings.EqualFold(strings.TrimSpace(v), expected) {
			return true
		}
	}
	return false
}

func buildFeishuOnboardingQRURL(rawURL string, opts map[string]string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("from", "sdk")
	query.Set("tp", "sdk")
	query.Set("source", "go-sdk/yaklang-im")
	encodedAddons, err := encodeFeishuOnboardingAddons()
	if err != nil {
		return "", err
	}
	query.Set("addons", encodedAddons)
	if strings.EqualFold(opts["create_only"], "true") {
		query.Set("createOnly", "true")
	}
	if appID := strings.TrimSpace(opts["app_id"]); appID != "" {
		query.Set("clientID", appID)
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func encodeFeishuOnboardingAddons() (string, error) {
	payload := map[string]any{
		"events": map[string]any{
			"items": map[string]any{
				"tenant": []string{"im.message.receive_v1"},
			},
		},
		"callbacks": map[string]any{
			"items": []string{"card.action.trigger"},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	writer := gzip.NewWriter(&buf)
	if _, err := writer.Write(body); err != nil {
		_ = writer.Close()
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

// renderQRPNG 把内容渲染成二维码 PNG 字节（rsc.io/qr）。
// 失败时返回 nil，调用方应回退到用 QrURL 自行渲染或展示链接。
func renderQRPNG(content string) []byte {
	if content == "" {
		return nil
	}
	code, err := qr.Encode(content, qr.Q)
	if err != nil {
		log.Warnf("feishu onboarding: render qr failed: %v", err)
		return nil
	}
	return code.PNG()
}
