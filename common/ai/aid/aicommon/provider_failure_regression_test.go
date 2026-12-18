package aicommon

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
)

func TestProviderFailureQuotaStopsImmediatelyWithoutRetrying(t *testing.T) {
	const realDailyTokenBody = `{"error":{"bucket":"global","limit_kind":"daily_token_quota","limit_kind_zh":"日限额已满","message":"今日额度已用光，请明天再试，或等待管理员补充额度。","model":"memfit-qwen3.8-flash-free","next_release_at":"2026-12-18T08:00:00+08:00","next_release_time":"08:00","quota_state":"daily_quota_exhausted","schedule_enabled":true,"timezone":"Asia/Shanghai","type":"daily_token_limit_exceeded"},"type":"error"}`
	cases := []struct {
		name        string
		header      string
		body        string
		wantMessage string
	}{
		{
			name:        "no_retry_after_free_models_per_day",
			header:      "HTTP/1.1 429 Too Many Requests\r\n\r\n",
			body:        `{"error":{"message":"Rate limit exceeded: free-models-per-day"}}`,
			wantMessage: "free-models-per-day",
		},
		{
			name:        "no_retry_after_insufficient_quota",
			header:      "HTTP/1.1 429 Too Many Requests\r\n\r\n",
			body:        `{"error":{"message":"You exceeded your current quota, please check your plan and billing details.","type":"insufficient_quota","code":"insufficient_quota"}}`,
			wantMessage: "exceeded your current quota",
		},
		{
			name:        "short_retry_after_but_explicit_insufficient_quota",
			header:      "HTTP/1.1 429 Too Many Requests\r\nRetry-After: 5\r\n\r\n",
			body:        `{"error":{"message":"You exceeded your current quota, please check your plan and billing details.","type":"insufficient_quota","code":"insufficient_quota"}}`,
			wantMessage: "exceeded your current quota",
		},
		{
			name:        "real_aibalance_daily_token_retry_after_35680",
			header:      "HTTP/1.1 429 Too Many Requests\r\nX-AIBalance-Limit-Kind: daily_token\r\nRetry-After: 35680\r\n\r\n",
			body:        realDailyTokenBody,
			wantMessage: "今日额度已用光",
		},
		{
			name:        "real_aibalance_daily_token_retry_after_1800_before_release",
			header:      "HTTP/1.1 429 Too Many Requests\r\nX-AIBalance-Limit-Kind: daily_token\r\nRetry-After: 1800\r\n\r\n",
			body:        realDailyTokenBody,
			wantMessage: "今日额度已用光",
		},
		{
			name:        "real_aibalance_daily_token_without_retry_after",
			header:      "HTTP/1.1 429 Too Many Requests\r\nX-AIBalance-Limit-Kind: daily_token\r\n\r\n",
			body:        realDailyTokenBody,
			wantMessage: "今日额度已用光",
		},
		{
			name:        "no_retry_after_soft_quota_message",
			header:      "HTTP/1.1 429 Too Many Requests\r\n\r\n",
			body:        `{"error":{"message":"Quota exceeded, please upgrade your plan"}}`,
			wantMessage: "Quota exceeded",
		},
	}

	for _, tcCase := range cases {
		for _, detached := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/detached=%v", tcCase.name, detached), func(t *testing.T) {
				cfg := NewTestConfig(context.Background())
				cfg.AiAutoRetry = 5
				var waits []time.Duration
				cfg.aiRetryWaitFunc = func(_ context.Context, delay time.Duration) error {
					waits = append(waits, delay)
					return nil
				}

				var mu sync.Mutex
				var notifyEvents []*schema.AiOutputEvent
				cfg.Emitter = NewEmitter("quota-no-retry", func(e *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
					if e != nil && e.Type == schema.EVENT_TYPE_NOTIFY {
						mu.Lock()
						notifyEvents = append(notifyEvents, e)
						mu.Unlock()
					}
					return e, nil
				})

				calls := 0
				callback := cfg.wrapper(func(AICallerConfigIf, *AIRequest) (*AIResponse, error) {
					calls++
					rsp := NewUnboundAIResponse()
					rsp.SetRawHTTPResponseData([]byte(tcCase.header), []byte(tcCase.body))
					return rsp, nil
				}, consts.TierIntelligent)
				tc := newTransactionTestConfig(context.Background())
				tc.retryMax = 3
				tc.retryWait = cfg.aiRetryWaitFunc
				err := CallAITransaction(tc, "quota", func(req *AIRequest) (*AIResponse, error) {
					req.SetDetachCheckpoint(detached)
					return callback(cfg, req)
				}, func(*AIResponse) error { t.Fatal("quota must not reach model parser"); return nil })
				require.ErrorContains(t, err, tcCase.wantMessage)
				require.True(t, IsAIHTTPStatusCodeError(err, http.StatusTooManyRequests), "must preserve typed 429 error, got: %v", err)
				require.NotContains(t, err.Error(), "%!w")
				require.Equal(t, 1, calls, "non-retryable 429 quota exhaustion must not retry in wrapper or transaction")
				require.Empty(t, waits, "non-retryable 429 quota exhaustion must not wait")
				mu.Lock()
				require.Len(t, notifyEvents, 1, "quota_exceeded notify must be emitted once, not repeated per retry")
				require.Equal(t, notify429TypeQuotaExceeded, notifyEvents[0].NodeId)
				mu.Unlock()
			})
		}
	}
}

