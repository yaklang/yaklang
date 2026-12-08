// Cross-language memory fact tests.

package memtest

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestMemberDerefFactsAcrossLanguages guards the summary-only deref coverage
// used by interprocedural UAF/leak analysis. C emits FieldAddr; Java, Go and
// Python project fields through Member-SSA, so the shared member relation must
// emit the same fact.
func TestMemberDerefFactsAcrossLanguages(t *testing.T) {
	cases := []struct {
		name string
		lang ssaconfig.Language
		code string
	}{
		{"java", ssaconfig.JAVA, `class A { int x; } class B { int f(A a){ return a.x; } }`},
		{"golang", ssaconfig.GO, `package main
type A struct { X int }
func f(a *A) int { return a.X }`},
		{"python", ssaconfig.PYTHON, `class A:
    x = 1
def f(a):
    return a.x`},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			prog, err := ssaapi.Parse(testCase.code, ssaapi.WithLanguage(testCase.lang))
			require.NoError(t, err)
			require.NotEmpty(t, prog.Program.MemFacts().OpsByKinds(ssadb.MemOpDerefBase))
		})
	}
}
