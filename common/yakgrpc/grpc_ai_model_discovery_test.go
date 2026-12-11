package yakgrpc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

func TestListAiModel_UnsupportedDiscoveryDoesNotBlockHealthCheck(t *testing.T) {
	const modelName = "configured-model"
	const chatPath = "/openapi/compatible-mode/v1/chat/completions"
	chatRequests := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/openapi/compatible-mode/v1/models":
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, "<html><body>404 Not Found</body></html>")
		case r.Method == http.MethodPost && r.URL.Path == chatPath:
			var request map[string]any
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode chat request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			select {
			case chatRequests <- request:
			default:
				t.Error("unexpected extra chat request")
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{
					"message": map[string]any{
						"role":    "assistant",
						"content": `{"@action":"call-tool","tool":"ai_config_health_check","identifier":"health_check","params":{"content":"ping","summary":"ok"}}`,
					},
					"finish_reason": "stop",
				}},
			})
		default:
			t.Errorf("unexpected provider request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	config, err := json.Marshal(map[string]string{
		"Type":     "openai",
		"api_key":  "test-key",
		"base_url": server.URL + chatPath,
	})
	require.NoError(t, err)
	service := &Server{}
	models, err := service.ListAiModel(context.Background(), &ypb.ListAiModelRequest{Config: string(config)})
	require.NoError(t, err)
	require.Empty(t, models.GetModelName(), "unsupported discovery must not invent available models")
	require.Empty(t, chatRequests, "model discovery must not invoke a model")

	// Continue diagnostics using the configured model, even though this provider
	// implements chat/completions without implementing model discovery.
	resp, err := service.AIConfigHealthCheck(context.Background(), &ypb.AIConfigHealthCheckRequest{
		Config: &ypb.ThirdPartyApplicationConfig{
			Type:    "openai",
			APIKey:  "test-key",
			BaseURL: server.URL + chatPath,
			ExtraParams: []*ypb.KVPair{
				{Key: "model", Value: modelName},
			},
		},
		Content: "ping",
	})
	require.NoError(t, err)
	require.True(t, resp.GetSuccess(), "%s", resp.GetErrorMessage())
	require.Equal(t, int32(http.StatusOK), resp.GetResponseStatusCode())
	select {
	case request := <-chatRequests:
		require.Equal(t, modelName, request["model"])
	default:
		t.Fatal("health check did not reach the configured chat endpoint")
	}
}

func TestListAiModelCachesImageMetadataForLegacySave(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			t.Errorf("unexpected discovery request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[{"id":"deepseek-flash","input_modalities":["text","image"]},{"id":"text-only","input_modalities":["text"]},{"id":"unknown"},{"id":"nested","architecture":{"input_modalities":["text","image"]}}]}`)
	}))
	defer server.Close()
	ctx := context.Background()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.AutoMigrate(&schema.GeneralStorage{}).Error)
	client := newTestRPCClient(t, &Server{profileDatabase: db})
	baseURL := server.URL + "/v1/chat/completions"
	config, err := json.Marshal(map[string]string{"Type": "deepseek", "api_key": "fixture", "base_url": baseURL})
	require.NoError(t, err)
	models, err := client.ListAiModel(ctx, &ypb.ListAiModelRequest{Config: string(config)})
	require.NoError(t, err)
	require.Equal(t, []string{"deepseek-flash", "text-only", "unknown", "nested"}, models.GetModelName())

	provider := &ypb.ThirdPartyApplicationConfig{Type: "deepseek", APIKey: "fixture", BaseURL: baseURL}
	for name, want := range map[string]*bool{
		"deepseek-flash": proto.Bool(true), "text-only": proto.Bool(false), "unknown": nil, "nested": proto.Bool(true),
	} {
		model := &ypb.AIModelConfig{ModelName: name, Provider: provider}
		require.Equal(t, want, ai.DiscoverModelImageInput(ctx, model), name)
	}
	require.EqualValues(t, 1, requests.Load())

	legacy := &ypb.AIGlobalConfig{IntelligentModels: []*ypb.AIModelConfig{{ModelName: "deepseek-flash", Provider: provider}}}
	previous := yakit.GetCachedAIGlobalConfig()
	t.Cleanup(func() { _ = yakit.ApplyAIGlobalConfig(nil, previous) })
	_, err = client.SetAIGlobalConfig(ctx, legacy)
	require.NoError(t, err)
	saved, err := client.GetAIGlobalConfig(ctx, &ypb.Empty{})
	require.NoError(t, err)
	require.Equal(t, proto.Bool(true), saved.IntelligentModels[0].SupportsImageInput)
	require.Nil(t, saved.IntelligentModels[0].SupportsImageToolCalling)
	require.EqualValues(t, 1, requests.Load(), "saving reuses the same provider's catalog")
}

