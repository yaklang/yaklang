package aicommon

import (
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon/promptloader"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

var environmentPromptTemplate = promptloader.MustLoad("mainloop/environment.txt")

// EnvironmentContext renders the platform and stable artifacts/fallback path.
// Security workspace changes live in Timeline. Coding has an immutable project binding.
func (m *PromptMaterials) EnvironmentContext() string {
	if m != nil && m.AgentMode == ypb.AgentModeCoding {
		return m.WorkspaceContext()
	}
	if m == nil || strings.TrimSpace(m.OSArch+m.AIArtifactsDir) == "" {
		return ""
	}
	content, err := RenderPromptTemplate("environment", environmentPromptTemplate, m)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(content)
}
