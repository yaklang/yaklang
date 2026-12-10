package reactloops

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/mock"
	"github.com/yaklang/yaklang/common/ai/aid/aimedia"
	"github.com/yaklang/yaklang/common/ai/aid/aiprojection"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

func imageFixture(t *testing.T, n int) *aimedia.Image {
	t.Helper()
	pixels := image.NewRGBA(image.Rect(0, 0, 1024, 512))
	pixels.Set(1, 1, color.RGBA{R: uint8(n + 1), A: 255})
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, pixels))
	img, err := aimedia.FromBytes(context.Background(), b.Bytes(), "image/png")
	require.NoError(t, err)
	return img
}

func imageTestLoop(t *testing.T, policy *ypb.AIImageInputConfig, options ...aicommon.ConfigOption) (*ReActLoop, *aicommon.Config) {
	t.Helper()
	ctx := context.Background()
	opts := []aicommon.ConfigOption{aicommon.WithDisableAutoSkills(true), aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithWorkdir(t.TempDir()), aicommon.WithImageInput(policy), aicommon.WithAIAutoRetry(1), aicommon.WithAITransactionAutoRetry(1),
		aicommon.WithAICallback(func(aicommon.AICallerConfigIf, *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			return nil, fmt.Errorf("unexpected main-model call")
		})}
	opts = append(opts, options...)
	cfg := aicommon.NewConfig(ctx, opts...)
	loop := makeSchemaStabilityTestLoop(cfg)
	inv := mock.NewMockInvoker(ctx)
	inv.SetConfig(cfg)
	loop.invoker = inv
	loop.SetCurrentTask(mock.NewMockStatefulTask(ctx, "turn-1", "check if the dialog opened"))
	return loop, cfg
}

func buildImagePrompt(t *testing.T, loop *ReActLoop) *LoopPromptAssemblyResult {
	t.Helper()
	input := loop.captureLoopPromptBuildInput("image-test", "check if the dialog opened", "", nil, "", &LoopActionHandlerOperator{})
	result, err := loop.generateLoopPromptFromInput(input)
	require.NoError(t, err)
	loop.promptMode = result.Mode
	return result
}

func TestNativeImagesFollowTimelineNotResourceCatalogue(t *testing.T) {
	ctx := context.Background()
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native"})
	catalog, err := cfg.GetImageCatalog()
	require.NoError(t, err)
	archived, err := catalog.Register(ctx, "old-capture", imageFixture(t, 0))
	require.NoError(t, err)
	current, err := catalog.Register(ctx, "current-capture", imageFixture(t, 1))
	require.NoError(t, err)
	id := cfg.AcquireId()
	cfg.Timeline.PushTextWithImages(id, "[screenshot]: the current dialog", current.Image)
	result := buildImagePrompt(t, loop)
	require.Len(t, result.Images, 1)
	require.Equal(t, id, result.Images[0].TimelineItemID)
	require.Contains(t, result.Prompt, current.Image.ID)
	require.NotContains(t, result.Prompt, archived.Image.ID)
	req := aicommon.NewAIRequest(result.Prompt, loop.imageRequestOptions()...)
	require.Len(t, req.GetImageList(), 1)
	require.NoError(t, req.CheckImageBudget())
	cfg.Timeline.SoftDelete(id)
	result = buildImagePrompt(t, loop)
	require.Empty(t, result.Images)
	require.Empty(t, loop.imageRequestOptions())
	require.Len(t, catalog.Snapshot(), 2, "removing context must not delete retained resources")
}

func TestNativeImagesKeepOrderAndDoNotUseSeparateActiveSlots(t *testing.T) {
	ctx := context.Background()
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native", MaxActiveImages: 1})
	for n := 1; n <= 3; n++ {
		img := imageFixture(t, n)
		img.Source = aimedia.Source{Kind: "tool", ToolCallID: fmt.Sprintf("capture-%d", n)}
		cfg.Timeline.PushToolResult(&aitool.ToolResult{ID: cfg.AcquireId(), Name: "screenshot", ToolCallID: img.Source.ToolCallID, Success: true, Images: []*aimedia.Image{img}})
	}
	result := buildImagePrompt(t, loop)
	require.Len(t, loop.imagePrompt.inputs, 3)
	for i, ref := range result.Images {
		require.Equal(t, fmt.Sprintf("capture-%d", i+1), ref.Image.Source.ToolCallID)
	}
	first, err := loop.prepareImages(ctx, result.Images[:1], "", nil)
	require.NoError(t, err)
	duplicate, err := loop.prepareImages(ctx, append(result.Images[:1:1], result.Images[0]), "", nil)
	require.NoError(t, err)
	require.Len(t, duplicate.inputs, 1)
	require.Equal(t, first.imageTokens, duplicate.imageTokens)
}

