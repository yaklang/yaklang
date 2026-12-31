package onboarding

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/notify"
)

func TestPollRetriesOnlyTemporaryFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		results []error
		want    string
	}{
		{"recovers", []error{ErrTemporary, nil}, "pending,success"},
		{"bounded", []error{ErrTemporary, ErrTemporary, ErrTemporary}, "pending,pending,error"},
		{"permanent", []error{errors.New("invalid response")}, "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var states []string
			err := Poll(context.Background(), 5, 10, 0, func(step *notify.OnboardingStep) error {
				states = append(states, step.State)
				return nil
			}, func(ctx context.Context) (*notify.OnboardingStep, error) {
				i := len(states)
				if i >= len(tc.results) {
					t.Fatal("unexpected extra poll")
				}
				return &notify.OnboardingStep{State: "success"}, tc.results[i]
			})
			if err != nil || strings.Join(states, ",") != tc.want {
				t.Fatalf("states=%v, err=%v", states, err)
			}
		})
	}
}

func TestPollCancellationDuringSlowDown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := Poll(ctx, 10, 10, 60, func(step *notify.OnboardingStep) error {
		if step.State != "pending" {
			t.Fatalf("unexpected state %s", step.State)
		}
		cancel()
		return nil
	}, func(context.Context) (*notify.OnboardingStep, error) {
		return nil, ErrSlowDown
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestPollExpiresDuringRequest(t *testing.T) {
	var states []string
	err := Poll(context.Background(), 10, 1, 5, func(step *notify.OnboardingStep) error {
		states = append(states, step.State)
		return nil
	}, func(ctx context.Context) (*notify.OnboardingStep, error) {
		<-ctx.Done()
		return &notify.OnboardingStep{State: "success"}, nil
	})
	if err != nil || strings.Join(states, ",") != "expired" {
		t.Fatalf("states=%v, err=%v", states, err)
	}
}
