package yakgrpc

import (
	"context"
	"image"
	"math"
	"slices"

	"github.com/tidwall/gjson"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

// The first five samples isolate the 28, 32, and 512 pixel steps. The bigger
// fixtures sample the effects of preprocessing and aspect ratio.
var visionProfileSizes = [...]image.Point{
	image.Pt(504, 512), image.Pt(505, 512),
	image.Pt(512, 512), image.Pt(513, 512), image.Pt(545, 512),
	image.Pt(1536, 1536), image.Pt(2048, 768),
}

func measureVisionProfile(ctx context.Context, req *ypb.ProbeModelVisionRequest, chat visionProbeChat) (*ypb.ModelVisionImageProfile, error) {
	profile := &ypb.ModelVisionImageProfile{Status: "timeout"}
	if ctx.Err() != nil {
		return profile, nil
	}
	code, err := randomVisionProbeCode()
	if err != nil {
		return nil, err
	}
	_, baseline := runVisionProbe(ctx, req, chat, visionProbeFixture{answer: "NONE"}, visionProbeImageProfile)
	profile.TextBaseline = baseline
	if !visionProfileSampleSucceeded(baseline) {
		profile.Status = baseline.Status
		return profile, nil
	}

	measured := 0
	for _, size := range visionProfileSizes {
		if ctx.Err() != nil {
			return profile, nil
		}
		png, err := renderVisionProbeImage(code, size, 2)
		if err != nil {
			return nil, err
		}
		_, sample := runVisionProbe(ctx, req, chat, visionProbeFixture{size: size, png: png, answer: code}, visionProbeImageProfile)
		profile.Samples = append(profile.Samples, sample)
		switch sample.Status {
		case "timeout", "rate_limited", "request_shape_unknown", "image_unsupported":
			profile.Status = sample.Status
			return profile, nil
		}
		if !visionProfileSampleSucceeded(sample) {
			continue
		}
		if sameVisionProbeRoute(sample, baseline) && sample.InputTokens != nil && baseline.InputTokens != nil &&
			sample.GetInputTokens() >= baseline.GetInputTokens() {
			sample.ImageTokenDelta = proto.Int64(sample.GetInputTokens() - baseline.GetInputTokens())
		}
		if sample.ImageTokens != nil || sample.ImageTokenDelta != nil {
			measured++
		}
	}

	switch {
	case measured == len(visionProfileSizes):
		profile.Status = "measured"
	case measured > 0:
		profile.Status = "partial"
	default:
		profile.Status = "usage_unavailable"
	}
	profile.GridSizeHint = visionProfileGridHint(profile.Samples)
	return profile, nil
}

func matchesVisionProfileRequest(request gjson.Result, apiType, prompt, expectedImageURL string) bool {
	messages := request.Get("messages").Array()
	textType, imageType, urlPath := "text", "image_url", "image_url.url"
	if apiType == string(aispec.ChatBaseInterfaceTypeResponses) {
		messages = request.Get("input").Array()
		textType, imageType, urlPath = "input_text", "input_image", "image_url"
	}
	if len(messages) != 1 || messages[0].Get("role").String() != "user" {
		return false
	}
	content := messages[0].Get("content")
	if !content.IsArray() {
		return false
	}
	parts := content.Array()
	if len(parts) == 0 || parts[0].Get("type").String() != textType || parts[0].Get("text").String() != prompt {
		return false
	}
	if expectedImageURL == "" {
		return len(parts) == 1
	}
	return len(parts) == 2 && parts[1].Get("type").String() == imageType && parts[1].Get(urlPath).String() == expectedImageURL
}

func visionProfileSampleSucceeded(sample *ypb.ModelVisionProbeSample) bool {
	return sample.Status == "verified" || sample.Status == "unexpected_output"
}

func sameVisionProbeRoute(a, b *ypb.ModelVisionProbeSample) bool {
	return a.APIType == b.APIType && a.ResponseModel == b.ResponseModel
}

func visionProfileGridHint(samples []*ypb.ModelVisionProbeSample) *int32 {
	const numBoundarySamples = 5
	if len(samples) < numBoundarySamples {
		return nil
	}
	boundaries := samples[:numBoundarySamples]
	if slices.ContainsFunc(boundaries, func(sample *ypb.ModelVisionProbeSample) bool {
		return !visionProfileSampleSucceeded(sample) || !sameVisionProbeRoute(sample, boundaries[0])
	}) {
		return nil
	}
	// Use a consistent source for all sizes. The deltas use a matching
	// text-array baseline, so image framing costs cancel across sizes.
	useImageTokens := !slices.ContainsFunc(boundaries, func(sample *ypb.ModelVisionProbeSample) bool {
		return sample.ImageTokens == nil
	})
	var costs [numBoundarySamples]int64
	for i, sample := range boundaries {
		if useImageTokens {
			costs[i] = sample.GetImageTokens()
		} else if sample.ImageTokenDelta != nil {
			costs[i] = sample.GetImageTokenDelta()
		} else {
			return nil
		}
	}
	for _, gridSize := range []int32{28, 32, 512} {
		if matchesVisionTokenGrid(boundaries, costs[:], gridSize) {
			return proto.Int32(gridSize)
		}
	}
	return nil
}

func matchesVisionTokenGrid(samples []*ypb.ModelVisionProbeSample, costs []int64, size int32) bool {
	cells := func(sample *ypb.ModelVisionProbeSample) int64 {
		return int64((sample.Width+size-1)/size) * int64((sample.Height+size-1)/size)
	}
	firstCells, firstCost := cells(samples[0]), costs[0]
	var tokensPerCell float64
	for i, sample := range samples[1:] {
		addedCells, addedTokens := cells(sample)-firstCells, costs[i+1]-firstCost
		if addedCells == 0 {
			if addedTokens != 0 {
				return false
			}
			continue
		}
		if addedTokens <= 0 {
			return false
		}
		if tokensPerCell == 0 {
			tokensPerCell = float64(addedTokens) / float64(addedCells)
		}
		// Some models weight patches and round the final token count.
		if math.Abs(float64(addedTokens)-tokensPerCell*float64(addedCells)) > 1 {
			return false
		}
	}
	return tokensPerCell > 0
}
