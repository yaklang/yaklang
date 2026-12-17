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
	cases := []struct {
		name   string
		header string
		body   string
	}{
		{
			name:   "no_retry_after",
			header: "HTTP/1.1 429 Too Many Requests\r\n\r\n",
			body:   `{"error":{"message":"Rate limit exceeded: free-models-per-day"}}`,
		},
		{
			name:   "large_retry_after_daily_quota",
			header: "HTTP/1.1 429 Too Many Requests\r\nRetry-After: 3600\r\n\r\n",
			body:   `{"error":{"message":"Rate limit exceeded: free-models-per-day","limit_kind":"daily_token_quota"}}`,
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
				require.ErrorContains(t, err, "free-models-per-day")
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
