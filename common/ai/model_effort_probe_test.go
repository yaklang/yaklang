package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func probeHTTPHeader(statusCode int) []byte {
	return []byte(fmt.Sprintf("HTTP/1.1 %d %s\r\n\r\n", statusCode, http.StatusText(statusCode)))
}

func testInternalModel() *ypb.AIModelConfig {
	high := "high"
	return &ypb.AIModelConfig{
		ModelName: "internal-qwen-32b",
		Provider: &ypb.ThirdPartyApplicationConfig{
			Type:            "openai",
			APIKey:          "internal-key",
			BaseURL:         "http://10.0.0.9:8000/v1",
			ReasoningEffort: &high,
		},
	}
}

func TestProbeModelReasoningEfforts_NoneUnsupportedLowToHighSupported(t *testing.T) {
	var seen []string
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		seen = append(seen, cfg.ThinkingLevel)
		switch cfg.ThinkingLevel {
		case "low", "medium", "high":
			if cfg.RawHTTPResponseHeaderCallback != nil {
				cfg.RawHTTPResponseHeaderCallback(probeHTTPHeader(200))
			}
			if cfg.StreamHandler != nil {
				cfg.StreamHandler(strings.NewReader("hi"))
			}
			return "hi", nil
		default:
			body := fmt.Sprintf(`{"error":{"message":"Invalid value: '%s'. Supported values are: 'low', 'medium', 'high'"}}`, cfg.ThinkingLevel)
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(400), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
		}
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat)
	require.True(t, res.Probed)
	require.False(t, res.Transient)
	assert.Equal(t, []string{"low", "medium", "high"}, res.SupportedEfforts)
	assert.Equal(t, []string{"none", "low", "medium", "high", "xhigh", "max"}, seen)
	assert.Contains(t, res.EffortErrors["none"], "Invalid value")
}

func TestProbeModelReasoningEfforts_StreamEarlyCancelSavesTokens(t *testing.T) {
	canceledAfterFirstChunk := false
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		if cfg.RawHTTPResponseHeaderCallback != nil {
			cfg.RawHTTPResponseHeaderCallback(probeHTTPHeader(200))
		}
		handler := cfg.ReasonStreamHandler
		payload := []byte("thinking")
		if cfg.ThinkingLevel == "none" {
			handler = cfg.StreamHandler
			payload = []byte("ok")
		}
		if handler != nil {
			pr, pw := io.Pipe()
			done := make(chan struct{})
			go func() {
				defer close(done)
				handler(pr)
			}()
			_, _ = pw.Write(payload)
			// Wait for early cancel triggered by first accepted chunk.
			<-cfg.Context.Done()
			canceledAfterFirstChunk = true
			_ = pw.Close()
			<-done
			return "", cfg.Context.Err()
		}
		return "hi", nil
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat)
	require.True(t, res.Probed)
	require.True(t, canceledAfterFirstChunk, "prober must cancel stream immediately after first accepted token")
	assert.Equal(t, aispec.CanonicalReasoningEfforts, res.SupportedEfforts)
}

func TestProbeModelReasoningEfforts_UnknownParamPrunesFastAfterBaseline(t *testing.T) {
	var seen []string
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		seen = append(seen, cfg.ThinkingLevel)
		if cfg.ThinkingLevel == "" {
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(200), []byte(`{"choices":[{"message":{"content":"hi"}}]}`), nil)
			}
			return "hi", nil
		}
		body := `{"error":{"message":"Unknown parameter: 'reasoning_effort'"}}`
		if cfg.RawHTTPRequestResponseCallback != nil {
			cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(400), []byte(body), nil)
		}
		return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat)
	require.True(t, res.Probed)
	require.False(t, res.Transient)
	assert.Empty(t, res.SupportedEfforts)
	assert.Equal(t, []string{"none", ""}, seen, "must prune after none + baseline without probing low..max")
}

