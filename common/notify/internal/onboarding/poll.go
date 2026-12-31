// Package onboarding handles the waiting phase of device-code registration.
package onboarding

import (
	"context"
	"errors"
	"time"

	"github.com/yaklang/yaklang/common/notify"
)

var (
	ErrSlowDown  = errors.New("authorization server requested slower polling")
	ErrTemporary = errors.New("temporary registration request failure")
)

// Poll only retries reads of the current device code. Creating a new application
// or replacing the QR code on a transient failure can lose a completed scan.
func Poll(ctx context.Context, timeout, expiresIn, interval int, handler notify.OnboardingHandler, next func(context.Context) (*notify.OnboardingStep, error)) error {
	if expiresIn > 0 && expiresIn < timeout {
		timeout = expiresIn
	}
	pollCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	failures := 0
	for pollCtx.Err() == nil {
		step, err := next(pollCtx)
		if pollCtx.Err() != nil {
			break
		}
		switch {
		case errors.Is(err, ErrSlowDown):
			interval += 5
			failures = 0
			step = &notify.OnboardingStep{State: "pending", Message: "等待授权，已降低查询频率"}
		case errors.Is(err, ErrTemporary) && failures < 2:
			failures++
			step = &notify.OnboardingStep{State: "pending", Message: "暂时无法查询授权结果，正在重试"}
		case err != nil:
			return handler(&notify.OnboardingStep{State: "error", Message: "查询授权结果失败：" + err.Error()})
		default:
			failures = 0
		}
		if err := handler(step); err != nil || step.State != "pending" {
			return err
		}
		timer := time.NewTimer(time.Duration(interval) * time.Second)
		select {
		case <-pollCtx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return handler(&notify.OnboardingStep{State: "expired", Message: "等待授权超时，请刷新二维码重试"})
}
