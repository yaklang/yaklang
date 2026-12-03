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
}
