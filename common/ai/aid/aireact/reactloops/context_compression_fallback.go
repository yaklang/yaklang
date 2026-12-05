package reactloops

import (
	"fmt"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/log"
)

// fallbackRetainedTimelineItems 是降级截断时保留的最近普通历史条数。
// 保留窗口内的工具结果与结论足够支撑继续执行；更早的历史用一条摘要代替。
const fallbackRetainedTimelineItems = 20

// hardTruncateTimeline 在模型压缩不可用时按时间边界硬截断普通历史：
// 保留最近 fallbackRetainedTimelineItems 条，其余用一条降级摘要概括。
//
// 它不是压缩算法的替代品，而是「压缩失败也要继续」的最后兜底：
// 没有这次截断，超预算的 prompt 会被模型或本地预检反复拒绝，任务卡死。
func (r *ReActLoop) hardTruncateTimeline() (bool, error) {
	timeline := timelineFromConfig(r.config)
	if timeline == nil {
		return false, nil
	}
	through, ids := timeline.CompressionBoundary()
	if len(ids) == 0 {
		return false, nil
	}
	keep := fallbackRetainedTimelineItems
	if keep >= len(ids) {
		return false, nil
	}
	retained := append([]int64(nil), ids[len(ids)-keep:]...)
	selection := &aicommon.TimelineCompressionSelection{
		ThroughID:   &through,
		ObservedIDs: ids,
		RetainedIDs: retained,
		Summary: fmt.Sprintf(
			"(degraded compression) model-based context compression was unavailable; %d older timeline items were dropped and only the most recent %d were retained. Key conclusions rely on evidence, TODO state and recent tool results.",
			len(ids)-keep, keep,
		),
	}
	if _, err := timeline.ApplyCompressionSelection(selection, ""); err != nil {
		return false, err
	}
	log.Warnf(
		"ReActLoop[%s] context compression unavailable; hard-truncated %d timeline items (kept %d)",
		r.loopName, len(ids)-keep, keep,
	)
	return true, nil
}
