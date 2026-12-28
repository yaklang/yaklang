package dingtalk

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/notify"
)

// mockRegistrationServer 按顺序返回各次 poll 的响应。
func mockRegistrationServer(t *testing.T, pollResponses ...string) {
	t.Helper()
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		switch r.URL.Path {
		case registrationInitPath:
			_, _ = w.Write([]byte(`{"nonce":"test-nonce"}`))
		case registrationBeginPath:
			if body["nonce"] != "test-nonce" {
				t.Error("missing registration nonce")
			}
			welcome, _ := body["welcome_message"].(string)
			if !strings.Contains(welcome, "正在连接 Yak Agent") || !strings.Contains(welcome, "连接成功后再发消息") ||
				strings.Contains(welcome, "欢迎") || strings.Contains(welcome, "/status") || strings.Contains(welcome, "已连接") {
				t.Errorf("unexpected registration welcome: %q", welcome)
			}
			_, _ = w.Write([]byte(`{"device_code":"dc-1","user_code":"uc-1","verification_uri":"https://login.dingtalk.com","verification_uri_complete":"https://login.dingtalk.com/oauth2/auth?dc=dc-1","expires_in":600,"interval":1}`))
		case registrationPollPath:
			if body["device_code"] != "dc-1" {
				t.Errorf("unexpected device_code")
			}
			n := int(atomic.AddInt32(&calls, 1))
			if n > len(pollResponses) {
				t.Errorf("unexpected poll #%d", n)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, pollResponses[n-1])
		default:
			w.WriteHeader(404)
		}
	}))
	useRegistrationServer(t, srv)
}

func useRegistrationServer(t *testing.T, srv *httptest.Server) {
	t.Helper()
	previous := registrationBase
	registrationBase = srv.URL
	t.Cleanup(func() {
		registrationBase = previous
		srv.Close()
	})
}

func TestRunOnboarding_Success(t *testing.T) {
	mockRegistrationServer(t, `{"status":"WAITING"}`, `{"status":"SUCCESS","client_id":"cid-1","client_secret":"csec-1"}`)

	var steps []*notify.OnboardingStep
	handler := func(step *notify.OnboardingStep) error {
		steps = append(steps, step)
		return nil
	}
	if err := RunOnboarding(30, nil, handler); err != nil {
		t.Fatalf("RunOnboarding: %v", err)
	}
	// 期望状态序列：qr -> pending(WAITING) -> success
	if len(steps) < 3 {
		t.Fatalf("expected at least 3 steps, got %d: %+v", len(steps), steps)
	}
	if steps[0].State != "qr" {
		t.Fatalf("first state = %q, want qr", steps[0].State)
	}
	if steps[0].QrURL == "" {
		t.Fatalf("qr step missing QrURL")
	}
	if len(steps[0].QrPNG) == 0 {
		t.Fatalf("qr step missing QrPNG")
	}
	// 最后一步应是 success
	last := steps[len(steps)-1]
	if last.State != "success" {
		t.Fatalf("last state = %q, want success", last.State)
	}
	if last.Result == nil {
		t.Fatalf("success step missing Result")
	}
	if last.Result.AppID != "cid-1" || last.Result.AppSecret != "csec-1" {
		t.Fatalf("result = %+v, want AppID=cid-1 AppSecret=csec-1", last.Result)
	}
	if last.Result.Platform != "dingtalk" {
		t.Fatalf("platform = %q, want dingtalk", last.Result.Platform)
	}
	if last.Result.OwnerID != "" {
		t.Fatal("expected no owner when user_id is absent")
	}
}

func TestDriverOnboardingScannedThenSuccess(t *testing.T) {
	mockRegistrationServer(t,
		`{"status":"SCANNED"}`,
		`{"status":"PUBLISHING"}`,
		`{"status":"SUCCESS","client_id":"cid-1","client_secret":"csec-1","user_id":"staff-1"}`,
	)
	var steps []*notify.OnboardingStep
	err := (&Driver{}).Stream(context.Background(), &notify.Request{
		Platform: notify.PlatformDingTalk,
		Action:   notify.ActionOnboardingStart,
	}, func(ev notify.Event) {
		steps = append(steps, ev.Onboarding)
	})
	if err != nil {
		t.Fatal(err)
	}
	var states []string
	for _, step := range steps {
		states = append(states, step.State)
		if step.State != "success" && step.Result != nil {
			t.Fatalf("unexpected credentials in %q step", step.State)
		}
	}
	if got := strings.Join(states, ","); got != "qr,pending,pending,success" {
		t.Fatalf("states = %s, want qr,pending,pending,success", got)
	}
	if !strings.Contains(steps[1].Message, "已扫码") {
		t.Fatalf("scan progress = %q", steps[1].Message)
	}
	result := steps[3].Result
	if result == nil || result.AppID != "cid-1" || result.AppSecret != "csec-1" || result.OwnerID != "staff-1" {
		t.Fatal("missing credentials or authorizing user")
	}
}

