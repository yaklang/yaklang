package test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
	"github.com/yaklang/yaklang/common/yak/swift/swift2ssa"
)

func init() {
	ssatest.SetLanguage(ssaconfig.SWIFT, swift2ssa.CreateBuilder)
}

func swiftWithPrintln(code string) string {
	if strings.Contains(code, "func println") {
		return code
	}
	return "func println(_ value: Any) {}\n" + code
}

func checkPrintlnValue(t *testing.T, code string, want ...string) {
	t.Helper()
	ssatest.CheckPrintlnValue(swiftWithPrintln(code), want, t, ssaapi.WithMemory())
}

func checkPrintlnValueContain(t *testing.T, code string, want ...string) {
	t.Helper()
	ssatest.CheckPrintlnValueContain(swiftWithPrintln(code), want, t, ssaapi.WithMemory())
}

func checkValues(t *testing.T, code string, want ...string) {
	t.Helper()
	ssatest.CheckPrintf(t, ssatest.TestCase{
		Code:   swiftWithPrintln(code),
		Want:   want,
		Option: []ssaconfig.Option{ssaapi.WithMemory()},
	})
}

func checkSymbols(t *testing.T, code string, names ...string) {
	t.Helper()
	ssatest.CheckWithNameOnlyInMemory("", t, swiftWithPrintln(code), func(prog *ssaapi.Program) error {
		for _, name := range names {
			require.NotEmpty(t, prog.Ref(name), "missing SSA symbol %q", name)
		}
		return nil
	}, ssaapi.WithLanguage(ssaconfig.SWIFT), ssaapi.WithMemory())
}

func checkSyntaxFlow(t *testing.T, code string, sf string, wants map[string][]string) {
	t.Helper()
	ssatest.CheckSyntaxFlowContain(t, swiftWithPrintln(code), sf, wants,
		ssaapi.WithLanguage(ssaconfig.SWIFT), ssaapi.WithMemory())
}

func compileSwiftProject(t *testing.T, files map[string]string) []*ssaapi.Program {
	t.Helper()
	vf := filesys.NewVirtualFs()
	for name, code := range files {
		vf.AddFile(name, code)
	}
	progs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithLanguage(ssaconfig.SWIFT),
		ssaapi.WithMemory(),
	)
	require.NoError(t, err)
	require.NotEmpty(t, progs)
	return progs
}
