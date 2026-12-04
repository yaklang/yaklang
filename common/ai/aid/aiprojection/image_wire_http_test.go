package aiprojection

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/utils/lowhttp/poc"
)

func TestChatBaseDoesNotDuplicateProjectedImages(t *testing.T) {
	ResetForTest()
	ResetWireImagesForTest()
	restoreThreshold := SetMinCachableUserSegmentBytesForTest(0)
	t.Cleanup(restoreThreshold)

	imageID := "image-http"
	dataURI := "data:image/png;base64,HTTPIMAGE"
	RegisterWireImages(map[string]WireImage{
		imageID: {MIME: "image/png", DataURI: dataURI},
	})
	prompt := CreateTemplate(imageProjectionPrompt(ImageMarker(imageID)))

	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()

	_, err := aispec.ChatBase(srv.URL, "image-projection-model", prompt,
		aispec.WithChatBase_DisableStream(true),
		aispec.WithChatBase_PoCOptions(func() ([]poc.PocConfigOption, error) { return nil, nil }),
		aispec.WithChatBase_ImageRawInstance(&aispec.ImageDescription{Url: dataURI}),
	)
	require.NoError(t, err)

	var request struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(body, &request))
	require.Len(t, request.Messages, 5, "authenticated prompt must be projected")

	imageParts := strings.Count(string(body), `"type":"image_url"`)
	require.Equal(t, 2, imageParts, "image must appear once, not once in projection and once merged at the end: %s", string(body))
	require.Equal(t, 2, strings.Count(string(body), dataURI))

	// The open-tail user message must keep the image at its timeline position,
	// not append it after the final text part.
	var openParts []*aispec.ChatContent
	require.NoError(t, json.Unmarshal(request.Messages[4].Content, &openParts))
	require.Len(t, openParts, 3)
	require.Equal(t, "text", openParts[0].Type)
	require.Equal(t, "image_url", openParts[1].Type)
	require.Equal(t, "text", openParts[2].Type)
	require.Equal(t, dataURI, openParts[1].ImageUrl.(map[string]any)["url"])
}

func captureChatBaseBody(t *testing.T, prompt string) []byte {
	t.Helper()
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()
	_, err := aispec.ChatBase(srv.URL, "image-projection-model", prompt,
		aispec.WithChatBase_DisableStream(true),
		aispec.WithChatBase_PoCOptions(func() ([]poc.PocConfigOption, error) { return nil, nil }),
	)
	require.NoError(t, err)
	return append([]byte(nil), body...)
}

func TestChatBaseKeepsTimelineImageInsideStablePrefix(t *testing.T) {
	ResetForTest()
	ResetWireImagesForTest()
	restoreThreshold := SetMinCachableUserSegmentBytesForTest(0)
	t.Cleanup(restoreThreshold)

	imageID := "image-stable-prefix"
	dataURI := "data:image/png;base64,STABLEPREFIX"
	RegisterWireImages(map[string]WireImage{
		imageID: {MIME: "image/png", DataURI: dataURI},
	})
	// Create the signed prompt once; derive the next turn without changing its
	// nonce so the two requests differ only in the appended timeline suffix.
	template := CreateTemplate(imageProjectionPrompt(ImageMarker(imageID)))
	next := strings.Replace(template, "after image", "after image\n\n[NEW TURN] appended timeline text", 1)
	require.NotEqual(t, template, next)

	firstBody := captureChatBaseBody(t, template)
	nextBody := captureChatBaseBody(t, next)

	var first, second struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(firstBody, &first))
	require.NoError(t, json.Unmarshal(nextBody, &second))
	require.Len(t, second.Messages, 5)

	var firstOpen, secondOpen []*aispec.ChatContent
	require.NoError(t, json.Unmarshal(first.Messages[4].Content, &firstOpen))
	require.NoError(t, json.Unmarshal(second.Messages[4].Content, &secondOpen))
	firstJSON, err := json.Marshal(firstOpen)
	require.NoError(t, err)
	secondJSON, err := json.Marshal(secondOpen)
	require.NoError(t, err)
	common := 0
	for common < len(firstJSON) && common < len(secondJSON) && firstJSON[common] == secondJSON[common] {
		common++
	}
	imageAt := strings.Index(string(secondJSON), dataURI)
	require.GreaterOrEqual(t, imageAt, 0)
	require.Less(t, imageAt, common, "timeline image must stay in the unchanged prefix after a later timeline item is appended")
	require.Equal(t, "text", secondOpen[len(secondOpen)-1].Type, "image must not be appended after the final text part")
	require.Contains(t, secondOpen[len(secondOpen)-1].Text, "[NEW TURN] appended timeline text")
	require.NotContains(t, string(nextBody), ImageMarker(imageID))
}
