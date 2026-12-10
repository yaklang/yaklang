package aicommon

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aiprojection"
)

func TestPromptImageMarkersPreserveTimelinePosition(t *testing.T) {
	img := timelineImageFixture(t)
	tl := NewTimeline(nil, nil)
	tl.PushText(1, "[before image]")
	tl.PushTextWithImages(2, "[screenshot] current page", img)
	tl.PushText(3, "[after image]")

	view := RenderTimelineFrozenOpenWithOptions(tl, TimelinePromptOptions{ImageMarkers: true})
	marker := aiprojection.ImageMarker(img.ID)
	require.Contains(t, view.Open, marker)

	before := strings.Index(view.Open, "[before image]")
	at := strings.Index(view.Open, marker)
	after := strings.Index(view.Open, "[after image]")
	require.GreaterOrEqual(t, before, 0)
	require.Greater(t, at, before)
	require.Greater(t, after, at)

	plain := RenderTimelineFrozenOpen(tl)
	require.NotContains(t, plain.Open, marker, "raw/helper rendering must stay marker-free")
	require.NotContains(t, tl.Dump(), marker, "UI/debug dump must stay marker-free")
}
