package reactloops

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/mock"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

type timelineWritingInvoker struct {
	*mock.MockInvoker
	browserBindings []aicommon.AttachedBrowserBinding
}

func (i *timelineWritingInvoker) AddToTimeline(entry, content string) {
	provider, ok := i.GetConfig().(interface {
		GetTimeline() *aicommon.Timeline
	})
	if !ok || provider.GetTimeline() == nil {
		return
	}
	provider.GetTimeline().PushText(i.GetConfig().AcquireId(), "[%s]:\n%s", entry, content)
}

func (i *timelineWritingInvoker) GetBrowserAttachments() []aicommon.AttachedBrowserBinding {
	return i.browserBindings
}

func (i *timelineWritingInvoker) AddBrowserAttachments(bindings []aicommon.AttachedBrowserBinding) error {
	seen := make(map[string]struct{}, len(i.browserBindings))
	for _, binding := range i.browserBindings {
		seen[binding.DeviceID] = struct{}{}
	}
	for _, binding := range bindings {
		if _, exists := seen[binding.DeviceID]; exists {
			continue
		}
		seen[binding.DeviceID] = struct{}{}
		i.browserBindings = append(i.browserBindings, binding)
	}
	return nil
}

func TestTaskPreparationRunsBrowserResourceThroughCommonPipeline(t *testing.T) {
	ctx := context.Background()
	toolNames := aicommon.AttachedBrowserBridgeToolNames()
	tools := make([]*aitool.Tool, 0, len(toolNames))
	for _, name := range toolNames {
		tools = append(tools, aitool.NewWithoutCallback(name))
	}
	cfg := aicommon.NewConfig(
		ctx,
		aicommon.WithTools(tools...),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithNoOpMemoryTriage(),
		aicommon.WithWorkdir(t.TempDir()),
		aicommon.WithBrowserAttachmentReferenceResolver(func(deviceID string) (string, error) {
			return map[string]string{"device-a": "br_1", "device-b": "br_2"}[deviceID], nil
		}),
	)
	for _, name := range toolNames {
		cfg.GetAiToolManager().DisableTool(name)
	}
	invoker := &timelineWritingInvoker{MockInvoker: mock.NewMockInvoker(ctx)}
	invoker.SetConfig(cfg)
	loop := NewMinimalReActLoop(cfg, invoker)
	task := aicommon.NewStatefulTaskBase("browser-common-prep", "inspect", ctx, cfg.GetEmitter())
	task.SetAttachedDatas([]*aicommon.AttachedResource{
		aicommon.NewAttachedResource(
			aicommon.AttachedResourceTypeBrowser,
			aicommon.AttachedResourceKeyBrowserDevice,
			`{"deviceId":"device-a","reference":"A"}`,
		),
		aicommon.NewAttachedResource(
			aicommon.AttachedResourceTypeBrowser,
			aicommon.AttachedResourceKeyBrowserDevice,
			`{"deviceId":"device-b","reference":"B"}`,
		),
		aicommon.NewAttachedResource(
			aicommon.AttachedResourceTypeBrowser,
			aicommon.AttachedResourceKeyBrowserDevice,
			`{"deviceId":"device-a","reference":"A2"}`,
		),
	})
	loop.SetCurrentTask(task)
	loop.prepareTaskAttachedResources(task)

	require.Len(t, loop.GetAttachedResources(), 2)
	require.Equal(t, []aicommon.AttachedBrowserBinding{
		{DeviceID: "device-a", Reference: "br_1"},
		{DeviceID: "device-b", Reference: "br_2"},
	}, invoker.GetBrowserAttachments())
	for _, name := range toolNames {
		require.True(t, cfg.GetAiToolManager().IsRecentlyUsedTool(name), name)
	}
	output := cfg.Timeline.GetTimelineOutput()
	require.NotEmpty(t, output)
	require.Contains(t, output[len(output)-1].Content, "## Attached Browser")
	require.Contains(t, output[len(output)-1].Content, "`br_1`")
	require.Contains(t, output[len(output)-1].Content, "`br_2`")
}

