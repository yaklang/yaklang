package aicommon

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/promptloader"
	"github.com/yaklang/yaklang/common/ai/aid/aiprojection"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// Fixed inputs capture the security agent output from upstream main (0c32704753),
// including cache boundaries. Only the process-random projection nonce is normalized.
func TestSecurityPromptBaseline(t *testing.T) {
	for _, native := range []bool{false, true} {
		m := &PromptMaterials{FunctionCallMode: native, OSArch: "linux/amd64", AIArtifactsDir: "/artifacts", CurrentTime: "2026-11-16 12:00", TaskInstruction: "instruction", Schema: "schema", OutputExample: "example"}
		p, err := NewDefaultPromptPrefixBuilder().AssemblePromptWithDynamicSection(m, "baseline", "{{ . }}", "user input", "baseline")
		require.NoError(t, err)
		require.Equal(t, map[bool]string{false: "d09a016b9d3555042f471820a2506321f82c6d3e1dee7084e30660c96abbde5a", true: "8f7c626d21827abf5ec5d9e825d8ff197f7ff8370e1c6bb1c0106ff966c7c5b2"}[native], fmt.Sprintf("%x", sha256.Sum256([]byte(aiprojection.RedactNonce(p)))))
	}
	for path, want := range map[string]string{
		"agents/security/default_loop/instruction.txt":    "719f7af99ff9d9db8a90678f0e63d462e77722ef55e3a5f288f76f52debdc6d5",
		"agents/security/default_loop/output_example.txt": "d41e33e08e9f383b49790f417d7e0a50cc0a170191a4b1209380f60911310d55",
		"agents/security/verification/instruction.txt":    "dd69f004199f2c20bd053e2b82959593ed16bbe46bef6944b92e6e5496b2c178",
		"agents/security/verification/output_example.txt": "0c7731d846f2a0f21df1cde281771363578753d78a042c3b6fd2918b63c963be",
	} {
		require.Equal(t, want, fmt.Sprintf("%x", sha256.Sum256([]byte(promptloader.MustLoad(path)))), path)
	}
}

// Capture the complete security review requests from the same upstream revision.
// Normalize only envelope nonces, the current time and host OS/architecture.
func TestSecurityPlanningReviewPromptBaseline(t *testing.T) {
	expected := map[string]string{
		"plan/zh": "e2b3e700a55bf6b3b7cb138a531121149f90e0909c4085978c483cd000bcd364",
		"plan/en": "bb4dbd59ff5e981df4b391e1128a4c1734a1ad26b439a449cce69b1f5580f423",
		"task/zh": "1ea2b28ff446cd83f577f7c77eead01367c0cc4eb47d725505a36bfa44727c35",
		"task/en": "ae18c6a8749f46cecddfc721dc363a54a50b1c1cfc6979394a31315af54da2e5",
	}
	materials := aitool.InvokeParams{
		"plan_summary":  "inspect -> implement -> verify",
		"short_summary": "implementation complete",
		"long_summary":  "updated the parser and ran its tests",
		"progress":      "1-1 complete",
		"pending_tasks": "1-2 verify integration",
	}
	for _, mode := range []string{"", ypb.AgentModeSecurity} {
		for _, language := range []string{"zh", "en"} {
			for name, build := range map[string]func(*Config, aitool.InvokeParams) (string, error){
				"plan": generatePlanReviewPrompt,
				"task": generateTaskReviewPrompt,
			} {
				t.Run(mode+"/"+name+"/"+language, func(t *testing.T) {
					cfg := &Config{AgentMode: mode, Workdir: "/review-artifacts", Language: language}
					prompt, err := build(cfg, materials)
					require.NoError(t, err)
					prompt = aiprojection.RedactNonce(prompt)
					prompt = regexp.MustCompile(`(PROMPT_SECTION_dynamic_(?:END_)?)[a-zA-Z0-9]{4}(_REDACTED_PROJECTION_NONCE)`).ReplaceAllString(prompt, "${1}FIXED${2}")
					prompt = regexp.MustCompile(`(# Current Time\n)\d{4}-\d{2}-\d{2} \d{2}:\d{2}`).ReplaceAllString(prompt, "${1}2026-11-19 12:00")
					prompt = strings.ReplaceAll(prompt, runtime.GOOS+"/"+runtime.GOARCH, "test-os/test-arch")
					require.Equal(t, expected[name+"/"+language], fmt.Sprintf("%x", sha256.Sum256([]byte(prompt))))
				})
			}
		}
	}
}