func TestProbeModelReasoningEfforts_OpaqueChineseErrorWithWorkingBaseline(t *testing.T) {
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		if cfg.ThinkingLevel == "" || cfg.ThinkingLevel == "low" {
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(200), []byte(`{"choices":[{"message":{"content":"ok"}}]}`), nil)
			}
			return "ok", nil
		}
		body := `{"code":400,"msg":"参数非法"}`
		if cfg.RawHTTPRequestResponseCallback != nil {
			cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(400), []byte(body), nil)
		}
		return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat)
	require.True(t, res.Probed)
	assert.Equal(t, []string{"low"}, res.SupportedEfforts)
}

func TestProbeModelReasoningEfforts_BrokenModelDoesNotMarkProbed(t *testing.T) {
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		body := `{"error":{"message":"model 'internal-qwen-32b' does not exist"}}`
		cfg := aispec.NewDefaultAIConfig(opts...)
		if cfg.RawHTTPRequestResponseCallback != nil {
			cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(400), []byte(body), nil)
		}
		return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat)
	assert.False(t, res.Probed, "broken model must not be marked probed")
	assert.True(t, res.Transient)
	assert.Empty(t, res.SupportedEfforts)
}

func TestProbeModelReasoningEfforts_NetworkFailureDoesNotMarkProbed(t *testing.T) {
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		return "", errors.New("dial tcp 10.0.0.9:8000: connection refused")
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat)
	assert.False(t, res.Probed)
	assert.True(t, res.Transient)
}

func TestProbeModelReasoningEfforts_Wrapped200ErrorJSONRejected(t *testing.T) {
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		if cfg.ThinkingLevel == "low" {
			if cfg.RawHTTPResponseHeaderCallback != nil {
				cfg.RawHTTPResponseHeaderCallback(probeHTTPHeader(200))
			}
			if cfg.StreamHandler != nil {
				cfg.StreamHandler(strings.NewReader("ok"))
			}
			return "ok", nil
		}
		errJSON := `{"error":{"message":"unsupported effort level"}}`
		if cfg.RawHTTPResponseHeaderCallback != nil {
			cfg.RawHTTPResponseHeaderCallback(probeHTTPHeader(200))
		}
		if cfg.StreamHandler != nil {
			cfg.StreamHandler(strings.NewReader(errJSON))
		}
		return errJSON, nil
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat)
	require.True(t, res.Probed)
	assert.Equal(t, []string{"low"}, res.SupportedEfforts)
}

func TestProbeModelReasoningEfforts_PreRejectedNoneAndHighPrunesUpperTail(t *testing.T) {
	var seen []string
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		seen = append(seen, cfg.ThinkingLevel)
		switch cfg.ThinkingLevel {
		case "low", "medium":
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(200), []byte(`{"choices":[{"message":{"content":"ok"}}]}`), nil)
			}
			return "ok", nil
		default:
			body := fmt.Sprintf(`{"error":{"message":"%s is not supported"}}`, cfg.ThinkingLevel)
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(400), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
		}
	}

	res := ProbeModelReasoningEffortsWithChat(
		context.Background(),
		testInternalModel(),
		chat,
		WithPreRejectedEffort("none", aispec.ThinkingErrUnsupportedValue, "none already rejected on Attempt 1"),
	)
	require.True(t, res.Probed)
	assert.Equal(t, []string{"low", "medium"}, res.SupportedEfforts)
	assert.Equal(t, []string{"low", "medium", "high"}, seen, "pre-rejected 'none' must be skipped and failed 'high' must prune 'xhigh'/'max'")
	assert.Equal(t, "none already rejected on Attempt 1", res.EffortErrors["none"])
	assert.Contains(t, res.AbortError, "high is not supported")
	assert.NotContains(t, res.EffortErrors, "xhigh")
	assert.NotContains(t, res.EffortErrors, "max")
}

func TestProbeModelReasoningEfforts_TransientAbortRecordsActualAbortError(t *testing.T) {
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		switch cfg.ThinkingLevel {
		case "none":
			body := `{"error":{"message":"none is not supported"}}`
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(400), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
		case "low":
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(200), []byte(`{"choices":[{"message":{"content":"ok"}}]}`), nil)
			}
			return "ok", nil
		default:
			body := `{"error":{"message":"rate limit exceeded"}}`
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(429), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 429: %s", body)
		}
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat)
	assert.False(t, res.Probed)
	assert.True(t, res.Transient)
	assert.Contains(t, res.AbortError, "rate limit exceeded")
}

