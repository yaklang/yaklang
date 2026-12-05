// Memory tests: one LowIR memory rule over error and normal samples.

package lowir

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

const lowirMemoryRule = `*<memLeak()> as $hit`
const lowirOOBRule = `*<oob()> as $hit`

func loadLowIR(t *testing.T, name string) *ssaapi.Program {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("samples", name))
	require.NoError(t, err)
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") || strings.TrimSpace(line) == "" {
			continue
		}
		lines = append(lines, line)
	}
	ir, err := lowirtext.Parse(strings.Join(lines, "\n"))
	require.NoError(t, err)
	result, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithLowIRPasses(pass.PassFoldConstants))
	require.NoError(t, err)
	require.Empty(t, result.Diagnostics)
	return ssaapi.NewProgram(result.Program, nil)
}

func TestLowIRMemoryRule(t *testing.T) {
	errorProgram := loadLowIR(t, "error-heap-leak.lowir")
	result, err := errorProgram.SyntaxFlowWithError(lowirMemoryRule)
	require.NoError(t, err)
	require.Positive(t, result.GetValues("hit").Len(), "error-heap-leak must be reported")

	normalProgram := loadLowIR(t, "normal-heap-leak.lowir")
	result, err = normalProgram.SyntaxFlowWithError(lowirMemoryRule)
	require.NoError(t, err)
	require.Zero(t, result.GetValues("hit").Len(), "normal-heap-leak must be clean")
}

func TestLowIROOBRule(t *testing.T) {
	errorProgram := loadLowIR(t, "error-array-oob-read.lowir")
	result, err := errorProgram.SyntaxFlowWithError(lowirOOBRule)
	require.NoError(t, err)
	require.Positive(t, result.GetValues("hit").Len(), "error-array-oob-read must be reported")

	normalProgram := loadLowIR(t, "normal-array-oob.lowir")
	result, err = normalProgram.SyntaxFlowWithError(lowirOOBRule)
	require.NoError(t, err)
	require.Zero(t, result.GetValues("hit").Len(), "normal-array-oob must be clean")
}