func TestProviderFailureTransient429WithoutRetryAfterRecovers(t *testing.T) {
	for _, detached := range []bool{true, false} {
		t.Run(fmt.Sprint(detached), func(t *testing.T) {
			cfg := NewTestConfig(context.Background())
			cfg.AiAutoRetry = 1
			var waits []time.Duration
			cfg.aiRetryWaitFunc = func(_ context.Context, delay time.Duration) error {
				waits = append(waits, delay)
				return nil
			}
			var mu sync.Mutex
			var notifyEvents []*schema.AiOutputEvent
			cfg.Emitter = NewEmitter("transient-429-no-retry-after", func(e *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
				if e != nil && e.Type == schema.EVENT_TYPE_NOTIFY {
					mu.Lock()
					notifyEvents = append(notifyEvents, e)
					mu.Unlock()
				}
				return e, nil
			})

			calls := 0
			callback := cfg.wrapper(func(AICallerConfigIf, *AIRequest) (*AIResponse, error) {
				calls++
				rsp := NewUnboundAIResponse()
				if calls <= 2 {
					rsp.SetRawHTTPResponseData(
						[]byte("HTTP/1.1 429 Too Many Requests\r\n\r\n"),
						[]byte(`{"error":{"message":"Too many requests, please slow down"}}`),
					)
					return rsp, nil
				}
				rsp.SetRawHTTPResponseData([]byte("HTTP/1.1 200 OK\r\n\r\n"), []byte(`ok`))
				rsp.Close()
				return rsp, nil
			}, consts.TierIntelligent)

			tc := newTransactionTestConfig(context.Background())
			tc.retryMax = 3
			tc.retryWait = cfg.aiRetryWaitFunc
			parsed := false
			err := CallAITransaction(tc, "transient-429", func(req *AIRequest) (*AIResponse, error) {
				req.SetDetachCheckpoint(detached)
				return callback(cfg, req)
			}, func(*AIResponse) error {
				parsed = true
				return nil
			})
			require.NoError(t, err)
			require.True(t, parsed)
			require.Equal(t, 3, calls, "transient 429 without Retry-After must be allowed to retry and recover")
			require.Len(t, waits, 2)
			for _, w := range waits {
				require.GreaterOrEqual(t, w, 5*time.Second)
				require.LessOrEqual(t, w, 15*time.Second)
			}
			mu.Lock()
			require.Len(t, notifyEvents, 2)
			for _, ev := range notifyEvents {
				require.Equal(t, notify429TypeRateLimited, ev.NodeId, "must not misclassify transient 429 as quota_exceeded")
			}
			mu.Unlock()
		})
	}
}

