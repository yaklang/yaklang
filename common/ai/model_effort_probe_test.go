package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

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
		if cfg.ReasonStreamHandler != nil {
			pr, pw := io.Pipe()
			done := make(chan struct{})
			go func() {
				defer close(done)
				cfg.ReasonStreamHandler(pr)
			}()
			_, _ = pw.Write([]byte("thinking"))
			// Wait for early cancel triggered by first reasoning chunk.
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