func TestPassiveVisionWritesTimelineAndPromptBuildMakesNoModelCalls(t *testing.T) {
	ctx := context.Background()
	calls := 0
	vision := func(c aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
		calls++
		require.Len(t, req.GetImageList(), 1)
		require.Contains(t, req.GetPrompt(), "check if the dialog opened")
		resp := aicommon.NewAIResponse(c)
		resp.EmitOutputStream(strings.NewReader("Visible fact: the settings dialog is open; save success is not visible."))
		resp.Close()
		return resp, nil
	}
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "auto"}, aicommon.WithVisionPriorityAICallback(vision))
	tool := &aitool.ToolResult{ID: cfg.AcquireId(), Name: "screenshot", ToolCallID: "screen-1", Success: true, Images: []*aimedia.Image{imageFixture(t, 1)}}
	cfg.Timeline.PushToolResult(tool)
	require.NoError(t, loop.ObserveToolImages(ctx, tool, "check if the dialog opened"))
	require.Equal(t, 1, calls)
	require.Contains(t, cfg.Timeline.DumpForPrompt(), "settings dialog is open")
	require.NoError(t, loop.ObserveToolImages(ctx, tool, "check if the dialog opened"))
	require.Equal(t, 1, calls, "replayed ingress is not analyzed twice")
	for range 2 {
		result := buildImagePrompt(t, loop)
		require.Contains(t, result.Prompt, "settings dialog is open")
		require.Empty(t, loop.imageRequestOptions())
	}
	require.Equal(t, 1, calls, "prompt assembly must never call vision")
}

func TestActiveVisionAnalyzesNewQuestionsAndNativeInspectCreatesContext(t *testing.T) {
	ctx := context.Background()
	calls := 0
	vision := func(c aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
		calls++
		require.Contains(t, req.GetPrompt(), fmt.Sprintf("question-%d", calls))
		resp := aicommon.NewAIResponse(c)
		resp.EmitOutputStream(strings.NewReader(fmt.Sprintf("visible answer-%d", calls)))
		resp.Close()
		return resp, nil
	}
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native"}, aicommon.WithVisionPriorityAICallback(vision))
	catalog, err := cfg.GetImageCatalog()
	require.NoError(t, err)
	ref, err := catalog.Register(ctx, "screen", imageFixture(t, 2))
	require.NoError(t, err)
	for i := 1; i <= 2; i++ {
		action, err := aicommon.ExtractAction(fmt.Sprintf(`{"@action":"analyze_image","image_id":%q,"question":"question-%d"}`, ref.ID, i), "analyze_image")
		require.NoError(t, err)
		op := NewActionHandlerOperator(loop.GetCurrentTask())
		loopAction_AnalyzeImage.ActionHandler(loop, action, op)
		require.True(t, op.IsContinued())
		require.NotContains(t, op.GetFeedback().String(), "could not")
	}
	require.Equal(t, 2, calls)
	require.Contains(t, cfg.Timeline.DumpForPrompt(), "answer-1")
	require.Contains(t, cfg.Timeline.DumpForPrompt(), "answer-2")
	require.Empty(t, buildImagePrompt(t, loop).Images, "vision text does not attach pixels to the main model")
	action, err := aicommon.ExtractAction(fmt.Sprintf(`{"@action":"inspect_image","image_id":%q,"x":0,"y":0,"width":256,"height":128}`, ref.ID), "inspect_image")
	require.NoError(t, err)
	op := NewActionHandlerOperator(loop.GetCurrentTask())
	loopAction_InspectImage.ActionHandler(loop, action, op)
	require.NotContains(t, op.GetFeedback().String(), "could not")
	result := buildImagePrompt(t, loop)
	require.Len(t, result.Images, 1)
	require.Equal(t, 256, result.Images[0].Image.Width)
	require.Equal(t, ref.Image.ID, result.Images[0].Image.Source.OriginalImageID)
	require.Equal(t, 2, calls, "native inspect does not call vision")
}

