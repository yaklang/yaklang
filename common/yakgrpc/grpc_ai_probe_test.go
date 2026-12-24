package yakgrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func makeHTTPResponseHeader(statusCode int) []byte {
	return []byte(fmt.Sprintf("HTTP/1.1 %d %s\r\n\r\n", statusCode, http.StatusText(statusCode)))
}

func TestIsLikelyErrorResponse(t *testing.T) {
	tests := []struct {
		name   string
		result string
		want   bool
	}{
		{"empty", "", true},
		{"normal text", "Hello, how can I help?", false},
		{"normal JSON", `{"choices":[{"message":{"content":"hi"}}]}`, false},
		{"error JSON", `{"error":{"message":"unsupported effort level"}}`, true},
		{"error JSON with type", `{"error":{"message":"invalid","type":"invalid_request_error"}}`, true},
		{"error without message key", `{"error":"bad request"}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isLikelyErrorResponse(tt.result))
		})
	}
}

func TestProbeReasoningEffort_BothSupported(t *testing.T) {
	var seen []string
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		seen = append(seen, cfg.ThinkingLevel)
		if cfg.RawHTTPRequestResponseCallback != nil {
			cfg.RawHTTPRequestResponseCallback(
				[]byte("POST /v1/chat/completions HTTP/1.1\r\n\r\n"),
				makeHTTPResponseHeader(200),
				[]byte(`{"choices":[{"message":{"content":"hi"}}]}`),
				nil,
			)
		}
		return "hi", nil
	}

	resp, probeRes, err := probeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config: &ypb.ThirdPartyApplicationConfig{
			Type:   "openai",
			APIKey: "test-key",
			Domain: "api.openai.com",
		},
		Model: "o3-mini",
	}, chat)

	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.True(t, probeRes.Probed)
	assert.Equal(t, aispec.CanonicalReasoningEfforts, probeRes.SupportedEfforts)
	assert.Equal(t, aispec.CanonicalReasoningEfforts, seen)
	assert.True(t, resp.GetProbed())
	assert.Equal(t, aispec.CanonicalReasoningEfforts, resp.GetSupportedEfforts())
	assert.Empty(t, resp.GetErrorMessage())
	assert.True(t, resp.GetXhighSupported())
	assert.True(t, resp.GetMaxSupported())
	assert.Empty(t, resp.GetXhighErrorMessage())
	assert.Empty(t, resp.GetMaxErrorMessage())
}

func TestProbeReasoningEffort_NeitherSupported(t *testing.T) {
	var seen []string
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		seen = append(seen, cfg.ThinkingLevel)
		if cfg.ThinkingLevel == "" {
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(
					[]byte("POST /v1/chat/completions HTTP/1.1\r\n\r\n"),
					makeHTTPResponseHeader(200),
					[]byte(`{"choices":[{"message":{"content":"hi"}}]}`),
					nil,
				)
			}
			return "hi", nil
		}
		body := `{"error":{"message":"Unknown parameter: 'reasoning_effort'"}}`
		if cfg.RawHTTPRequestResponseCallback != nil {
			cfg.RawHTTPRequestResponseCallback(
				[]byte("POST /v1/chat/completions HTTP/1.1\r\n\r\n"),
				makeHTTPResponseHeader(400),
				[]byte(body),
				nil,
			)
		}
		return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
	}

	resp, probeRes, err := probeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config: &ypb.ThirdPartyApplicationConfig{
			Type:   "openai",
			APIKey: "test-key",
			Domain: "api.openai.com",
		},
		Model: "gpt-4o",
	}, chat)

	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.True(t, probeRes.Probed)
	assert.Empty(t, probeRes.SupportedEfforts)
	assert.Equal(t, []string{"none", ""}, seen, "unknown parameter must prune after none + baseline")
	assert.True(t, resp.GetProbed())
	assert.Empty(t, resp.GetSupportedEfforts())
	assert.Empty(t, resp.GetErrorMessage())
	assert.False(t, resp.GetXhighSupported())
	assert.False(t, resp.GetMaxSupported())
	assert.Contains(t, resp.GetXhighErrorMessage(), "Unknown parameter")
	assert.Contains(t, resp.GetMaxErrorMessage(), "Unknown parameter")
}

func TestProbeReasoningEffort_OnlyLowToXhighSupported(t *testing.T) {
	var seen []string
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		effort := cfg.ThinkingLevel
		seen = append(seen, effort)
		supported := effort == "" || effort == "low" || effort == "medium" || effort == "high" || effort == "xhigh"
		if supported {
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(
					nil,
					makeHTTPResponseHeader(200),
					[]byte(`{"choices":[{"message":{"content":"hi"}}]}`),
					nil,
				)
			}
			return "hi", nil
		}
		body := fmt.Sprintf(`{"error":{"message":"%s not supported"}}`, effort)
		if cfg.RawHTTPRequestResponseCallback != nil {
			cfg.RawHTTPRequestResponseCallback(nil, makeHTTPResponseHeader(400), []byte(body), nil)
		}
		return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
	}

	resp, probeRes, err := probeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config: &ypb.ThirdPartyApplicationConfig{
			Type:   "openai",
			APIKey: "test-key",
			Domain: "api.openai.com",
		},
		Model: "o3-mini",
	}, chat)

	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.True(t, probeRes.Probed)
	assert.Equal(t, []string{"low", "medium", "high", "xhigh"}, probeRes.SupportedEfforts)
	assert.Equal(t, []string{"none", "low", "medium", "high", "xhigh", "max"}, seen)
	assert.True(t, resp.GetProbed())
	assert.Equal(t, []string{"low", "medium", "high", "xhigh"}, resp.GetSupportedEfforts())
	assert.Empty(t, resp.GetErrorMessage())
	assert.True(t, resp.GetXhighSupported())
	assert.False(t, resp.GetMaxSupported())
	assert.Empty(t, resp.GetXhighErrorMessage())
	assert.Contains(t, resp.GetMaxErrorMessage(), "max not supported")
}

func TestProbeReasoningEffort_TransientAbortDoesNotMisreportNoneError(t *testing.T) {
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		cfg := aispec.NewDefaultAIConfig(opts...)
		switch cfg.ThinkingLevel {
		case "none":
			body := `{"error":{"message":"none is not supported"}}`
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, makeHTTPResponseHeader(400), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 400: %s", body)
		case "low":
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, makeHTTPResponseHeader(200), []byte(`{"choices":[{"message":{"content":"hi"}}]}`), nil)
			}
			return "hi", nil
		default:
			body := `{"error":{"message":"429 rate limit exceeded"}}`
			if cfg.RawHTTPRequestResponseCallback != nil {
				cfg.RawHTTPRequestResponseCallback(nil, makeHTTPResponseHeader(429), []byte(body), nil)
			}
			return "", fmt.Errorf("AI provider returned HTTP 429: %s", body)
		}
	}

	resp, probeRes, err := probeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config: &ypb.ThirdPartyApplicationConfig{Type: "openai", APIKey: "k", Domain: "api.openai.com"},
		Model:  "o3-mini",
	}, chat)
	require.NoError(t, err)
	assert.False(t, probeRes.Probed)
	assert.False(t, resp.GetProbed())
	assert.Empty(t, resp.GetSupportedEfforts())
	assert.Contains(t, resp.GetErrorMessage(), "429 rate limit exceeded")
	assert.Contains(t, resp.GetXhighErrorMessage(), "429 rate limit exceeded")
	assert.NotContains(t, resp.GetXhighErrorMessage(), "none is not supported")
}

func TestProbeReasoningEffort_NetworkError(t *testing.T) {
	chat := func(msg string, opts ...aispec.AIConfigOption) (string, error) {
		return "", errors.New("connection refused")
	}

	resp, probeRes, err := probeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config: &ypb.ThirdPartyApplicationConfig{
			Type:   "openai",
			APIKey: "test-key",
			Domain: "api.openai.com",
		},
		Model: "o3-mini",
	}, chat)

	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.False(t, probeRes.Probed)
	assert.Empty(t, probeRes.SupportedEfforts)
	assert.False(t, resp.GetXhighSupported())
	assert.False(t, resp.GetMaxSupported())
}

func TestServerProbeReasoningEffort_PersistsAcrossDomainToBaseURLMigrationAndSkips502(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.ClearModelEffortCapabilityCache()
	t.Cleanup(yakit.ClearModelEffortCapabilityCache)

	db := consts.GetGormProfileDatabase()
	srv := &Server{}

	// 1. Healthy self-hosted server supporting only low/medium/high.
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(raw, &payload)
		effort, _ := payload["reasoning_effort"].(string)
		switch effort {
		case "low", "medium", "high":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata: [DONE]\n\n")
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprintf(w, `{"error":{"message":"Invalid value '%s'. Supported values are: 'low', 'medium', 'high'"}}`, effort)
		}
	}))
	defer okServer.Close()

	domainHost := strings.TrimPrefix(okServer.URL, "http://")
	domainOnlyCfg := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "internal-probe-key",
		Domain:  domainHost,
		NoHttps: true,
	}

	resp, err := srv.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config: domainOnlyCfg,
		Model:  "self-hosted-r1",
	})
	require.NoError(t, err)
	assert.False(t, resp.GetXhighSupported())
	assert.False(t, resp.GetMaxSupported())

	// Save via SetAIGlobalConfig, which migrates Domain -> BaseURL ("http://<host>/v1").
	savedCfg, err := yakit.SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		SingleModelMode: true,
		IntelligentModels: []*ypb.AIModelConfig{{
			Provider:  domainOnlyCfg,
			ModelName: "self-hosted-r1",
		}},
	})
	require.NoError(t, err)
	savedProvider := savedCfg.GetIntelligentModels()[0].GetProvider()
	require.NotEmpty(t, savedProvider.GetBaseURL(), "SetAIGlobalConfig must have migrated BaseURL")

	// Clear memory cache and verify the migrated runtime provider hits the exact DB record.
	yakit.ClearModelEffortCapabilityCache()
	capVal, ok := yakit.GetModelEffortCapability(db, savedProvider, "self-hosted-r1")
	require.True(t, ok, "migrated BaseURL config must hit the capability stored by Domain-only ProbeReasoningEffort")
	assert.Equal(t, []string{"low", "medium", "high"}, capVal.SupportedEfforts)

	// 2. Unhealthy 502 server must NOT persist a capability record.
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = fmt.Fprint(w, "bad gateway")
	}))
	defer badServer.Close()

	badCfg := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "internal-probe-key",
		Domain:  strings.TrimPrefix(badServer.URL, "http://"),
		NoHttps: true,
	}
	_, err = srv.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config: badCfg,
		Model:  "broken-502-model",
	})
	require.NoError(t, err)

	yakit.ClearModelEffortCapabilityCache()
	_, found := yakit.GetModelEffortCapability(db, badCfg, "broken-502-model")
	assert.False(t, found, "502 transient failure in Server.ProbeReasoningEffort must not persist dirty empty capabilities")
}

func TestServerProbeReasoningEffort_CacheOnlyCacheHitAndForceRefresh(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.ClearModelEffortCapabilityCache()
	t.Cleanup(yakit.ClearModelEffortCapabilityCache)

	var hits atomic.Int32
	var mode atomic.Int32 // 0=low..high, 1=502 transient, 2=none..xhigh upgraded

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if mode.Load() == 1 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = fmt.Fprint(w, "bad gateway")
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(raw, &payload)
		effort, _ := payload["reasoning_effort"].(string)

		accepted := false
		if mode.Load() == 0 {
			accepted = effort == "low" || effort == "medium" || effort == "high"
		} else {
			accepted = effort == "none" || effort == "low" || effort == "medium" || effort == "high" || effort == "xhigh"
		}
		if accepted {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"error":{"message":"effort %q is not supported"}}`, effort)
	}))
	defer server.Close()

	srv := &Server{}
	cfg := &ypb.ThirdPartyApplicationConfig{
		Type:    "openai",
		APIKey:  "frontend-probe-key",
		BaseURL: server.URL + "/v1",
	}

	// 1. CacheOnly on unprobed model returns Probed=false with zero upstream requests.
	missResp, err := srv.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config:    cfg,
		Model:     "ui-model",
		CacheOnly: true,
	})
	require.NoError(t, err)
	assert.False(t, missResp.GetProbed())
	assert.Empty(t, missResp.GetSupportedEfforts())
	assert.Empty(t, missResp.GetErrorMessage())
	assert.Equal(t, int32(0), hits.Load(), "CacheOnly must never hit upstream on cache miss")

	// 2. Default request probes once, persists ["low","medium","high"], and returns full efforts.
	firstResp, err := srv.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config: cfg,
		Model:  "ui-model",
	})
	require.NoError(t, err)
	assert.True(t, firstResp.GetProbed())
	assert.Equal(t, []string{"low", "medium", "high"}, firstResp.GetSupportedEfforts())
	assert.False(t, firstResp.GetXhighSupported())
	assert.Empty(t, firstResp.GetErrorMessage())
	hitsAfterFirst := hits.Load()
	require.Greater(t, hitsAfterFirst, int32(0))

	// 3. Subsequent default call AND CacheOnly after simulated restart hit DB/memory with 0 upstream requests.
	cachedResp, err := srv.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config: cfg,
		Model:  "ui-model",
	})
	require.NoError(t, err)
	assert.True(t, cachedResp.GetProbed())
	assert.Equal(t, []string{"low", "medium", "high"}, cachedResp.GetSupportedEfforts())
	assert.Equal(t, hitsAfterFirst, hits.Load(), "default call must serve from cache without re-probing")

	yakit.ClearModelEffortCapabilityCache()
	reloadedResp, err := srv.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config:    cfg,
		Model:     "ui-model",
		CacheOnly: true,
	})
	require.NoError(t, err)
	assert.True(t, reloadedResp.GetProbed())
	assert.Equal(t, []string{"low", "medium", "high"}, reloadedResp.GetSupportedEfforts())
	assert.Equal(t, hitsAfterFirst, hits.Load(), "CacheOnly must reload persisted record from SQLite with 0 upstream requests")

	// 4. ForceRefresh during a transient 502 returns Probed=false + ErrorMessage without clobbering stored cache.
	mode.Store(1)
	failRefresh, err := srv.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config:       cfg,
		Model:        "ui-model",
		ForceRefresh: true,
	})
	require.NoError(t, err)
	assert.False(t, failRefresh.GetProbed())
	assert.Empty(t, failRefresh.GetSupportedEfforts())
	assert.NotEmpty(t, failRefresh.GetErrorMessage())

	stillCached, err := srv.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config:    cfg,
		Model:     "ui-model",
		CacheOnly: true,
	})
	require.NoError(t, err)
	assert.True(t, stillCached.GetProbed())
	assert.Equal(t, []string{"low", "medium", "high"}, stillCached.GetSupportedEfforts(), "transient ForceRefresh failure must preserve previous cache")

	// 5. ForceRefresh after backend upgrade refreshes persisted capabilities to ["none","low","medium","high","xhigh"].
	mode.Store(2)
	upgradedResp, err := srv.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config:       cfg,
		Model:        "ui-model",
		ForceRefresh: true,
	})
	require.NoError(t, err)
	assert.True(t, upgradedResp.GetProbed())
	assert.Equal(t, []string{"none", "low", "medium", "high", "xhigh"}, upgradedResp.GetSupportedEfforts())
	assert.True(t, upgradedResp.GetXhighSupported())
	assert.False(t, upgradedResp.GetMaxSupported())
	assert.Empty(t, upgradedResp.GetErrorMessage())

	hitsAfterUpgrade := hits.Load()
	yakit.ClearModelEffortCapabilityCache()
	afterUpgradeCached, err := srv.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config: cfg,
		Model:  "ui-model",
	})
	require.NoError(t, err)
	assert.True(t, afterUpgradeCached.GetProbed())
	assert.Equal(t, []string{"none", "low", "medium", "high", "xhigh"}, afterUpgradeCached.GetSupportedEfforts())
	assert.Equal(t, hitsAfterUpgrade, hits.Load())
}

func TestProbeReasoningEffort_NilConfig(t *testing.T) {
	server := &Server{}
	_, err := server.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{Config: nil})
	assert.Error(t, err)
}

func TestProbeReasoningEffort_EmptyType(t *testing.T) {
	server := &Server{}
	_, err := server.ProbeReasoningEffort(context.Background(), &ypb.ProbeReasoningEffortRequest{
		Config: &ypb.ThirdPartyApplicationConfig{APIKey: "test-key"},
		Model:  "o3-mini",
	})
	assert.Error(t, err)
}