func TestAttachedFileContentPersistsAndPinSurvivesCompression(t *testing.T) {
	ctx := context.Background()
	cfg := aicommon.NewConfig(
		ctx,
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithNoOpMemoryTriage(),
		aicommon.WithWorkdir(t.TempDir()),
	)
	invoker := &timelineWritingInvoker{MockInvoker: mock.NewMockInvoker(ctx)}
	invoker.SetConfig(cfg)
	loop := NewMinimalReActLoop(cfg, invoker)
	task := aicommon.NewStatefulTaskBase("attached-file-content", "inspect the attachment", ctx, cfg.GetEmitter())
	loop.SetCurrentTask(task)

	content := "INLINE_PREFIX\n" + strings.Repeat("ordinary attached content\n", 1000) + "ONLY_IN_FULL_FILE\n"
	resources := RunAttachedExtraResourcesInit(invoker, loop, []*aicommon.AttachedResource{
		aicommon.NewAttachedResource(
			aicommon.AttachedResourceTypeFile,
			aicommon.CONTEXT_PROVIDER_KEY_FILE_CONTENT,
			content,
		),
	})
	require.Len(t, resources, 1)
	fileResource, ok := resources[0].(*aicommon.AttachedFileContentResourceData)
	require.True(t, ok)
	rendered := fileResource.ToAttachData(loop)
	_, savedAfter, found := strings.Cut(rendered, "Full content saved to file: ")
	require.True(t, found)
	savedPath, _, _ := strings.Cut(savedAfter, "\n")
	require.NotEmpty(t, savedPath)
	t.Cleanup(func() { _ = os.Remove(savedPath) })
	persisted, err := os.ReadFile(savedPath)
	require.NoError(t, err)
	require.Equal(t, content, string(persisted))

	before := aicommon.RenderTimelineFrozenOpenWithOptions(cfg.Timeline, aicommon.TimelinePromptOptions{
		PromoteUserInput: true,
	})
	require.Contains(t, before.Open, "User pinned attached file content")
	require.Contains(t, before.Open, savedPath)
	require.Contains(t, before.Open, "INLINE_PREFIX")
	require.NotContains(t, before.Open, "ONLY_IN_FULL_FILE")

	throughID := before.ThroughID
	_, err = cfg.Timeline.ApplyCompressionSelection(&aicommon.TimelineCompressionSelection{
		ThroughID: &throughID,
		Summary:   "The attached file preview was compacted.",
	}, "")
	require.NoError(t, err)

	after := aicommon.RenderTimelineFrozenOpenWithOptions(cfg.Timeline, aicommon.TimelinePromptOptions{
		PromoteUserInput: true,
	})
	require.Contains(t, after.PromotedUserInputHistory, "User pinned attached file content")
	require.Contains(t, after.PromotedUserInputHistory, savedPath)
	require.NotContains(t, after.PromptText(), "INLINE_PREFIX")
	require.NotContains(t, after.PromptText(), "ONLY_IN_FULL_FILE")
}

func TestAttachedFilePathPinSurvivesCompression(t *testing.T) {
	ctx := context.Background()
	cfg := aicommon.NewConfig(
		ctx,
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithNoOpMemoryTriage(),
		aicommon.WithWorkdir(t.TempDir()),
	)
	invoker := &timelineWritingInvoker{MockInvoker: mock.NewMockInvoker(ctx)}
	invoker.SetConfig(cfg)
	loop := NewMinimalReActLoop(cfg, invoker)
	task := aicommon.NewStatefulTaskBase("attached-file-path", "inspect the attachment", ctx, cfg.GetEmitter())
	loop.SetCurrentTask(task)

	path := t.TempDir() + "/report.txt"
	require.NoError(t, os.WriteFile(path, []byte("FILE_PATH_PREVIEW"), 0600))
	resources := RunAttachedExtraResourcesInit(invoker, loop, []*aicommon.AttachedResource{
		aicommon.NewAttachedResource(
			aicommon.AttachedResourceTypeFile,
			aicommon.CONTEXT_PROVIDER_KEY_FILE_PATH,
			path,
		),
	})
	require.Len(t, resources, 1)

	view := aicommon.RenderTimelineFrozenOpenWithOptions(cfg.Timeline, aicommon.TimelinePromptOptions{
		PromoteUserInput: true,
	})
	throughID := view.ThroughID
	_, err := cfg.Timeline.ApplyCompressionSelection(&aicommon.TimelineCompressionSelection{
		ThroughID: &throughID,
		Summary:   "The attached file preview was compacted.",
	}, "")
	require.NoError(t, err)

	view = aicommon.RenderTimelineFrozenOpenWithOptions(cfg.Timeline, aicommon.TimelinePromptOptions{
		PromoteUserInput: true,
	})
	require.Contains(t, view.PromotedUserInputHistory, "User pinned attached file `"+path+"`")
	require.NotContains(t, view.PromptText(), "FILE_PATH_PREVIEW")
}