func TestVisionFailureIsRecordedAsFailureNotSuccessfulObservation(t *testing.T) {
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "describe"}, aicommon.WithVisionPriorityAICallback(func(aicommon.AICallerConfigIf, *aicommon.AIRequest) (*aicommon.AIResponse, error) {
		return nil, fmt.Errorf("vision unavailable")
	}))
	result := &aitool.ToolResult{ID: cfg.AcquireId(), Name: "screenshot", ToolCallID: "bad-screen", Success: true, Images: []*aimedia.Image{imageFixture(t, 1)}}
	cfg.Timeline.PushToolResult(result)
	require.ErrorContains(t, loop.ObserveToolImages(context.Background(), result, "check result"), "unavailable")
	prompt := buildImagePrompt(t, loop)
	require.Contains(t, prompt.Prompt, "NOT been understood")
	require.Contains(t, prompt.Prompt, "vision unavailable")
	require.Empty(t, loop.imageRequestOptions())
}

type duplicateMarkerInvoker struct {
	aicommon.AIInvokeRuntime
	image *aimedia.Image
}

func (i duplicateMarkerInvoker) AssembleLoopPrompt(tools []*aitool.Tool, input *aicommon.LoopPromptAssemblyInput) (*aicommon.LoopPromptAssemblyResult, error) {
	result, err := i.AIInvokeRuntime.AssembleLoopPrompt(tools, input)
	if err != nil {
		return nil, err
	}
	// Exercise the prompt-assembly dedupe path with two visible references to
	// the same image, as if two Timeline items carried the same resource.
	result.Prompt += "\n" + aiprojection.ImageMarker(i.image.ID) + "\n" + aiprojection.ImageMarker(i.image.ID)
	result.Images = []aicommon.PromptImage{
		{TimelineItemID: 1, Image: i.image},
		{TimelineItemID: 2, Image: i.image},
	}
	return result, nil
}

func TestPromptAssemblyDedupesDuplicateImageMarkers(t *testing.T) {
	loop, _ := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native"})
	img := imageFixture(t, 1)
	loop.invoker = duplicateMarkerInvoker{AIInvokeRuntime: loop.invoker, image: img}

	result := buildImagePrompt(t, loop)
	require.Len(t, loop.imagePrompt.inputs, 1)
	require.Len(t, loop.imagePrompt.references, 2)
	require.Equal(t, 1, strings.Count(result.Prompt, aiprojection.ImageMarker(img.ID)))
	require.Contains(t, result.Prompt, "[image already attached earlier: "+img.ID+"]")

	expanded := aiprojection.ExpandImageMarkers(result.Prompt, aiprojection.LookupWireImage)
	parts, ok := expanded.([]*aispec.ChatContent)
	require.True(t, ok)
	imageParts := 0
	for _, part := range parts {
		if part.Type == "image_url" {
			imageParts++
		}
	}
	require.Equal(t, 1, imageParts)
}

func TestDuplicateTimelineImageIsChargedAndExpandedOnce(t *testing.T) {
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native"})
	img := imageFixture(t, 1)
	cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "[first] same screenshot", img)
	cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "[second] same screenshot", img)

	view := aicommon.RenderTimelineFrozenOpenWithOptions(cfg.Timeline, aicommon.TimelinePromptOptions{ImageMarkers: true})
	marker := aiprojection.ImageMarker(img.ID)
	require.Equal(t, 2, strings.Count(view.PromptText(), marker), "both Timeline references must be visible to the image marker layer")

	snapshot, err := loop.prepareImages(context.Background(), view.Images, view.PromptText(), nil)
	require.NoError(t, err)
	require.NotNil(t, snapshot)
	require.Len(t, snapshot.inputs, 1, "the same derived image is sent once")
	require.Len(t, snapshot.references, 2, "both Timeline references remain observable")
	require.Equal(t, 1, strings.Count(snapshot.caption, "Attached image 1:"), "the first reference must be attached with its number")
	require.NotContains(t, snapshot.caption, "Attached image 0:")
	require.Contains(t, snapshot.caption, fmt.Sprintf("Image 1 is also referenced at timeline_item=%d", view.Images[1].TimelineItemID))

	projectedPrompt := aiprojection.DedupeImageMarkers(aiprojection.PruneImageMarkers(view.PromptText(), snapshot.selectedImageIDs))
	require.Equal(t, 1, strings.Count(projectedPrompt, marker))
	require.Contains(t, projectedPrompt, "[image already attached earlier: "+img.ID+"]")

	expanded := aiprojection.ExpandImageMarkers(projectedPrompt, aiprojection.LookupWireImage)
	parts, ok := expanded.([]*aispec.ChatContent)
	require.True(t, ok)
	imageParts := 0
	for _, part := range parts {
		if part.Type == "image_url" {
			imageParts++
		}
	}
	require.Equal(t, len(snapshot.inputs), imageParts, "projection must emit exactly the images charged by prepareImages")
}