func TestProbeModelReasoningEfforts_SilentIgnoreNoneEmittingReasoningRejected(t *testing.T) {
	var seen []string
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		seen = append(seen, cfg.ThinkingLevel)
		if cfg.RawHTTPResponseHeaderCallback != nil {
			cfg.RawHTTPResponseHeaderCallback(probeHTTPHeader(200))
		}
		// Simulate kimi-k2.7-code: HTTP 200 on effort="none", but still streams reasoning_content!
		if cfg.ReasonStreamHandler != nil {
			cfg.ReasonStreamHandler(strings.NewReader("The user said hi..."))
		}
		if cfg.StreamHandler != nil {
			cfg.StreamHandler(strings.NewReader("Hello!"))
		}
		return "Hello!", nil
	}

	kimiModel := &ypb.AIModelConfig{
		ModelName: "kimi-k2.7-code",
		Provider: &ypb.ThirdPartyApplicationConfig{
			Type:    "aibalance",
			APIKey:  "k",
			BaseURL: "https://aibalance.yaklang.com/v1",
		},
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), kimiModel, chat)
	require.True(t, res.Probed)
	assert.Equal(t, []string{"low", "medium", "high", "xhigh", "max"}, res.SupportedEfforts,
		"model emitting reasoning_content when effort=none must NOT report none as supported")
	assert.Contains(t, res.EffortErrors["none"], "reasoning tokens")
	assert.Equal(t, []string{"none", "low"}, seen,
		"identical wire thinking payloads for low/medium/high/xhigh/max must be deduplicated to 2 calls")
}

func TestProbeModelReasoningEfforts_SilentIgnoreNoneInlineThinkTagRejected(t *testing.T) {
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		if cfg.RawHTTPResponseHeaderCallback != nil {
			cfg.RawHTTPResponseHeaderCallback(probeHTTPHeader(200))
		}
		if cfg.StreamHandler != nil {
			cfg.StreamHandler(strings.NewReader("<think>internal reasoning</think>hi"))
		}
		return "<think>internal reasoning</think>hi", nil
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat)
	require.True(t, res.Probed)
	assert.NotContains(t, res.SupportedEfforts, "none")
	assert.Equal(t, []string{"low", "medium", "high", "xhigh", "max"}, res.SupportedEfforts)
}

func TestProbeModelReasoningEfforts_ParallelStagesThreadSafe(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		mu.Lock()
		seen = append(seen, cfg.ThinkingLevel)
		mu.Unlock()
		if cfg.ThinkingLevel == "max" {
			body := `{"error":{"message":"max not supported"}}`
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(400), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
		}
		if cfg.RawHTTPResponseHeaderCallback != nil {
			cfg.RawHTTPResponseHeaderCallback(probeHTTPHeader(200))
		}
		if cfg.StreamHandler != nil {
			cfg.StreamHandler(strings.NewReader("ok"))
		}
		return "ok", nil
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat, WithParallelStages())
	require.True(t, res.Probed)
	assert.Equal(t, []string{"none", "low", "medium", "high", "xhigh"}, res.SupportedEfforts)
	assert.Len(t, seen, 6)
}