func TestRunOnboarding_RequiresCompleteCredentials(t *testing.T) {
	mockRegistrationServer(t, `{"status":"SUCCESS","client_id":"cid-1","user_id":"staff-1"}`)
	var last *notify.OnboardingStep
	err := RunOnboarding(5, nil, func(step *notify.OnboardingStep) error {
		last = step
		return nil
	})
	if err != nil || last == nil || last.State != "error" || last.Result != nil {
		t.Fatal("incomplete credentials should fail onboarding")
	}
}

func TestRunOnboarding_PendingStopsOnCancellation(t *testing.T) {
	for _, status := range []string{"WAITING", "SCANNED", "CREATING", "SELECTING", "PUBLISHING", "APPROVING"} {
		t.Run(status, func(t *testing.T) {
			mockRegistrationServer(t, `{"status":"`+status+`"}`)
			err := RunOnboarding(5, nil, func(step *notify.OnboardingStep) error {
				if step.State == "qr" {
					return nil
				}
				if step.State != "pending" || step.Message == "" || step.Result != nil {
					t.Fatalf("unexpected %q step for %s", step.State, status)
				}
				return context.Canceled
			})
			if err != context.Canceled {
				t.Fatalf("got %v, want cancellation", err)
			}
		})
	}
}

func TestRunOnboarding_Fail(t *testing.T) {
	mockRegistrationServer(t, `{"status":"FAIL","fail_reason":"user denied"}`)

	var last notify.OnboardingStep
	handler := func(step *notify.OnboardingStep) error {
		last = *step
		return nil
	}
	_ = RunOnboarding(30, nil, handler)
	if last.State != "error" {
		t.Fatalf("state = %q, want error", last.State)
	}
	if !strings.Contains(last.Message, "user denied") {
		t.Fatalf("message = %q, want contain 'user denied'", last.Message)
	}
}

func TestRunOnboarding_Expired(t *testing.T) {
	mockRegistrationServer(t, `{"status":"EXPIRED"}`)

	var last notify.OnboardingStep
	handler := func(step *notify.OnboardingStep) error {
		last = *step
		return nil
	}
	_ = RunOnboarding(30, nil, handler)
	if last.State != "expired" {
		t.Fatalf("state = %q, want expired", last.State)
	}
}

func TestRunOnboarding_InitErrcode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":50001,"errmsg":"source invalid"}`))
	}))
	useRegistrationServer(t, srv)

	var last notify.OnboardingStep
	handler := func(step *notify.OnboardingStep) error {
		last = *step
		return nil
	}
	_ = RunOnboarding(30, nil, handler)
	if last.State != "error" {
		t.Fatalf("state = %q, want error", last.State)
	}
}

func TestDriverOnboardingCancelWhileWaiting(t *testing.T) {
	mockRegistrationServer(t, `{"status":"SCANNED"}`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := (&Driver{}).Stream(ctx, &notify.Request{Action: notify.ActionOnboardingStart}, func(ev notify.Event) {
		if ev.Onboarding.State == "pending" {
			cancel()
		}
	})
	if err != context.Canceled {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestDriverOnboardingCancelRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release := make(chan struct{})
	useRegistrationServer(t, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		<-release
	})))
	defer close(release)
	done := make(chan error, 1)
	go func() {
		done <- (&Driver{}).Stream(ctx, &notify.Request{Action: notify.ActionOnboardingStart}, nil)
	}()
	select {
	case err := <-done:
		if err != context.Canceled {
			t.Fatalf("got %v, want cancellation", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("in-flight registration request did not stop")
	}
}

func TestRegistrationErrorsOmitCredentials(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusBadRequest, http.StatusBadGateway} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"client_secret":"sensitive",`)
		}))
		err := registrationPost(context.Background(), srv.URL, registrationPollPath, nil, &registrationPollResp{})
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatalf("unexpected error: %v", err)
		}
	}
}
