package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/perl/perl2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
	"github.com/yaklang/yaklang/common/yak/static_analyzer"
)

func init() {
	ssatest.SetLanguage(ssaconfig.PERL, perl2ssa.CreateBuilder)
}

func checkPrintlnValue(t *testing.T, code string, want ...string) {
	t.Helper()
	ssatest.CheckPrintlnValue(code, want, t, ssaapi.WithMemory())
}

func checkSyntaxFlow(t *testing.T, code, rule string, wants map[string][]string) {
	t.Helper()
	ssatest.CheckSyntaxFlow(t, code, rule, wants, ssaapi.WithLanguage(ssaconfig.PERL))
}

func checkSyntaxFlowContain(t *testing.T, code, rule string, wants map[string][]string) {
	t.Helper()
	ssatest.CheckSyntaxFlowContain(t, code, rule, wants, ssaapi.WithLanguage(ssaconfig.PERL))
}

func parsePerlCode(t *testing.T, code string) *ssaapi.Program {
	t.Helper()
	opts := append(
		static_analyzer.GetPluginSSAOpt("perl"),
		ssaapi.WithLanguage(ssaconfig.PERL),
		ssaapi.WithMemory(),
	)
	prog, err := ssaapi.Parse(code, opts...)
	require.NoError(t, err)
	return prog
}

func countPerlInstructions(prog *ssaapi.Program, match func(ssa.Instruction) bool) int {
	count := 0
	if prog == nil || prog.Program == nil {
		return 0
	}
	prog.Program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn == nil {
			return true
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instID := range block.Insts {
				if inst, ok := fn.GetInstructionById(instID); ok && inst != nil && match(inst) {
					count++
				}
			}
			for _, phiID := range block.Phis {
				if phi, ok := fn.GetInstructionById(phiID); ok && phi != nil && match(phi) {
					count++
				}
			}
		}
		return true
	})
	return count
}
