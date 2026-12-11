package aicommon

import (
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon/promptloader"
)

var environmentPromptTemplate = promptloader.MustLoad("mainloop/environment.txt")

// EnvironmentContext renders the platform and stable artifacts/fallback path.
// Workspace sources live in Timeline.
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
