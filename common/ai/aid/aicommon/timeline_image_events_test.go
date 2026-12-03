package aicommon

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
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

	var payload map[string]any
	deadline := time.After(3 * time.Second)
	for payload == nil {
		select {
		case event := <-events:
			if event.NodeId != "image_context" {
				continue
			}
			require.NoError(t, json.Unmarshal([]byte(event.Content), &payload))
		case <-deadline:
			t.Fatal("timed out waiting for timeline image event")
		}
	}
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