func TestAttachedEmptyFileContentIsStillPersisted(t *testing.T) {
	ctx := context.Background()
	cfg := aicommon.NewConfig(
		ctx,
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithNoOpMemoryTriage(),
		aicommon.WithWorkdir(t.TempDir()),
	)
	invoker := &timelineWritingInvoker{MockInvoker: mock.NewMockInvoker(ctx)}
	invoker.SetConfig(cfg)
	loop := NewMinimalReActLoop(cfg, invoker)
	task := aicommon.NewStatefulTaskBase("empty-attached-file-content", "inspect the attachment", ctx, cfg.GetEmitter())
	loop.SetCurrentTask(task)

	resources := RunAttachedExtraResourcesInit(invoker, loop, []*aicommon.AttachedResource{
		aicommon.NewAttachedResource(
			aicommon.AttachedResourceTypeFile,
			aicommon.CONTEXT_PROVIDER_KEY_FILE_CONTENT,
			"",
		),
	})
	require.Len(t, resources, 1)
	fileResource, ok := resources[0].(*aicommon.AttachedFileContentResourceData)
	require.True(t, ok)
	rendered := fileResource.ToAttachData(loop)
	_, savedAfter, found := strings.Cut(rendered, "Full content saved to file: ")
	require.True(t, found)
	savedPath, _, _ := strings.Cut(savedAfter, "\n")
	require.NotEmpty(t, savedPath)
	t.Cleanup(func() { _ = os.Remove(savedPath) })
	persisted, err := os.ReadFile(savedPath)
	require.NoError(t, err)
	require.Empty(t, persisted)

	view := aicommon.RenderTimelineFrozenOpenWithOptions(cfg.Timeline, aicommon.TimelinePromptOptions{
		PromoteUserInput: true,
	})
	require.Contains(t, view.Open, "User pinned attached file content (`file_content`, 0 bytes)")
	require.Contains(t, view.Open, savedPath)
}

// Session snapshot emission can read the attached resources from the debounce
// timer or the perception goroutine while ExecuteWithExistedTask prepares the
// next task on the execution goroutine. Run this test with -race: the getter
// must not observe a torn slice header and the returned slice must be a copy.
func TestReActLoop_AttachedResourcesConcurrentAccess(t *testing.T) {
	ctx := context.Background()
	cfg := aicommon.NewConfig(
		ctx,
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithNoOpMemoryTriage(),
		aicommon.WithWorkdir(t.TempDir()),
	)
	invoker := &timelineWritingInvoker{MockInvoker: mock.NewMockInvoker(ctx)}
	invoker.SetConfig(cfg)
	loop := NewMinimalReActLoop(cfg, invoker)

	filePath := t.TempDir() + "/pinned.txt"
	require.NoError(t, os.WriteFile(filePath, []byte("PINNED"), 0600))

	withAttachment := aicommon.NewStatefulTaskBase("attached-race", "inspect", ctx, cfg.GetEmitter())
	withAttachment.SetAttachedDatas([]*aicommon.AttachedResource{
		aicommon.NewAttachedResource(aicommon.AttachedResourceTypeFile, aicommon.CONTEXT_PROVIDER_KEY_FILE_PATH, filePath),
	})
	withoutAttachment := aicommon.NewStatefulTaskBase("attached-race-empty", "inspect", ctx, cfg.GetEmitter())

	// Seed a real slice so the race window covers a non-nil header.
	loop.prepareTaskAttachedResources(withAttachment)
	require.Len(t, loop.GetAttachedResources(), 1)

	const iterations = 200
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			if i%2 == 0 {
				loop.prepareTaskAttachedResources(withoutAttachment)
				continue
			}
			loop.prepareTaskAttachedResources(withAttachment)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			if got := len(loop.GetAttachedResources()); got > 1 {
				t.Errorf("attached resources read torn slice: got %d entries", got)
				return
			}
		}
	}()
	wg.Wait()

	loop.prepareTaskAttachedResources(withAttachment)
	first := loop.GetAttachedResources()
	require.Len(t, first, 1)
	first[0] = nil
	require.Len(t, loop.GetAttachedResources(), 1, "the getter must hand out a copy")
}
