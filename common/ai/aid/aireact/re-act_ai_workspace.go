package aireact

import (
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
)

// GetAIWorkSpaceID returns the immutable workspace binding of this session.
func (r *ReAct) GetAIWorkSpaceID() int64 {
	if r == nil || r.config == nil {
		return 0
	}
	return r.config.AIWorkSpaceID
}

// ApplyAIWorkSpaceUpdate applies a CRUD notification to this session. A nil
// snapshot clears the bound workspace after deletion. The workspace identity is
// never switched: mismatched IDs are ignored.
func (r *ReAct) ApplyAIWorkSpaceUpdate(workspaceID int64, snapshot *aicommon.AIWorkSpaceSnapshot) bool {
	if r == nil || r.config == nil || workspaceID <= 0 || r.config.AIWorkSpaceID != workspaceID {
		return false
	}
	r.aiWorkSpaceUpdateMu.Lock()
	defer r.aiWorkSpaceUpdateMu.Unlock()

	timeline := r.config.Timeline
	if timeline == nil {
		return false
	}
	var changed bool
	if snapshot == nil {
		changed = timeline.ClearAIWorkSpace(r.config.AcquireId(), workspaceID)
	} else {
		if snapshot.ID != workspaceID {
			return false
		}
		changed = timeline.ApplyAIWorkSpaceSnapshot(r.config.AcquireId(), snapshot)
	}
	if changed {
		r.SaveTimeline()
	}
	return changed
}