func TestListAiModelIncludesSavedCapabilitiesForTheRequestedConnection(t *testing.T) {
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			t.Errorf("unexpected provider request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[{"id":"vision"},{"id":"text"},{"id":"other-connection","input_modalities":["image"]}]}`)
	}))
	defer providerServer.Close()

	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.AutoMigrate(&schema.GeneralStorage{}).Error)
	provider := &ypb.ThirdPartyApplicationConfig{
		Type:    "custom",
		APIKey:  "test-key",
		BaseURL: providerServer.URL + "/v1/chat/completions",
		Headers: []*ypb.KVPair{{Key: "X-Tenant", Value: "first"}},
	}
	otherProvider := proto.Clone(provider).(*ypb.ThirdPartyApplicationConfig)
	otherProvider.Headers[0].Value = "second"
	_, err = yakit.SetAIGlobalConfig(db, &ypb.AIGlobalConfig{
		IntelligentModels: []*ypb.AIModelConfig{
			{ModelName: "other-connection", Provider: otherProvider, SupportsImageInput: proto.Bool(true)},
		},
		LightweightModels: []*ypb.AIModelConfig{
			{ModelName: "text", Provider: provider, SupportsImageInput: proto.Bool(false)},
		},
		VisionModels: []*ypb.AIModelConfig{
			{ModelName: "vision", Provider: provider, SupportsImageInput: proto.Bool(true), SupportsImageToolCalling: proto.Bool(false)},
		},
	})
	require.NoError(t, err)
	config, err := json.Marshal(map[string]any{
		"Type": "custom", "api_key": provider.APIKey, "base_url": provider.BaseURL, "Headers": provider.Headers,
	})
	require.NoError(t, err)
	client := newTestRPCClient(t, &Server{profileDatabase: db})
	ctx := context.Background()

	legacy, err := client.ListAiModel(ctx, &ypb.ListAiModelRequest{Config: string(config)})
	require.NoError(t, err)
	body, err := json.Marshal(legacy)
	require.NoError(t, err)
	require.JSONEq(t, `{"ModelName":["vision","text","other-connection"]}`, string(body))

	response, err := client.ListAiModel(ctx, &ypb.ListAiModelRequest{
		Config: string(config), IncludeCapabilities: true,
	})
	require.NoError(t, err)
	require.Equal(t, legacy.GetModelName(), response.GetModelName())
	items := response.GetModels()
	require.Len(t, items, 3)
	require.Equal(t, "vision", items[0].GetModelName())
	require.Equal(t, proto.Bool(true), items[0].SupportsImageInput)
	require.Equal(t, proto.Bool(false), items[0].SupportsImageToolCalling)
	require.Equal(t, "text", items[1].GetModelName())
	require.Equal(t, proto.Bool(false), items[1].SupportsImageInput)
	require.Equal(t, "other-connection", items[2].GetModelName())
	require.Nil(t, items[2].SupportsImageInput)
	require.Nil(t, items[2].SupportsImageToolCalling)
}

