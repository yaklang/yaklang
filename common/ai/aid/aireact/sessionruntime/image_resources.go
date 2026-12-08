package sessionruntime

import "github.com/yaklang/yaklang/common/ai/aid/aicommon"

// ImageWorkDirForSession returns the live workspace without initializing it.
func (r *reActSessionRuntime) ImageWorkDirForSession(sessionID string) string {
	r.mu.Lock()
	entry := r.entries[sessionID]
	if entry == nil || entry.runtime == nil || entry.runtime.react == nil {
		r.mu.Unlock()
		return ""
	}
	config := entry.runtime.react.GetConfig()
	r.mu.Unlock()
	if c := aicommon.ImageConfigFrom(config); c != nil {
		return c.GetConfiguredWorkDir()
	}
	return ""
}
