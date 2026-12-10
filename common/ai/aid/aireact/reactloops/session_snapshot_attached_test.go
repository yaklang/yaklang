package reactloops

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/mock"
)

func TestBuildSessionSnapshot_AttachedResources(t *testing.T) {
	ctx := context.Background()
	cfg := aicommon.NewConfig(
		ctx,
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithNoOpMemoryTriage(),
		aicommon.WithWorkdir(t.TempDir()),
		aicommon.WithBrowserAttachmentReferenceResolver(func(deviceID string) (string, error) {
			return "br_" + deviceID, nil
		}),
	)
	invoker := &timelineWritingInvoker{MockInvoker: mock.NewMockInvoker(ctx)}
	invoker.SetConfig(cfg)
	loop := NewMinimalReActLoop(cfg, invoker)

	filePath := t.TempDir() + "/pinned.txt"
	require.NoError(t, os.WriteFile(filePath, []byte("PINNED"), 0600))

	task := aicommon.NewStatefulTaskBase("attached-snapshot-task", "inspect", ctx, cfg.GetEmitter())
	task.SetAttachedDatas([]*aicommon.AttachedResource{
		aicommon.NewAttachedResource(aicommon.AttachedResourceTypeFile, aicommon.CONTEXT_PROVIDER_KEY_FILE_PATH, filePath),
		aicommon.NewAttachedResource(aicommon.AttachedResourceTypeKnowledgeBase, aicommon.CONTEXT_PROVIDER_KEY_NAME, "kb-a"),
		aicommon.NewAttachedResource(
			aicommon.AttachedResourceTypeBrowser,
			aicommon.AttachedResourceKeyBrowserDevice,
			`{"deviceId":"device-a","name":"Chrome"}`,
		),
	})
	loop.SetCurrentTask(task)
	loop.prepareTaskAttachedResources(task)

	snapshot := BuildSessionSnapshot(cfg, loop, task)
	require.NotNil(t, snapshot)
	require.NotNil(t, snapshot.AttachedResources)
	require.Equal(t, []aicommon.SessionSnapshotAttachedBrowser{
		{DeviceID: "device-a", Name: "Chrome", Reference: "br_device-a"},
	}, snapshot.AttachedResources.Browsers)
	require.Equal(t, []aicommon.SessionSnapshotAttachedFile{
		{Path: filePath, Kind: aicommon.AttachedFileKindText, Size: int64(len("PINNED"))},
	}, snapshot.AttachedResources.Files)
	require.Equal(t, []aicommon.SessionSnapshotAttachedKnowledgeBase{
		{Name: "kb-a", Selection: aicommon.SessionSnapshotKnowledgeBaseSelectionName},
	}, snapshot.AttachedResources.KnowledgeBases)

	raw, err := json.Marshal(snapshot)
	require.NoError(t, err)
	var payload map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &payload))
	require.Contains(t, payload, "attached_resources")
}

func TestBuildSessionSnapshot_AttachedResourcesEmptyPayload(t *testing.T) {
	cfg := aicommon.NewConfig(context.Background(), aicommon.WithDisableAutoSkills(true))
	snapshot := BuildSessionSnapshot(cfg, nil, nil)
	require.NotNil(t, snapshot)
	require.NotNil(t, snapshot.AttachedResources)
	require.NotNil(t, snapshot.AttachedResources.Browsers)
	require.NotNil(t, snapshot.AttachedResources.Files)
	require.NotNil(t, snapshot.AttachedResources.KnowledgeBases)
	require.Empty(t, snapshot.AttachedResources.Files)
}
