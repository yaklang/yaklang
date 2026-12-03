package aireact

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aimedia"
	"github.com/yaklang/yaklang/common/ai/aid/aiprojection"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestMainPromptPlacesImagesAtTimelinePosition(t *testing.T) {
	aiprojection.ResetForTest()
	aiprojection.ResetWireImagesForTest()

	pixels := image.NewRGBA(image.Rect(0, 0, 64, 32))
	pixels.Set(1, 1, color.RGBA{R: 9, A: 255})
	var raw bytes.Buffer
	require.NoError(t, png.Encode(&raw, pixels))
	img, err := aimedia.FromBytes(context.Background(), raw.Bytes(), "image/png")
	require.NoError(t, err)

	var captured string
	react, err := NewTestReAct(
		aicommon.WithWorkdir(t.TempDir()),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithImageInput(&ypb.AIImageInputConfig{Mode: "native"}),
		aicommon.WithAIAutoRetry(1),
		aicommon.WithAITransactionAutoRetry(1),
		aicommon.WithAICallback(func(cfg aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			if aicommon.IsPrimaryDecisionPrompt(req.GetPrompt()) {
				captured = req.GetPrompt()
				require.Len(t, req.GetImageList(), 1)
				resp := cfg.NewAIResponse()
				resp.EmitOutputStream(strings.NewReader(`{"@action":"finish"}`))
				resp.Close()
				return resp, nil
			}
			resp := cfg.NewAIResponse()
			resp.EmitOutputStream(strings.NewReader(`{"@action":"verify-satisfaction","user_satisfied":true,"reasoning":"ok"}`))
			resp.Close()
			return resp, nil
		}),
	)
	require.NoError(t, err)

	id := react.config.AcquireId()
	react.config.Timeline.PushText(id, "[before image]")
	react.config.Timeline.PushTextWithImages(react.config.AcquireId(), "[screenshot] current page", img)
	react.config.Timeline.PushText(react.config.AcquireId(), "[after image]")

	loop, err := reactloops.NewReActLoop("image-projection", react,
		reactloops.WithDisablePeriodicVerification(true),
		reactloops.WithDisableLoopPerception(true),
		reactloops.WithMaxIterations(3))
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	require.NoError(t, loop.Execute("image-projection", ctx, "inspect the screenshot"))
	require.NotEmpty(t, captured)

	marker := aiprojection.ImageMarker(img.ID)
	require.Contains(t, captured, marker)

	res := aiprojection.ProjectAndObserve("image-projection-model", captured)
	require.NotNil(t, res)
	require.True(t, res.ImagesPlaced)

	var parts []*aispec.ChatContent
	for _, msg := range res.Messages {
		if p, ok := msg.Content.([]*aispec.ChatContent); ok {
			hasImage := false
			for _, part := range p {
				if part != nil && part.Type == "image_url" {
					hasImage = true
				}
			}
			if hasImage {
				parts = p
				break
			}
		}
	}
	require.NotEmpty(t, parts, "projected prompt must contain an image content part")
	require.GreaterOrEqual(t, len(parts), 3)
	require.Equal(t, "text", parts[0].Type)
	require.Equal(t, "image_url", parts[1].Type)
	require.Equal(t, "text", parts[2].Type)
	require.Contains(t, parts[0].Text, "[before image]")
	require.Contains(t, parts[2].Text, "[after image]")
	require.NotContains(t, parts[0].Text+parts[2].Text, marker)
	require.True(t, strings.HasPrefix(parts[1].ImageUrl.(map[string]any)["url"].(string), "data:image/png;base64,"))
}
