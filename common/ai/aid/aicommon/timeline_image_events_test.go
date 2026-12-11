package aicommon

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aimedia"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/schema"
)

func TestTimelineEmitsImageEventOnceAtInsertion(t *testing.T) {
	events := make(chan *schema.AiOutputEvent, 32)
	emitter := NewEmitter("image-event-test", func(event *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		events <- event
		return event, nil
	})
	cfg := NewConfig(context.Background(),
		WithEmitter(emitter),
		WithWorkdir(t.TempDir()),
		WithDisableCreateDBRuntime(true),
		WithDisableAutoSkills(true),
	)
	require.NotNil(t, cfg.Timeline)
	img := timelineImageFixture(t)
	id := cfg.AcquireId()
	cfg.Timeline.PushTextWithImages(id, "[screenshot] current page", img)

	payload := waitForTimelineImageEvent(t, events)
	require.Equal(t, "attached", payload["state"])
	require.Equal(t, float64(id), payload["timeline_item_id"])
	require.NotEmpty(t, payload["history_id"])
	images, ok := payload["images"].([]any)
	require.True(t, ok)
	require.Len(t, images, 1)
	first, ok := images[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, img.ID, first["image_id"])
	require.Equal(t, "image/png", first["mime_type"])

	// A following text-only item must not emit another image event.
	cfg.Timeline.PushText(cfg.AcquireId(), "[observation] no image here")
	select {
	case event := <-events:
		require.NotEqual(t, "image_context", event.NodeId, "text-only insertion must not emit image_context")
	case <-time.After(200 * time.Millisecond):
	}
}

func waitForTimelineImageEvent(t *testing.T, events <-chan *schema.AiOutputEvent) map[string]any {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case event := <-events:
			if event.NodeId != "image_context" {
				continue
			}
			var payload map[string]any
			require.NoError(t, json.Unmarshal([]byte(event.Content), &payload))
			return payload
		case <-deadline:
			t.Fatal("timed out waiting for timeline image event")
		}
	}
}

func TestTimelineEmitsImageEventForToolResult(t *testing.T) {
	events := make(chan *schema.AiOutputEvent, 32)
	emitter := NewEmitter("tool-image-event-test", func(event *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		events <- event
		return event, nil
	})
	cfg := NewConfig(context.Background(),
		WithEmitter(emitter),
		WithWorkdir(t.TempDir()),
		WithDisableCreateDBRuntime(true),
		WithDisableAutoSkills(true),
	)
	img := timelineImageFixture(t)
	id := cfg.AcquireId()
	cfg.Timeline.PushToolResult(&aitool.ToolResult{
		ID:         id,
		Name:       "screenshot",
		Success:    true,
		Data:       "captured current page",
		Images:     []*aimedia.Image{img},
		ToolCallID: "probe-call",
		ImageScope: "child-scope",
	})

	payload := waitForTimelineImageEvent(t, events)
	require.Equal(t, "attached", payload["state"])
	require.Equal(t, "child-scope", payload["scope"])
	require.Equal(t, float64(id), payload["timeline_item_id"])
	images, ok := payload["images"].([]any)
	require.True(t, ok)
	require.Len(t, images, 1)
	first, ok := images[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, img.ID, first["image_id"])
	require.Equal(t, false, first["failed_tool_result"])
}