func TestProviderFailurePersistent429RespectsRetryAndWaitBudgetWithoutLayerAmplification(t *testing.T) {
	for _, detached := range []bool{true, false} {
		t.Run(fmt.Sprint(detached), func(t *testing.T) {
			cfg := NewTestConfig(context.Background())
			cfg.AiAutoRetry = 5
			var waits []time.Duration
			cfg.aiRetryWaitFunc = func(_ context.Context, delay time.Duration) error {
				waits = append(waits, delay)
				return nil
			}
			calls := 0
			callback := cfg.wrapper(func(AICallerConfigIf, *AIRequest) (*AIResponse, error) {
				calls++
				rsp := NewUnboundAIResponse()
				rsp.SetRawHTTPResponseData(
					[]byte("HTTP/1.1 429 Too Many Requests\r\n\r\n"),
					[]byte(`{"error":{"message":"Too many requests"}}`),
				)
				return rsp, nil
			}, consts.TierIntelligent)
			tc := newTransactionTestConfig(context.Background())
			tc.retryMax = 5
			tc.retryWait = cfg.aiRetryWaitFunc
			err := CallAITransaction(tc, "persistent-429", func(req *AIRequest) (*AIResponse, error) {
				req.SetDetachCheckpoint(detached)
				return callback(cfg, req)
			}, func(*AIResponse) error { t.Fatal("persistent 429 must not reach model parser"); return nil })
			require.Error(t, err)
			require.True(t, IsAIHTTPStatusCodeError(err, http.StatusTooManyRequests), "must preserve typed 429 error, got: %v", err)
			require.Equal(t, defaultMax429AmbiguousRetries+1, calls, "must stop at wrapper 429 retry budget without transaction amplification")
			require.Len(t, waits, defaultMax429AmbiguousRetries, "must not wait on final exhausted attempt")
			var totalWait time.Duration
			for _, w := range waits {
				totalWait += w
			}
			require.LessOrEqual(t, totalWait, defaultMax429AmbiguousTotalWait)
		})
	}
}

func TestProviderFailureRetryable429StillRetriesInWrapper(t *testing.T) {
	for _, detached := range []bool{true, false} {
		t.Run(fmt.Sprint(detached), func(t *testing.T) {
			cfg := NewTestConfig(context.Background())
			cfg.AiAutoRetry = 1
			cfg.aiRetryWaitFunc = func(context.Context, time.Duration) error { return nil }
			calls := 0
			callback := cfg.wrapper(func(AICallerConfigIf, *AIRequest) (*AIResponse, error) {
				calls++
				rsp := NewUnboundAIResponse()
				if calls <= 3 {
					rsp.SetRawHTTPResponseData(
						[]byte("HTTP/1.1 429 Too Many Requests\r\nRetry-After: 5\r\n\r\n"),
						[]byte(`{"error":{"message":"too many requests"}}`),
					)
					return rsp, nil
				}
				rsp.SetRawHTTPResponseData([]byte("HTTP/1.1 200 OK\r\n\r\n"), []byte(`ok`))
				rsp.Close()
				return rsp, nil
			}, consts.TierIntelligent)
			req := NewAIRequest("rate-limited")
			req.SetDetachCheckpoint(detached)
			rsp, err := callback(cfg, req)
			require.NoError(t, err)
			require.NotNil(t, rsp)
			require.Equal(t, 4, calls, "retryable 429 must retry without consuming AiAutoRetry")
		})
	}
}

func TestProviderFailureIndependentRetryBudgets(t *testing.T) {
	cfg := NewTestConfig(context.Background())
	cfg.AiAutoRetry = 3
	cfg.aiRetryWaitFunc = func(context.Context, time.Duration) error { return nil }
	calls := 0
	callback := cfg.wrapper(func(AICallerConfigIf, *AIRequest) (*AIResponse, error) { calls++; return nil, io.ErrUnexpectedEOF }, consts.TierIntelligent)
	tc := newTransactionTestConfig(context.Background())
	tc.retryMax = 5
	tc.retryWait = cfg.aiRetryWaitFunc
	err := CallAITransaction(tc, "stream", func(req *AIRequest) (*AIResponse, error) { req.SetDetachCheckpoint(true); return callback(cfg, req) }, func(*AIResponse) error { return nil })
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.Equal(t, 15, calls)
}

