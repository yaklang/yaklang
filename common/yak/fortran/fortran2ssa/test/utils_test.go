package test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/fortran/fortran2ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func init() {
	ssatest.SetLanguage(ssaconfig.FORTRAN, fortran2ssa.CreateBuilder)
}

func checkPrintlnValue(t *testing.T, code string, want ...string) {
	t.Helper()
	ssatest.CheckPrintlnValue(code, want, t, ssaapi.WithMemory())
}

func checkSyntaxFlow(t *testing.T, code, rule string, wants map[string][]string) {
	t.Helper()
	ssatest.CheckSyntaxFlow(t, code, rule, wants, ssaapi.WithLanguage(ssaconfig.FORTRAN))
}

func checkSyntaxFlowContain(t *testing.T, code, rule string, wants map[string][]string) {
	t.Helper()
	ssatest.CheckSyntaxFlowContain(t, code, rule, wants, ssaapi.WithLanguage(ssaconfig.FORTRAN))
}