func TestImageCompressionUsesTimelineAndDoesNotResurrectSummarizedImages(t *testing.T) {
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native", VisualTokenLimit: 1})
	cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "[screenshot]: inspect this image", imageFixture(t, 3))
	loop.actions.Set(aicommon.ContextCompressionAction, loopAction_CompressContext)
	result := buildImagePrompt(t, loop)
	require.Equal(t, aicommon.LoopPromptModeCompressContext, result.Mode)
	require.NotEmpty(t, loop.imageRequestOptions(), "multimodal compression can see the evidence it summarizes")
	_, err := cfg.Timeline.ApplyCompressionSelection(&aicommon.TimelineCompressionSelection{Summary: "The screenshot showed the dialog; source image is retained as a resource."}, "")
	require.NoError(t, err)
	result = buildImagePrompt(t, loop)
	require.Equal(t, aicommon.LoopPromptModeNormal, result.Mode)
	require.Empty(t, result.Images)
	require.Empty(t, loop.imageRequestOptions())
	require.Contains(t, result.Prompt, "screenshot showed the dialog")
}

func TestImageByteOverflowUsesBoundedCompressionRequest(t *testing.T) {
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native"})
	loop.actions.Set(aicommon.ContextCompressionAction, loopAction_CompressContext)
	cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "first screenshot", imageFixture(t, 0))
	first := buildImagePrompt(t, loop)
	policy := cfg.GetImageInputConfig()
	policy.MaxRequestBytes = int64(len(first.Prompt)) + 48*1024
	require.NoError(t, aicommon.WithImageInput(policy)(cfg))
	var latest *aimedia.Image
	for i := 1; i <= 40; i++ {
		latest = imageFixture(t, i)
		cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "later screenshot", latest)
	}
	result := buildImagePrompt(t, loop)
	require.Equal(t, aicommon.LoopPromptModeCompressContext, result.Mode)
	require.Positive(t, loop.imagePrompt.omitted)
	require.NotEmpty(t, result.Images)
	require.Equal(t, latest.ID, result.Images[len(result.Images)-1].Image.ID)
	require.Contains(t, result.Prompt, "did not fit the request byte budget")
	require.Equal(t, result.Images, loop.imagePrompt.references)
	req := aicommon.NewAIRequest(result.Prompt, loop.imageRequestOptions()...)
	require.Len(t, req.GetImageList(), len(result.Images))
	require.NoError(t, req.CheckImageBudget())
	_, err := cfg.Timeline.ApplyCompressionSelection(&aicommon.TimelineCompressionSelection{Summary: "Older screenshot history summarized."}, "")
	require.NoError(t, err)
	result = buildImagePrompt(t, loop)
	require.Equal(t, aicommon.LoopPromptModeNormal, result.Mode)
	require.Contains(t, result.Prompt, "Older screenshot history summarized")
}

type longImageCompressionGuideInvoker struct {
	aicommon.AIInvokeRuntime
}

func (i longImageCompressionGuideInvoker) AssembleLoopPrompt(tools []*aitool.Tool, input *aicommon.LoopPromptAssemblyInput) (*aicommon.LoopPromptAssemblyResult, error) {
	result, err := i.AIInvokeRuntime.AssembleLoopPrompt(tools, input)
	if err == nil && input.PromptMode == aicommon.LoopPromptModeCompressContext {
		result.Prompt += strings.Repeat("compression guide ", 4096)
		result.Images = result.Images[:1]
	}
	return result, err
}

