package yakgrpc

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yaklang/yaklang/common/ai"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	imagedraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type visionProbeChat func(string, ...aispec.AIConfigOption) (string, error)

func (s *Server) ProbeModelVision(ctx context.Context, req *ypb.ProbeModelVisionRequest) (*ypb.ProbeModelVisionResponse, error) {
	declared := ai.DiscoverModelImageInput(ctx, &ypb.AIModelConfig{Provider: req.GetConfig(), ModelName: req.GetModel()})
	return probeModelVision(ctx, req, ai.Chat, declared)
}

func probeModelVision(ctx context.Context, req *ypb.ProbeModelVisionRequest, chat visionProbeChat, declared *bool) (*ypb.ProbeModelVisionResponse, error) {
	if req.GetConfig() == nil || strings.TrimSpace(req.GetModel()) == "" || !ai.HaveAI(req.GetConfig().GetType()) {
		return nil, grpcstatus.Error(codes.InvalidArgument, "a supported provider and model are required")
	}
	timeout := 25 * time.Second
	if req.GetProfileImageInput() {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result := &ypb.ProbeModelVisionResponse{}
	var err error
	if declared != nil {
		result.SupportsImageInput, result.ImageInputStatus = declared, "declared"
	} else {
		result.SupportsImageInput, result.ImageInputSample, err = probeVisionRequest(ctx, req, chat, false)
		if err != nil {
			return nil, err
		}
		result.ImageInputStatus = result.ImageInputSample.GetStatus()
	}
	if result.SupportsImageInput != nil && !result.GetSupportsImageInput() {
		result.SupportsImageToolCalling = proto.Bool(false)
		result.ImageToolCallingStatus = "image_unsupported"
		if req.GetProfileImageInput() {
			result.ImageProfile = &ypb.ModelVisionImageProfile{Status: "image_unsupported"}
		}
		return result, nil
	}
	if result.SupportsImageInput == nil || ctx.Err() != nil {
		result.ImageToolCallingStatus = "unverified"
		if req.GetProfileImageInput() {
			result.ImageProfile = &ypb.ModelVisionImageProfile{Status: result.ImageInputStatus}
			if ctx.Err() != nil {
				result.ImageProfile.Status = "timeout"
			}
		}
		return result, nil
	}
	result.SupportsImageToolCalling, result.ImageToolCallingSample, err = probeVisionRequest(ctx, req, chat, true)
	if err != nil {
		return nil, err
	}
	result.ImageToolCallingStatus = result.ImageToolCallingSample.GetStatus()
	if req.GetProfileImageInput() {
		switch result.ImageToolCallingStatus {
		case "timeout", "rate_limited":
			result.ImageProfile = &ypb.ModelVisionImageProfile{Status: result.ImageToolCallingStatus}
		default:
			result.ImageProfile, err = measureVisionProfile(ctx, req, chat)
			if err != nil {
				return nil, err
			}
		}
	}
	return result, nil
}

const (
	visionProbeTool = "report_fixture_code"
	visionProbeMIME = "image/png"
)

type visionProbeMode int

const (
	visionProbeImage visionProbeMode = iota
	visionProbeImageWithTools
	visionProbeImageProfile
)

type visionProbeFixture struct {
	size   image.Point
	png    []byte
	answer string
}

func randomVisionProbeCode() (string, error) {
	number, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "", err
	}
	return fmt.Sprint(100000 + number.Int64()), nil
}

func probeVisionRequest(ctx context.Context, req *ypb.ProbeModelVisionRequest, chat visionProbeChat, tools bool) (*bool, *ypb.ModelVisionProbeSample, error) {
	code, err := randomVisionProbeCode()
	if err != nil {
		return nil, nil, err
	}
	size := image.Pt(420, 154)
	png, err := renderVisionProbeImage(code, size, 7)
	if err != nil {
		return nil, nil, err
	}
	mode := visionProbeImage
	if tools {
		mode = visionProbeImageWithTools
	}
	supported, sample := runVisionProbe(ctx, req, chat, visionProbeFixture{size: size, png: png, answer: code}, mode)
	return supported, sample, nil
}