func TestProviderFailureAsyncStreamRetryBound(t *testing.T) {
	for _, recover := range []bool{true, false} {
		t.Run(fmt.Sprint(recover), func(t *testing.T) {
			cfg := newTransactionTestConfig(context.Background())
			cfg.retryMax = 3
			cfg.retryWait = func(context.Context, time.Duration) error { return nil }
			calls := 0
			err := CallAITransaction(cfg, "stream", func(*AIRequest) (*AIResponse, error) {
				calls++
				rsp := NewAIResponse(nil)
				if !recover || calls == 1 {
					rsp.SetError(io.ErrUnexpectedEOF)
				}
				rsp.Close()
				return rsp, nil
			}, func(rsp *AIResponse) error {
				if rsp.GetError() != nil {
					return fmt.Errorf("missing action")
				}
				return nil
			})
			if recover {
				require.NoError(t, err)
				require.Equal(t, 2, calls)
			} else {
				require.ErrorIs(t, err, io.ErrUnexpectedEOF)
				require.Equal(t, 3, calls)
			}
		})
	}
}

func TestProviderFailureQuotaWithoutRequestWrapper(t *testing.T) {
	cfg := newTransactionTestConfig(context.Background())
	cfg.retryMax = 5
	cfg.retryWait = func(context.Context, time.Duration) error { return nil }
	calls := 0
	err := CallAITransaction(cfg, "quota", func(*AIRequest) (*AIResponse, error) {
		calls++
		rsp := NewAIResponse(nil)
		rsp.SetRawHTTPResponseData([]byte("HTTP/1.1 429 Too Many Requests\r\n\r\n"), []byte(`{"error":{"message":"free-models-per-day"}}`))
		rsp.Close()
		return rsp, nil
	}, func(*AIResponse) error { t.Fatal("quota is not model output"); return nil })
	require.ErrorContains(t, err, "free-models-per-day")
	require.Equal(t, 1, calls, "non-retryable 429 quota exhaustion must not retry in transaction")
}

func TestProviderFailure429PreservesTransportCause(t *testing.T) {
	for _, mode := range []string{"direct", "detached", "checkpoint"} {
		for _, responseError := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/responseError=%v", mode, responseError), func(t *testing.T) {
				cfg := NewTestConfig(context.Background())
				cfg.AiAutoRetry = 1
				cfg.aiRetryWaitFunc = func(context.Context, time.Duration) error { return nil }
				cb := AICallbackType(func(AICallerConfigIf, *AIRequest) (*AIResponse, error) {
					rsp := NewAIResponse(nil)
					rsp.SetRawHTTPResponseData([]byte("HTTP/1.1 429 Too Many Requests\r\n\r\n"), []byte(`{"error":{"message":"daily quota"}}`))
					if responseError {
						rsp.SetError(io.ErrUnexpectedEOF)
					}
					rsp.Close()
					if responseError {
						return rsp, nil
					}
					return rsp, io.ErrUnexpectedEOF
				})
				if mode != "direct" {
					cb = cfg.wrapper(cb, consts.TierIntelligent)
				}
				tc := newTransactionTestConfig(context.Background())
				tc.retryMax = 1
				err := CallAITransaction(tc, "quota", func(req *AIRequest) (*AIResponse, error) {
					req.SetDetachCheckpoint(mode == "detached")
					return cb(cfg, req)
				}, func(*AIResponse) error { t.Fatal("must not parse quota"); return nil })
				require.ErrorIs(t, err, io.ErrUnexpectedEOF)
			})
		}
	}
}

func TestProviderFailureHeaderOnly429Returns(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tc := newTransactionTestConfig(ctx)
	tc.retryMax = 1
	done := make(chan error, 1)
	go func() {
		done <- CallAITransaction(tc, "header-only", func(*AIRequest) (*AIResponse, error) {
			rsp := NewAIResponse(nil)
			rsp.SetRawHTTPResponseHeader([]byte("HTTP/1.1 429 Too Many Requests\r\n\r\n"))
			rsp.Close()
			return rsp, io.ErrUnexpectedEOF
		}, func(*AIResponse) error { return nil })
	}()
	select {
	case err := <-done:
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	case <-time.After(time.Second):
		cancel()
		<-done
		t.Fatal("completed callback without body blocked transaction")
	}
}