func TestImageCompressionFallbackKeepsOrdinaryTextAndImagesTogether(t *testing.T) {
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native"})
	loop.actions.Set(aicommon.ContextCompressionAction, loopAction_CompressContext)
	loop.invoker = longImageCompressionGuideInvoker{AIInvokeRuntime: loop.invoker}
	cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "first screenshot", imageFixture(t, 1))
	latest := imageFixture(t, 2)
	cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "latest screenshot", latest)
	normal := buildImagePrompt(t, loop)
	policy := cfg.GetImageInputConfig()
	policy.MaxRequestBytes = int64(len(normal.Prompt)) + loop.imagePrompt.imageBytes + 4096
	require.NoError(t, aicommon.WithImageInput(policy)(cfg))
	input := loop.captureLoopPromptBuildInput("image-test", "check if the dialog opened", "", nil, "", &LoopActionHandlerOperator{})
	input.overflowCompression = true
	result, err := loop.generateLoopPromptFromInput(input)
	require.NoError(t, err)
	require.Equal(t, aicommon.LoopPromptModeNormal, result.Mode)
	require.Len(t, result.Images, 2)
	require.Contains(t, result.Prompt, latest.ID)
	require.Equal(t, result.Images, loop.imagePrompt.references)
	req := aicommon.NewAIRequest(result.Prompt, loop.imageRequestOptions()...)
	require.Len(t, req.GetImageList(), 2)
	require.NoError(t, req.CheckImageBudget())
}

func TestImageCompressionKeepsLatestFailedToolResult(t *testing.T) {
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native", MaxRequestBytes: 4096})
	loop.actions.Set(aicommon.ContextCompressionAction, loopAction_CompressContext)
	cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "older screenshot", imageFixture(t, 1))
	failedID := cfg.AcquireId()
	cfg.Timeline.PushToolResult(&aitool.ToolResult{
		ID: failedID, Name: "click", ToolCallID: "failed-click", Success: false,
		Error: "view changed; resume_from 42", Images: []*aimedia.Image{imageFixture(t, 2)},
	})
	result := buildImagePrompt(t, loop)
	require.Equal(t, aicommon.LoopPromptModeCompressContext, result.Mode)
	require.Empty(t, loop.imagePrompt.inputs)
	require.Equal(t, failedID, loop.imagePrompt.recoveryItemID)
	action := aicommon.NewSimpleAction(aicommon.ContextCompressionAction, aitool.InvokeParams{"summary": "Previous screenshots summarized."})
	selection, err := loop.prepareContextCompression(action)
	require.NoError(t, err)
	require.Contains(t, selection.RetainedIDs, failedID)
	_, err = cfg.Timeline.ApplyCompressionSelection(selection, result.Prompt)
	require.NoError(t, err)
	postCompression := aicommon.RenderTimelineFrozenOpen(cfg.Timeline)
	require.Len(t, postCompression.Images, 1)
	require.Equal(t, failedID, postCompression.Images[0].TimelineItemID)
	require.Contains(t, postCompression.PromptText(), "resume_from 42")
}

func TestImageAttachmentPersistsResourceAndReportsMissingOriginal(t *testing.T) {
	ctx := context.Background()
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native", MaxLongEdge: 512})
	img := imageFixture(t, 1)
	raw, err := img.Bytes(ctx)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "upload.png")
	require.NoError(t, os.WriteFile(path, raw, 0o600))
	require.NoError(t, loop.AddImageAttachment(ctx, path))
	require.NoError(t, os.Remove(path))
	result := buildImagePrompt(t, loop)
	require.Len(t, result.Images, 1)
	decoded, _, err := image.Decode(bytes.NewReader(loop.imagePrompt.inputs[0].Data))
	require.NoError(t, err)
	require.Equal(t, 512, decoded.Bounds().Dx())
	catalog, err := cfg.GetImageCatalog()
	require.NoError(t, err)
	require.Equal(t, 1024, catalog.Snapshot()[0].Image.Width)
	require.NoError(t, os.Remove(catalog.Snapshot()[0].Image.Path))
	_, err = loop.prepareImages(ctx, result.Images, "", nil)
	require.ErrorContains(t, err, "cannot load image")
}