func runVisionProbe(ctx context.Context, req *ypb.ProbeModelVisionRequest, chat visionProbeChat, fixture visionProbeFixture, mode visionProbeMode) (*bool, *ypb.ModelVisionProbeSample) {
	var mu sync.Mutex
	var response *ypb.ModelVisionProbeSample
	var providerError string
	var requestMatches bool
	var output, arguments strings.Builder
	var toolID, toolName string
	tools := mode == visionProbeImageWithTools
	profile := mode == visionProbeImageProfile
	prompt := "Read the six digits printed in the attached image. Reply with only those digits."
	if tools {
		prompt = "Read the six digits printed in the attached image. Call report_fixture_code with those digits as code."
	}
	options := aispec.BuildOptionsFromConfig(&ypb.AIModelConfig{Provider: req.GetConfig(), ModelName: req.GetModel()})
	options = append(options, aispec.WithContext(ctx), aispec.WithTimeout(12),
		aispec.WithDisableProviderFallback(true), aispec.WithMaxTokens(1024),
		aispec.WithEnableThinking(false),
		aispec.WithStreamHandler(func(r io.Reader) {
			text, _ := io.ReadAll(io.LimitReader(r, 8192))
			_, _ = io.Copy(io.Discard, r)
			mu.Lock()
			defer mu.Unlock()
			output.Write(text)
		}),
		aispec.WithReasonStreamHandler(func(r io.Reader) { _, _ = io.Copy(io.Discard, r) }),
	)
	var expectedImageURL string
	if len(fixture.png) > 0 {
		options = append(options, aispec.WithImageRaw(fixture.png))
		if profile {
			expectedImageURL = "data:" + visionProbeMIME + ";base64," + base64.StdEncoding.EncodeToString(fixture.png)
		}
	}
	if profile {
		prompt = "If an image is attached, read its six digits and reply with only those digits. If there is no image, reply NONE."
		content := []*aispec.ChatContent{aispec.NewUserChatContentText(prompt)}
		options = append(options, aispec.WithDisableStream(true), aispec.WithMaxTokens(64),
			aispec.WithRawMessages([]aispec.ChatDetail{aispec.NewUserChatDetailEx(content)}))
	}
	options = append(options, aispec.WithRawHTTPRequestResponseCallback(func(request, header, body []byte, usage *aispec.ChatUsage) {
		mu.Lock()
		defer mu.Unlock()
		_, requestBody := lowhttp.SplitHTTPHeadersAndBodyFromPacketView(request)
		parsed := gjson.ParseBytes(requestBody)
		apiType := ""
		if parsed.Get("messages").Exists() {
			apiType = string(aispec.ChatBaseInterfaceTypeChatCompletions)
		} else if parsed.Get("input").Exists() {
			apiType = string(aispec.ChatBaseInterfaceTypeResponses)
		}
		response = &ypb.ModelVisionProbeSample{
			HTTPStatusCode: int32(lowhttp.GetStatusCodeFromResponse(header)),
			APIType:        apiType,
			RequestBytes:   int64(len(requestBody)),
		}
		providerError = ""
		if response.HTTPStatusCode >= 400 {
			providerError = string(body)
			requestMatches = false
			return
		}
		response.ResponseModel = visionProbeResponseModel(body)
		if profile {
			requestMatches = matchesVisionProfileRequest(parsed, apiType, prompt, expectedImageURL)
		}
		readVisionProbeUsage(response, usage)
	}))
	if tools {
		options = append(options, aispec.WithToolChoice("auto"),
			aispec.WithTools([]aispec.Tool{{Type: "function", Function: aispec.ToolFunction{
				Name: visionProbeTool, Description: "Report the digits printed in the synthetic test image",
				Parameters: map[string]any{
					"type": "object", "properties": map[string]any{"code": map[string]any{"type": "string"}},
					"required": []string{"code"}, "additionalProperties": false,
				},
			}}}),
			aispec.WithToolCallCallback(func(calls []*aispec.ToolCall) {
				mu.Lock()
				defer mu.Unlock()
				for _, call := range calls {
					if call == nil || call.Index != 0 {
						continue
					}
					if call.ID != "" {
						toolID = call.ID
					}
					if call.Function.Name != "" {
						toolName = call.Function.Name
					}
					if arguments.Len() < 8192 {
						arguments.WriteString(call.Function.Arguments)
					}
				}
			}),
		)
	}
	result, err := chat(prompt, options...)
	mu.Lock()
	defer mu.Unlock()
	if response == nil {
		response = &ypb.ModelVisionProbeSample{}
	}
	sample := response
	sample.Width, sample.Height = int32(fixture.size.X), int32(fixture.size.Y)
	if len(fixture.png) > 0 {
		sample.MIMEType = visionProbeMIME
		sample.ImageBytes = int64(len(fixture.png))
	}
	finish := func(supported *bool, status string) (*bool, *ypb.ModelVisionProbeSample) {
		sample.Status = status
		return supported, sample
	}
	if ctx.Err() != nil {
		return finish(nil, "timeout")
	}
	statusCode := sample.HTTPStatusCode
	if statusCode == 429 {
		return finish(nil, "rate_limited")
	}
	if statusCode == 400 || statusCode == 422 {
		upstream := fmt.Errorf("HTTP %d: %s", statusCode, providerError)
		if aispec.IsUnsupportedImageInput(upstream) {
			return finish(proto.Bool(false), "image_unsupported")
		}
		message := strings.ToLower(providerError)
		if tools && (strings.Contains(message, "does not support tools") || strings.Contains(message, "does not support tool calling") || strings.Contains(message, "tools are not supported")) {
			return finish(proto.Bool(false), "tools_unsupported")
		}
	}
	if aispec.IsUnsupportedImageInput(err) {
		return finish(proto.Bool(false), "image_unsupported")
	}
	if err != nil || statusCode >= 400 {
		return finish(nil, "request_failed")
	}
	if profile && !requestMatches {
		return finish(nil, "request_shape_unknown")
	}
	if tools {
		var params struct {
			Code string `json:"code"`
		}
		if toolID != "" && toolName == visionProbeTool && json.Unmarshal([]byte(arguments.String()), &params) == nil && params.Code == fixture.answer {
			return finish(proto.Bool(true), "verified")
		}
	} else {
		if output.Len() > 0 {
			result = output.String()
		}
		if strings.TrimSpace(result) == fixture.answer {
			return finish(proto.Bool(true), "verified")
		}
	}
	return finish(nil, "unexpected_output")
}

