package reactloops

import (
	"fmt"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/schema"
)

func (r *ReActLoop) clarificationTaskID() string {
	if task := r.GetCurrentTask(); task != nil {
		return task.GetId()
	}
	return ""
}

func (r *ReActLoop) CheckClarificationAllowed(blocking bool) error {
	if !r.GetConfig().GetAllowUserInteraction() {
		return fmt.Errorf("user clarification is disabled for this session")
	}
	if r.IsSubAgent() || (r.GetCurrentTask() != nil && r.GetCurrentTask().IsSubAgent()) {
		return fmt.Errorf("subagents must report missing input to their parent, not question the user directly")
	}
	if r.allowUserInteract != nil && !r.allowUserInteract() {
		return fmt.Errorf("user clarification is disabled for this loop")
	}
	if cfg, ok := r.GetConfig().(*aicommon.Config); ok {
		return cfg.CheckClarificationAllowed(r.clarificationTaskID(), blocking)
	}
	return nil
}

func (r *ReActLoop) CanManageClarifications() bool {
	if !r.GetConfig().GetAllowUserInteraction() {
		return false
	}
	if r.IsSubAgent() || (r.GetCurrentTask() != nil && r.GetCurrentTask().IsSubAgent()) {
		return false
	}
	if r.allowUserInteract != nil && !r.allowUserInteract() {
		return false
	}
	if r.clarificationManager != nil && len(r.clarificationManager.PendingUnresolved()) > 0 {
		return true
	}
	if cfg, ok := r.GetConfig().(*aicommon.Config); ok {
		return cfg.UIQuestionsEnabled() && cfg.ClarificationRoleAllowed()
	}
	return false
}

func (r *ReActLoop) CanWaitForClarification() bool {
	if !r.CanManageClarifications() {
		return false
	}
	if cfg, ok := r.GetConfig().(*aicommon.Config); ok {
		return cfg.ClarificationBlockingAllowed()
	}
	return true
}

func (r *ReActLoop) actionAllowed(name string) bool {
	if !aicommon.IsReActActionAllowed(r.GetConfig(), r.loopName, name) {
		return false
	}
	switch name {
	case "manage_workspace":
		// This gate is shared by action inventory, schemas and execution lookup.
		task := r.GetCurrentTask()
		return !r.IsSubAgent() && (task == nil || !task.IsSubAgent())
	case schema.AI_REACT_LOOP_ACTION_ASK_FOR_CLARIFICATION:
		return r.CheckClarificationAllowed(true) == nil
	case ClarificationAsyncAction:
		return r.CheckClarificationAllowed(false) == nil
	case ClarificationManageAction:
		return r.CanManageClarifications()
	}
	return true
}