func TestBothActionProtocolsCarryRequestLocalImages(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprint(native), func(t *testing.T) {
			loop := newCallAILoopTransactionTestLoop(t, native, func(req *aicommon.AIRequest, cfg *aispec.AIConfig) (*aicommon.AIResponse, error) {
				require.Len(t, req.GetImageList(), 1)
				require.Equal(t, []byte("request-image-bytes"), req.GetImageList()[0].Data)
				resp := aicommon.NewAIResponse(nil)
				if native {
					cfg.ToolCallCallback([]*aispec.ToolCall{{Index: 0, ID: "observe-1", Type: "function", Function: aispec.FuncReturn{Name: "observe", Arguments: `{}`}}})
					cfg.FinishReasonCallback("tool_calls", nil)
				} else {
					resp.EmitOutputStream(strings.NewReader(`{"@action":"observe"}`))
				}
				resp.Close()
				return resp, nil
			})
			loop.imagePrompt = &imagePromptSnapshot{inputs: []*aicommon.ImageData{{Data: []byte("request-image-bytes")}}, inputLimit: 100000, maxBytes: 1000000, reserve: 1000}
			loop.actions.Set("observe", &LoopAction{ActionType: "observe"})
			calls, _, _, err := loop.callAILoopTransaction(&sync.WaitGroup{}, "prompt", "nonce", nil, func(a, b io.Reader) { _, _ = io.Copy(io.Discard, a); _, _ = io.Copy(io.Discard, b) }, func(_, _ string, a, b io.Reader) { _, _ = io.Copy(io.Discard, a); _, _ = io.Copy(io.Discard, b) })
			require.NoError(t, err)
			require.Len(t, calls, 1)
		})
	}
}

func TestImageAutoFallbackRecordsVisionInTimelineOnlyForExplicitRejection(t *testing.T) {
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "auto", MainModelSupportsImages: proto.Bool(true)}, aicommon.WithVisionPriorityAICallback(func(c aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
		resp := aicommon.NewAIResponse(c)
		resp.EmitOutputStream(strings.NewReader("Visible fallback observation."))
		resp.Close()
		return resp, nil
	}))
	cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "[screenshot]:", imageFixture(t, 1))
	buildImagePrompt(t, loop)
	require.False(t, loop.fallbackImageRoute(fmt.Errorf("AI provider returned HTTP 401: does not support image input")))
	require.False(t, loop.fallbackImageRoute(fmt.Errorf("AI provider returned HTTP 400: bad argument")))
	require.True(t, loop.fallbackImageRoute(fmt.Errorf("AI provider returned HTTP 400: this model does not support image input")))
	result := buildImagePrompt(t, loop)
	require.Contains(t, result.Prompt, "Visible fallback observation")
	require.Empty(t, loop.imageRequestOptions())
	require.NoError(t, aicommon.WithImageInputMode("native")(cfg))
	buildImagePrompt(t, loop)
	require.NotEmpty(t, loop.imageRequestOptions())
}

type imageAppendDuringAssemblyInvoker struct {
	*mock.MockInvoker
	config *aicommon.Config
	image  *aimedia.Image
}

func (i *imageAppendDuringAssemblyInvoker) AssembleLoopPrompt(tools []*aitool.Tool, input *aicommon.LoopPromptAssemblyInput) (*aicommon.LoopPromptAssemblyResult, error) {
	result, err := i.MockInvoker.AssembleLoopPrompt(tools, input)
	if err == nil {
		i.config.Timeline.PushTextWithImages(i.config.AcquireId(), "[screenshot]: late tool result", i.image)
	}
	return result, err
}

func TestNativeImagesAreCapturedWithTextBeforeLaterToolCompletions(t *testing.T) {
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native"})
	first, later := imageFixture(t, 1), imageFixture(t, 2)
	cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "[screenshot]: first result", first)
	inv := mock.NewMockInvoker(context.Background())
	inv.SetConfig(cfg)
	loop.invoker = &imageAppendDuringAssemblyInvoker{MockInvoker: inv, config: cfg, image: later}
	result := buildImagePrompt(t, loop)
	require.Len(t, aicommon.RenderTimelineFrozenOpen(cfg.Timeline).Images, 2)
	require.Len(t, result.Images, 1)
	require.Len(t, loop.imagePrompt.inputs, 1)
	require.Equal(t, first.ID, result.Images[0].Image.ID)
	require.NotContains(t, result.Prompt, later.ID)
}