func readVisionProbeUsage(sample *ypb.ModelVisionProbeSample, usage *aispec.ChatUsage) {
	if usage == nil {
		return
	}
	if usage.HasPromptTokens() && usage.PromptTokens >= 0 {
		sample.InputTokens = proto.Int64(int64(usage.PromptTokens))
	}
	details := usage.PromptTokensDetails
	if details.HasImageTokens() && details.ImageTokens >= 0 {
		sample.ImageTokens = proto.Int64(int64(details.ImageTokens))
	}
	if details.HasCachedTokens() && details.CachedTokens >= 0 {
		sample.CachedInputTokens = proto.Int64(int64(details.CachedTokens))
	}
}

func visionProbeResponseModel(body []byte) string {
	payload := gjson.ParseBytes(body)
	if model := payload.Get("model").String(); model != "" {
		return model
	}
	if model := payload.Get("response.model").String(); model != "" {
		return model
	}
	for _, line := range bytes.Split(body, []byte{'\n'}) {
		if data, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:")); ok {
			event := gjson.ParseBytes(data)
			if model := event.Get("model").String(); model != "" {
				return model
			}
			if model := event.Get("response.model").String(); model != "" {
				return model
			}
		}
	}
	return ""
}

func renderVisionProbeImage(code string, size image.Point, textScale int) ([]byte, error) {
	glyphs := image.NewRGBA(image.Rect(0, 0, 60, 22))
	draw.Draw(glyphs, glyphs.Bounds(), image.White, image.Point{}, draw.Src)
	label := font.Drawer{Dst: glyphs, Src: image.Black, Face: basicfont.Face7x13, Dot: fixed.P(9, 16)}
	label.DrawString(code)
	frame := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(frame, frame.Bounds(), image.White, image.Point{}, draw.Src)
	textSize := glyphs.Bounds().Size().Mul(textScale)
	origin := size.Sub(textSize).Div(2)
	imagedraw.NearestNeighbor.Scale(frame, image.Rectangle{Min: origin, Max: origin.Add(textSize)}, glyphs, glyphs.Bounds(), draw.Src, nil)
	var pngBytes bytes.Buffer
	err := png.Encode(&pngBytes, frame)
	return pngBytes.Bytes(), err
}