func TestProbeModelReasoningEfforts_ParallelWaveDedupCancelAndBaseline(t *testing.T) {
	t.Run("deduplicates identical wire payloads into 2 parallel calls", func(t *testing.T) {
		var mu sync.Mutex
		var seen []string
		chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
			cfg := aispec.NewDefaultAIConfig(opts...)
			mu.Lock()
			seen = append(seen, cfg.ThinkingLevel)
			mu.Unlock()
			if cfg.RawHTTPResponseHeaderCallback != nil {
				cfg.RawHTTPResponseHeaderCallback(probeHTTPHeader(200))
			}
			if cfg.ThinkingLevel == "none" && cfg.ReasonStreamHandler != nil {
				cfg.ReasonStreamHandler(strings.NewReader("still reasoning"))
			}
			if cfg.StreamHandler != nil {
				cfg.StreamHandler(strings.NewReader("ok"))
			}
			return "ok", nil
		}
		kimiModel := &ypb.AIModelConfig{
			ModelName: "kimi-k2.7-code",
			Provider: &ypb.ThirdPartyApplicationConfig{
				Type:    "aibalance",
				APIKey:  "k",
				BaseURL: "https://aibalance.yaklang.com/v1",
			},
		}
		res := ProbeModelReasoningEffortsWithChat(context.Background(), kimiModel, chat, WithParallelStages())
		require.True(t, res.Probed)
		assert.Equal(t, []string{"low", "medium", "high", "xhigh", "max"}, res.SupportedEfforts)
		assert.ElementsMatch(t, []string{"none", "low"}, seen)
	})

	t.Run("cancels peer goroutines immediately on non-rate-limit transient error", func(t *testing.T) {
		chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
			cfg := aispec.NewDefaultAIConfig(opts...)
			if cfg.ThinkingLevel == "low" {
				body := `{"error":{"message":"upstream bad gateway"}}`
				if cfg.RawHTTPRequestResponseCallback != nil {
					cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(502), []byte(body), nil)
				}
				return "", fmt.Errorf("AI provider returned HTTP 502: %s", body)
			}
			<-cfg.Context.Done()
			return "", cfg.Context.Err()
		}
		res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat, WithParallelStages())
		assert.False(t, res.Probed)
		assert.True(t, res.Transient)
		assert.Contains(t, res.AbortError, "upstream bad gateway")
	})

	t.Run("verifies baseline when all efforts reject in parallel wave", func(t *testing.T) {
		var mu sync.Mutex
		var baselineCalled bool
		chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
			cfg := aispec.NewDefaultAIConfig(opts...)
			if cfg.ThinkingLevel == "" {
				mu.Lock()
				baselineCalled = true
				mu.Unlock()
				if cfg.RawHTTPResponseHeaderCallback != nil {
					cfg.RawHTTPResponseHeaderCallback(probeHTTPHeader(200))
				}
				if cfg.StreamHandler != nil {
					cfg.StreamHandler(strings.NewReader("ok"))
				}
				return "ok", nil
			}
			body := `{"error":{"message":"unrecognized request argument supplied: reasoning_effort"}}`
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, probeHTTPHeader(400), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
		}
		res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat, WithParallelStages())
		require.True(t, res.Probed)
		assert.Empty(t, res.SupportedEfforts)
		assert.True(t, baselineCalled)
	})
}

func TestProbeModelReasoningEfforts_RateLimitedParallelFallsBackToSerial(t *testing.T) {
	oldWait := effortProbeRetryWait
	t.Cleanup(func() { effortProbeRetryWait = oldWait })
	var waitMu sync.Mutex
	var waitedDelay time.Duration
	var waitCalls int
	effortProbeRetryWait = func(ctx context.Context, delay time.Duration) error {
		waitMu.Lock()
		waitCalls++
		waitedDelay = delay
		waitMu.Unlock()
		return ctx.Err()
	}

	var inFlight, maxInFlight atomic.Int32
	var sawConcurrent429 atomic.Bool
	peerSeen := make(chan struct{})
	var peerOnce sync.Once
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		current := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			prev := maxInFlight.Load()
			if current <= prev || maxInFlight.CompareAndSwap(prev, current) {
				break
			}
		}
		if current > 1 {
			sawConcurrent429.Store(true)
			peerOnce.Do(func() { close(peerSeen) })
			body := `{"error":{"message":"too many concurrent requests"}}`
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, []byte("HTTP/1.1 429 Too Many Requests\r\nRetry-After: 0\r\n\r\n"), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 429: %s", body)
		}
		select {
		case <-peerSeen:
		case <-time.After(250 * time.Millisecond):
		}
		if cfg.Context != nil && cfg.Context.Err() != nil {
			return "", cfg.Context.Err()
		}
		if cfg.RawHTTPResponseHeaderCallback != nil {
			cfg.RawHTTPResponseHeaderCallback(probeHTTPHeader(200))
		}
		if cfg.StreamHandler != nil {
			cfg.StreamHandler(strings.NewReader("ok"))
		}
		return "ok", nil
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat, WithParallelStages())
	require.True(t, res.Probed, "single-concurrency gateway must still build a capability record")
	assert.Equal(t, aispec.CanonicalReasoningEfforts, res.SupportedEfforts)
	assert.True(t, sawConcurrent429.Load(), "test gateway must observe the initial parallel wave")
	assert.GreaterOrEqual(t, maxInFlight.Load(), int32(2))

	waitMu.Lock()
	assert.Equal(t, 1, waitCalls, "rate-limit fallback must wait once before serial retry")
	assert.GreaterOrEqual(t, waitedDelay, 2*time.Second, "fallback must reuse the standard retry backoff floor")
	waitMu.Unlock()
}

