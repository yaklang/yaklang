package aicommon

import (
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon/promptloader"
)

var environmentPromptTemplate = promptloader.MustLoad("mainloop/environment.txt")

// EnvironmentContext renders stable session coordinates: the platform, implicit
// working directory and separate artifact directory. Workspace sources live in Timeline.
func (m *PromptMaterials) EnvironmentContext() string {
	if m == nil || strings.TrimSpace(m.OSArch+m.AIArtifactsDir+m.SessionWorkDir) == "" {
		return ""
	}
	content, err := RenderPromptTemplate("environment", environmentPromptTemplate, m)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(content)
}