func TestImageRequestLimitsWhenNoImagesFit(t *testing.T) {
	loop, _ := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native", MaxRequestBytes: 2048})
	prompt := strings.Repeat("a", 4096)
	snapshot, err := loop.prepareImages(context.Background(), []aicommon.PromptImage{{Image: imageFixture(t, 0)}}, prompt, nil)
	require.NoError(t, err)
	require.NotNil(t, snapshot)
	require.Empty(t, snapshot.inputs)

	loop.imagePrompt = snapshot
	req := aicommon.NewAIRequest(prompt, loop.imageRequestOptions()...)
	require.Empty(t, req.GetImageList())
	require.ErrorIs(t, req.CheckImageBudget(), aispec.ErrRequestSizeLimit)
	require.EqualValues(t, 2048, aispec.NewDefaultAIConfig(req.GetExtraSpecOpts()...).RequestByteLimit)
}

func TestSubAgentImageCatalogAfterSessionRestore(t *testing.T) {
	ctx := context.Background()
	parentOptions := []aicommon.ConfigOption{
		aicommon.WithWorkdir(t.TempDir()), aicommon.WithPersistentSessionId("parent-session"),
		aicommon.WithDisableAutoSkills(true), aicommon.WithDisableCreateDBRuntime(true),
	}
	original := aicommon.NewConfig(ctx, parentOptions...)
	store, err := original.GetImageCatalog()
	require.NoError(t, err)
	item, err := store.Register(ctx, "parent-capture", imageFixture(t, 0))
	require.NoError(t, err)

	parent := aicommon.NewConfig(ctx, parentOptions...)
	full := aicommon.NewConfig(ctx, snapshotSubAgentConfig(parent, SubAgentContextFork)...)
	require.True(t, full.HasImageResources())
	fullStore, err := full.GetImageCatalog()
	require.NoError(t, err)
	require.Equal(t, "parent-session", fullStore.Owner())
	require.Len(t, fullStore.Snapshot(), 1)
	require.Equal(t, item.ID, fullStore.Snapshot()[0].ID)

	task := aicommon.NewConfig(ctx, snapshotSubAgentConfig(parent, SubAgentContextTaskOnly)...)
	require.Empty(t, task.PersistentSessionId)
	require.False(t, task.HasImageResources())
	taskStore, err := task.GetImageCatalog()
	require.NoError(t, err)
	require.Empty(t, taskStore.Snapshot())
	_, err = taskStore.Register(ctx, "child-capture", imageFixture(t, 1))
	require.NoError(t, err)
	reopened, err := aimedia.OpenCatalog(aicommon.ImageCatalogDirectory(parent.Workdir, task.ImageScope()))
	require.NoError(t, err)
	require.Equal(t, "parent-session", reopened.Owner())
	require.Len(t, reopened.Snapshot(), 1)
}

