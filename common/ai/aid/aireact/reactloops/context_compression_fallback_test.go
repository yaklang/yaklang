package reactloops

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
)

func newFallbackTimelineLoop(t *testing.T, items int) *ReActLoop {
	t.Helper()
	cfg := aicommon.NewConfig(context.Background(),
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
	)
	loop := makeSchemaStabilityTestLoop(cfg)
	for i := 0; i < items; i++ {
		cfg.Timeline.PushText(cfg.AcquireId(), fmt.Sprintf("history-item-%02d", i))
	}
	return loop
}

// 自动压缩不可用时的兜底：硬截断早期历史，保留最近窗口，让任务继续。
func TestHardTruncateTimelineKeepsRecentItems(t *testing.T) {
	loop := newFallbackTimelineLoop(t, 50)
	_, before := timelineForTest(loop).CompressionBoundary()
	require.Len(t, before, 50)

	applied, err := loop.hardTruncateTimeline()
	require.NoError(t, err)
	require.True(t, applied, "a timeline larger than the retention window must be truncated")

	_, after := timelineForTest(loop).CompressionBoundary()
	require.Less(t, len(after), len(before), "hard truncation must drop older timeline items")
	require.LessOrEqual(t, len(after), fallbackRetainedTimelineItems+1,
		"only the recent window (plus the degraded summary) may remain")
}

// 历史不足以超过保留窗口时不做无意义的截断。
func TestHardTruncateTimelineSkipsSmallTimeline(t *testing.T) {
	loop := newFallbackTimelineLoop(t, 5)

	applied, err := loop.hardTruncateTimeline()
	require.NoError(t, err)
	require.False(t, applied)
}

func timelineForTest(loop *ReActLoop) *aicommon.Timeline {
	return timelineFromConfig(loop.config)
}