func TestProbeModelReasoningEfforts_Persistent429AbortsWithoutPollutingResult(t *testing.T) {
	oldWait := effortProbeRetryWait
	t.Cleanup(func() { effortProbeRetryWait = oldWait })
	var waitCalls atomic.Int32
	effortProbeRetryWait = func(ctx context.Context, delay time.Duration) error {
		waitCalls.Add(1)
		return ctx.Err()
	}

	var calls atomic.Int32
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		calls.Add(1)
		cfg := aispec.NewDefaultAIConfig(opts...)
		body := `{"error":{"message":"rate limit exceeded persistently"}}`
		if cfg.RawHTTPRequestResponseCallback != nil {
			cfg.RawHTTPRequestResponseCallback(nil, []byte("HTTP/1.1 429 Too Many Requests\r\nRetry-After: 0\r\n\r\n"), []byte(body), nil)
		}
		return "", fmt.Errorf("AI provider returned HTTP 429: %s", body)
	}

	res := ProbeModelReasoningEffortsWithChat(context.Background(), testInternalModel(), chat, WithParallelStages())
	assert.False(t, res.Probed)
	assert.True(t, res.Transient)
	assert.Empty(t, res.SupportedEfforts, "429 must never be recorded as a supported effort")
	assert.Contains(t, res.AbortError, "rate limit exceeded")
	assert.Equal(t, int32(1), waitCalls.Load(), "fallback must run at most one serial retry")
	assert.LessOrEqual(t, calls.Load(), int32(len(aispec.CanonicalReasoningEfforts)+1),
		"parallel wave followed by one serial attempt must stay tightly bounded")
	assert.GreaterOrEqual(t, calls.Load(), int32(2))
}

func TestProbeModelReasoningEfforts_RetryAfterBeyondBudgetDoesNotWait(t *testing.T) {
	oldWait := effortProbeRetryWait
	t.Cleanup(func() { effortProbeRetryWait = oldWait })
	var waitCalls atomic.Int32
	effortProbeRetryWait = func(ctx context.Context, delay time.Duration) error {
		waitCalls.Add(1)
		return ctx.Err()
	}

	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		body := `{"error":{"message":"rate limit exceeded"}}`
		if cfg.RawHTTPRequestResponseCallback != nil {
			cfg.RawHTTPRequestResponseCallback(nil, []byte("HTTP/1.1 429 Too Many Requests\r\nRetry-After: 120\r\n\r\n"), []byte(body), nil)
		}
		return "", fmt.Errorf("AI provider returned HTTP 429: %s", body)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	res := ProbeModelReasoningEffortsWithChat(ctx, testInternalModel(), chat, WithParallelStages())
	assert.False(t, res.Probed)
	assert.True(t, res.Transient)
	assert.Zero(t, waitCalls.Load(), "Retry-After beyond remaining context budget must abort immediately")
	assert.Less(t, time.Since(start), time.Second)
}