func TestPrepareImagesUsesResolvedEstimatorAndReportsUsage(t *testing.T) {
	var usageEvents []*schema.AiOutputEvent
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native"},
		aicommon.WithEventHandler(func(event *schema.AiOutputEvent) {
			if event.Type == schema.EVENT_TYPE_STRUCTURED && event.NodeId == "image_context" &&
				bytes.Contains(event.Content, []byte(`"state":"usage"`)) {
				usageEvents = append(usageEvents, event)
			}
		}))
	loop.requestAIBinding = &aicommon.PrimaryAICallbackBinding{
		ModelConfig: &ypb.AIModelConfig{
			ModelName: "org/GLM-5.3-Flash",
			Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai"},
		},
	}
	img := imageFixture(t, 1)
	cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "[screenshot]: current dialog", img)
	view := aicommon.RenderTimelineFrozenOpenWithOptions(cfg.Timeline, aicommon.TimelinePromptOptions{ImageMarkers: true})

	snapshot, err := loop.prepareImages(context.Background(), view.Images, view.PromptText(), nil)
	require.NoError(t, err)
	require.NotNil(t, snapshot)
	require.Equal(t, aimedia.EstimatorGrid28, snapshot.estimator)
	require.Equal(t, "profile", snapshot.estimatorSource)
	require.Equal(t, "zhipu", snapshot.estimatorVendor)
	require.EqualValues(t, 705, snapshot.imageTokens, "1024x512 on the measured grid28 profile")

	loop.imagePrompt = snapshot
	resp := aicommon.NewAIResponse(nil)
	defer resp.Close()
	loop.recordImageUsage(resp)
	resp.SetUsageInfo(&aispec.ChatUsage{PromptTokens: 900})
	require.Len(t, usageEvents, 1)
	require.Equal(t, "grid28", usageEvents[0].GetContentJSONPath("$.image_token_estimator"))
	require.Equal(t, "profile", usageEvents[0].GetContentJSONPath("$.estimator_source"))
	require.Equal(t, "zhipu", usageEvents[0].GetContentJSONPath("$.estimator_vendor"))
	require.Equal(t, "705", usageEvents[0].GetContentJSONPath("$.image_tokens_estimated"))
	require.Equal(t, "900", usageEvents[0].GetContentJSONPath("$.actual_input_tokens"))
	require.Equal(t, "1", usageEvents[0].GetContentJSONPath("$.attached_images"))
}

func imageNoiseFixture(t *testing.T, width, height int) *aimedia.Image {
	t.Helper()
	pixels := image.NewRGBA(image.Rect(0, 0, width, height))
	rng := rand.New(rand.NewSource(int64(width*1000 + height)))
	_, err := rng.Read(pixels.Pix)
	require.NoError(t, err)
	var raw bytes.Buffer
	require.NoError(t, png.Encode(&raw, pixels))
	img, err := aimedia.FromBytes(context.Background(), raw.Bytes(), "image/png")
	require.NoError(t, err)
	return img
}

func TestPrepareImagesDerivesSmallerViewAndRetainsOriginal(t *testing.T) {
	ctx := context.Background()
	loop, cfg := imageTestLoop(t, &ypb.AIImageInputConfig{Mode: "native"})
	catalog, err := cfg.GetImageCatalog()
	require.NoError(t, err)
	original, err := catalog.Register(ctx, "large-capture", imageNoiseFixture(t, 1600, 1200))
	require.NoError(t, err)
	originalRaw, err := original.Image.Bytes(ctx)
	require.NoError(t, err)
	cfg.Timeline.PushTextWithImages(cfg.AcquireId(), "[screenshot]: large capture", original.Image)
	view := aicommon.RenderTimelineFrozenOpenWithOptions(cfg.Timeline, aicommon.TimelinePromptOptions{ImageMarkers: true})

	snapshot, err := loop.prepareImages(ctx, view.Images, view.PromptText(), nil)
	require.NoError(t, err)
	require.NotNil(t, snapshot)
	require.Len(t, snapshot.inputs, 1)
	require.Less(t, snapshot.imageBytes, int64(4*((len(originalRaw)+2)/3)), "the delivered image must be smaller than the original")
	require.LessOrEqual(t, snapshot.imageBytes, int64(4*((aimedia.DefaultDeliveryMaxBytes+2)/3))+1024)

	decoded, _, err := image.Decode(bytes.NewReader(snapshot.inputs[0].Data))
	require.NoError(t, err)
	require.LessOrEqual(t, max(decoded.Bounds().Dx(), decoded.Bounds().Dy()), 1536)
	require.Equal(t, 1600, catalog.Snapshot()[0].Image.Width)
	require.Equal(t, 1200, catalog.Snapshot()[0].Image.Height)
	retained, err := catalog.Snapshot()[0].Image.Bytes(ctx)
	require.NoError(t, err)
	require.Equal(t, originalRaw, retained, "prepareImages must never mutate the retained original")

	loop.actions.Set(aicommon.ContextCompressionAction, loopAction_CompressContext)
	result := buildImagePrompt(t, loop)
	require.Equal(t, aicommon.LoopPromptModeNormal, result.Mode, "image-level compression must not trigger prompt/Timeline compression")
	require.NotNil(t, loop.imagePrompt)
	require.Len(t, loop.imagePrompt.inputs, 1)
}
