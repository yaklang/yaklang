package yakgrpc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

func TestProbeModelVisionRejectsUnsupportedAndKeepsTransientFailuresUnknown(t *testing.T) {
	for _, tt := range []struct {
		name   string
		code   int
		body   string
		status string
		value  *bool
	}{
		{"unsupported", 400, "this model does not support image input", "image_unsupported", proto.Bool(false)},
		{"invalid image request", 400, "invalid MIME type", "request_failed", nil},
		{"rate limited", 429, "this model does not support image input", "rate_limited", nil},
		{"unverified answer", 200, "", "unexpected_output", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			result, err := probeModelVision(context.Background(), &ypb.ProbeModelVisionRequest{
				Config: &ypb.ThirdPartyApplicationConfig{Type: "openai"}, Model: "fixture-model",
			}, func(_ string, options ...aispec.AIConfigOption) (string, error) {
				cfg := aispec.NewDefaultAIConfig(options...)
				require.True(t, cfg.DisableProviderFallback)
				require.Len(t, cfg.Images, 1)
				require.Empty(t, cfg.Tools)
				calls++
				cfg.RawHTTPRequestResponseCallback(nil, []byte(fmt.Sprintf("HTTP/1.1 %d Fixture\r\n\r\n", tt.code)), []byte(tt.body), nil)
				return "unknown", nil
			}, nil)
			require.NoError(t, err)
			require.Equal(t, 1, calls)
			require.Equal(t, tt.status, result.GetImageInputStatus())
			require.Equal(t, tt.value, result.SupportsImageInput)
			require.EqualValues(t, 420, result.GetImageInputSample().GetWidth())
			require.EqualValues(t, 154, result.GetImageInputSample().GetHeight())
			require.Equal(t, "image/png", result.GetImageInputSample().GetMIMEType())
			require.Positive(t, result.GetImageInputSample().GetImageBytes())
			require.EqualValues(t, tt.code, result.GetImageInputSample().GetHTTPStatusCode())
			require.Nil(t, result.GetImageInputSample().CachedInputTokens)
			require.Nil(t, result.GetImageProfile())
		})
	}
}

func TestProbeModelVisionProfilesImageInput(t *testing.T) {
	for _, apiType := range []string{"chat_completions", "responses"} {
		t.Run(apiType, func(t *testing.T) {
			const model, textTokens = "fixture-model", 27
			route := "/v1/chat/completions"
			if apiType == "responses" {
				route = "/v1/responses"
			}
			var profileCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
					fmt.Fprint(w, `{"data":[{"id":"fixture-model","input_modalities":["text","image"]}]}`)
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != route {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read request body: %v", err)
					http.Error(w, "invalid request", http.StatusBadRequest)
					return
				}
				payload := gjson.ParseBytes(body)
				if payload.Get("tools.#").Int() > 0 {
					// Profiling the visual input also works on models that reject tools.
					w.WriteHeader(http.StatusBadRequest)
					fmt.Fprint(w, `{"error":{"message":"tools are not supported"}}`)
					return
				}
				call := int(profileCalls.Add(1))
				if payload.Get("model").String() != model || payload.Get("stream").Bool() {
					t.Errorf("expected a non-streaming request for %s", model)
				}
				content := payload.Get("messages.0.content")
				imageURLPath := "image_url.url"
				if apiType == "responses" {
					content = payload.Get("input.0.content")
					imageURLPath = "image_url"
				}
				parts := content.Array()
				expectedParts := 1
				if call > 1 {
					expectedParts = 2
				}
				if !content.IsArray() || len(parts) != expectedParts {
					t.Errorf("expected %d content parts in a structured user message", expectedParts)
					http.Error(w, "invalid content", http.StatusBadRequest)
					return
				}
				tokens, reply := textTokens, "NONE"
				reportedModel := "fixture-model-2026"
				details := map[string]int{}
				if call == 1 {
					details["cached_tokens"], details["image_tokens"] = 0, 0
				} else {
					data, ok := strings.CutPrefix(parts[1].Get(imageURLPath).String(), "data:image/png;base64,")
					info, format, err := image.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
					if !ok || err != nil || format != "png" {
						t.Errorf("expected a PNG fixture: %v", err)
						http.Error(w, "invalid image", http.StatusBadRequest)
						return
					}
					cells := ((info.Width + 27) / 28) * ((info.Height + 27) / 28)
					tokens += cells + 2
					reply = "000000"
					if apiType == "responses" {
						details["image_tokens"] = cells
						if call == len(visionProfileSizes)+1 {
							reportedModel = "another-model-2026"
						}
					}
				}
				detailJSON, _ := json.Marshal(details)
				if apiType == "responses" {
					fmt.Fprintf(w, `{"model":%q,"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":%d,"input_tokens_details":%s}}`,
						reportedModel, reply, tokens, detailJSON)
				} else {
					fmt.Fprintf(w, `{"model":%q,"choices":[{"message":{"role":"assistant","content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":%d,"prompt_tokens_details":%s}}`,
						reportedModel, reply, tokens, detailJSON)
				}
			}))
			defer server.Close()
			client := newTestRPCClient(t, &Server{})
			req := &ypb.ProbeModelVisionRequest{
				Config: &ypb.ThirdPartyApplicationConfig{Type: "openai", APIKey: "fixture", BaseURL: server.URL + route, APIType: apiType},
				Model:  model,
			}
			capability, err := client.ProbeModelVision(context.Background(), req)
			require.NoError(t, err)
			require.True(t, capability.GetSupportsImageInput())
			require.Equal(t, "declared", capability.GetImageInputStatus())
			require.Zero(t, profileCalls.Load(), "the default probe does not sample multiple sizes")
			require.Nil(t, capability.ImageProfile)

			req.ProfileImageInput = true
			result, err := client.ProbeModelVision(context.Background(), req)
			require.NoError(t, err)
			require.True(t, result.GetSupportsImageInput())
			require.Equal(t, "tools_unsupported", result.GetImageToolCallingStatus())
			require.EqualValues(t, http.StatusBadRequest, result.GetImageToolCallingSample().GetHTTPStatusCode())
			profile := result.GetImageProfile()
			require.NotNil(t, profile)
			require.Equal(t, "measured", profile.Status)
			require.Equal(t, proto.Int32(28), profile.GridSizeHint)
			require.EqualValues(t, len(visionProfileSizes)+1, profileCalls.Load())
			require.Len(t, profile.GetSamples(), len(visionProfileSizes))
			baseline := profile.GetTextBaseline()
			require.Equal(t, "verified", baseline.Status)
			require.Equal(t, proto.Int64(textTokens), baseline.InputTokens)
			require.Equal(t, proto.Int64(0), baseline.ImageTokens)
			require.Equal(t, proto.Int64(0), baseline.CachedInputTokens)
			for i, sample := range profile.Samples {
				size := visionProfileSizes[i]
				require.EqualValues(t, size.X, sample.Width)
				require.EqualValues(t, size.Y, sample.Height)
				require.Equal(t, "unexpected_output", sample.Status)
				require.Equal(t, apiType, sample.APIType)
				require.Greater(t, sample.RequestBytes, sample.ImageBytes)
				require.Nil(t, sample.CachedInputTokens)
				cells := int64(((size.X + 27) / 28) * ((size.Y + 27) / 28))
				if apiType == "responses" {
					require.Equal(t, proto.Int64(cells), sample.ImageTokens)
					if i == len(profile.Samples)-1 {
						require.Equal(t, "another-model-2026", sample.ResponseModel)
						require.Nil(t, sample.ImageTokenDelta)
						continue
					}
				} else {
					require.Nil(t, sample.ImageTokens)
				}
				require.Equal(t, "fixture-model-2026", sample.ResponseModel)
				require.Equal(t, proto.Int64(cells+2), sample.ImageTokenDelta)
			}
		})
	}
}