func TestListAiModelKeepsLegacyVisionAcrossSwitchesAndRestart(t *testing.T) {
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			t.Errorf("unexpected provider request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[{"id":"model-a","input_modalities":["text"]},{"id":"model-b"},{"id":"unknown","input_modalities":["image"]}]}`)
	}))
	defer providerServer.Close()
	cached, tiered := yakit.GetCachedAIGlobalConfig(), consts.GetTieredAIConfig()
	t.Cleanup(func() {
		yakit.SetCachedAIGlobalConfigForTest(cached)
		consts.SetTieredAIConfig(tiered)
	})

	path := filepath.Join(t.TempDir(), "profile.db")
	db, err := gorm.Open("sqlite3", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.GeneralStorage{}).Error)

	provider := &ypb.ThirdPartyApplicationConfig{
		Type: "custom", APIKey: "first-key", BaseURL: providerServer.URL + "/v1/chat/completions",
	}
	otherProvider := proto.Clone(provider).(*ypb.ThirdPartyApplicationConfig)
	otherProvider.APIKey = "second-key"
	legacy := &ypb.AIGlobalConfig{
		IntelligentModels: []*ypb.AIModelConfig{
			{ModelName: "model-a", Provider: provider, SupportsImageInput: proto.Bool(true), SupportsImageToolCalling: proto.Bool(false)},
		},
		LightweightModels: []*ypb.AIModelConfig{
			{ModelName: "model-a", Provider: otherProvider, SupportsImageInput: proto.Bool(false)},
		},
	}
	oldConfig, err := json.Marshal(legacy)
	require.NoError(t, err)
	require.NoError(t, yakit.SetKey(db, consts.AI_GLOBAL_CONFIG_KEY, string(oldConfig)))

	ctx := context.Background()
	client := newTestRPCClient(t, &Server{profileDatabase: db})
	list := func(apiKey string) []*ypb.ListAiModelItem {
		t.Helper()
		request, err := json.Marshal(map[string]string{"Type": provider.Type, "api_key": apiKey, "base_url": provider.BaseURL})
		require.NoError(t, err)
		response, err := client.ListAiModel(ctx, &ypb.ListAiModelRequest{Config: string(request), IncludeCapabilities: true})
		require.NoError(t, err)
		require.Equal(t, []string{"model-a", "model-b", "unknown"}, response.GetModelName())
		require.Len(t, response.GetModels(), 3)
		return response.GetModels()
	}
	require.Equal(t, proto.Bool(true), list(provider.APIKey)[0].SupportsImageInput, "old config remains visible before migration")

	next := proto.Clone(legacy).(*ypb.AIGlobalConfig)
	next.IntelligentModels = []*ypb.AIModelConfig{
		{ModelName: "model-b", Provider: provider, SupportsImageInput: proto.Bool(false)},
	}
	_, err = client.SetAIGlobalConfig(ctx, next)
	require.NoError(t, err)
	assertFirstConnection := func() {
		t.Helper()
		items := list(provider.APIKey)
		require.Equal(t, "model-a", items[0].GetModelName())
		require.Equal(t, proto.Bool(true), items[0].SupportsImageInput)
		require.Equal(t, proto.Bool(false), items[0].SupportsImageToolCalling)
		require.Equal(t, "model-b", items[1].GetModelName())
		require.Equal(t, proto.Bool(false), items[1].SupportsImageInput)
		require.Nil(t, items[2].SupportsImageInput, "provider metadata alone does not create a saved result")
	}
	assertFirstConnection()
	require.Equal(t, proto.Bool(false), list(otherProvider.APIKey)[0].SupportsImageInput)
	require.Nil(t, list("unsaved-key")[0].SupportsImageInput)

	reopenProfile := func() {
		t.Helper()
		require.NoError(t, db.Close())
		yakit.SetCachedAIGlobalConfigForTest(nil)
		consts.SetTieredAIConfig(nil)
		var err error
		db, err = gorm.Open("sqlite3", path)
		require.NoError(t, err)
		client = newTestRPCClient(t, &Server{profileDatabase: db})
	}
	reopenProfile()
	active, err := client.GetAIGlobalConfig(ctx, &ypb.Empty{})
	require.NoError(t, err)
	require.Equal(t, "model-b", active.IntelligentModels[0].GetModelName())
	assertFirstConnection()
	require.Equal(t, proto.Bool(false), list(otherProvider.APIKey)[0].SupportsImageInput)

	next.IntelligentModels = []*ypb.AIModelConfig{{ModelName: "model-a", Provider: provider}}
	_, err = client.SetAIGlobalConfig(ctx, next)
	require.NoError(t, err)
	active, err = client.GetAIGlobalConfig(ctx, &ypb.Empty{})
	require.NoError(t, err)
	require.Equal(t, "model-a", active.IntelligentModels[0].GetModelName())
	require.Equal(t, proto.Bool(true), active.IntelligentModels[0].SupportsImageInput, "saved probe result wins over provider metadata")
	require.Equal(t, proto.Bool(false), active.IntelligentModels[0].SupportsImageToolCalling)
	require.Equal(t, proto.Bool(true), consts.GetIntelligentAIConfigs()[0].SupportsImageInput)
	assertFirstConnection()
	reopenProfile()
	active, err = client.GetAIGlobalConfig(ctx, &ypb.Empty{})
	require.NoError(t, err)
	require.Equal(t, "model-a", active.IntelligentModels[0].GetModelName())
	require.Equal(t, proto.Bool(true), active.IntelligentModels[0].SupportsImageInput)
	assertFirstConnection()
	require.Equal(t, proto.Bool(false), list(otherProvider.APIKey)[0].SupportsImageInput)
}
