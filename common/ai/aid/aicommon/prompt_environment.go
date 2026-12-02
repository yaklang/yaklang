package aicommon

import (
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon/promptloader"
)

var environmentPromptTemplate = promptloader.MustLoad("mainloop/environment.txt")

// EnvironmentContext renders non-workspace coordinates: the runtime platform
// and the session artifact bin. It contains no workspace paths.
func (m *PromptMaterials) EnvironmentContext() string {
	if m == nil || strings.TrimSpace(m.OSArch+m.AIArtifactsDir) == "" {
		return ""
	}
	content, err := RenderPromptTemplate("environment", environmentPromptTemplate, m)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(content)
}