func TestProbeModelVisionProfileRequiresMatchingRequestShape(t *testing.T) {
	req := &ypb.ProbeModelVisionRequest{
		Config: &ypb.ThirdPartyApplicationConfig{Type: "openai"}, Model: "fixture-model",
	}
	var usage aispec.ChatUsage
	require.NoError(t, json.Unmarshal([]byte(`{"prompt_tokens":0}`), &usage))
	calls := 0
	profile, err := measureVisionProfile(context.Background(), req, func(prompt string, opts ...aispec.AIConfigOption) (string, error) {
		calls++
		cfg := aispec.NewDefaultAIConfig(opts...)
		packet := []byte(fmt.Sprintf("POST /v1/chat/completions HTTP/1.1\r\nContent-Type: application/json\r\n\r\n"+`{"messages":[{"role":"user","content":%q}]}`, prompt))
		cfg.RawHTTPRequestResponseCallback(packet, []byte("HTTP/1.1 200 OK\r\n\r\n"), nil, &usage)
		return "NONE", nil
	})
	require.NoError(t, err)
	require.Equal(t, 1, calls)
	require.Equal(t, "request_shape_unknown", profile.GetStatus())
	require.Equal(t, proto.Int64(0), profile.GetTextBaseline().InputTokens)
	require.Empty(t, profile.GetSamples())
	require.Nil(t, profile.GridSizeHint)
}

func TestVisionProfileGridHintRequiresConsistentSamples(t *testing.T) {
	for _, tt := range []struct {
		hint  *int32
		costs [5]int64
	}{
		{proto.Int32(32), [5]int64{258, 258, 258, 274, 290}},
		{proto.Int32(32), [5]int64{308, 308, 308, 327, 346}},
		{proto.Int32(512), [5]int64{255, 255, 255, 425, 425}},
		{nil, [5]int64{250, 250, 250, 250, 250}},
		{nil, [5]int64{250, 255, 250, 251, 280}},
	} {
		var samples []*ypb.ModelVisionProbeSample
		for i, tokens := range tt.costs {
			size := visionProfileSizes[i]
			samples = append(samples, &ypb.ModelVisionProbeSample{
				Width: int32(size.X), Height: int32(size.Y), Status: "verified", ImageTokens: proto.Int64(tokens),
				APIType: "chat_completions", ResponseModel: "fixture-model",
			})
		}
		require.Equal(t, tt.hint, visionProfileGridHint(samples), "%v", tt.costs)
		samples[2].ResponseModel = "different-model"
		require.Nil(t, visionProfileGridHint(samples))
	}
}
