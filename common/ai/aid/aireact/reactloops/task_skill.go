package reactloops

import (
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/log"
)

// Load a matching built-in workflow only if enabled for this runtime.
func (r *ReActLoop) loadTaskSkill(input string) {
	name, _ := aicommon.TaskMCPHints(input)
	mgr := r.skillsContextManager
	if name == "" || mgr == nil || mgr.GetLoader() == nil {
		return
	}
	if mgr.HasSkillContentHistory(name) {
		return
	}
	for _, meta := range mgr.GetLoader().AllSkillMetas() {
		if meta != nil && meta.Name == name && !meta.DisableModelInvocation {
			if _, err := mgr.LoadAutoSkill(name); err != nil {
				log.Warnf("load task skill %s: %v", name, err)
			}
			return
		}
	}
}
