//go:build !irify_exclude

package ssa_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Follow the actual call and return operands. An unrelated phi or a call to
// an undefined function with the right name must not satisfy this test.
func TestFrontendBranchReturn(t *testing.T) {
	for _, tc := range []struct {
		lang ssaconfig.Language
		code string
	}{
		{ssaconfig.SWIFT, `
func choose(_ n: Int) -> Int {
    var value = 99
    if n > 0 { value = 23 } else { value = 47 }
    return value
}
let result = choose(17)
`},
		{ssaconfig.OBJC, `
int choose(int n) {
    int value = 99;
    if (n > 0) { value = 23; } else { value = 47; }
    return value;
}
int run(void) { return choose(17); }
`},
		{ssaconfig.PERL, `
sub choose {
    my ($n) = @_;
    my $value = 99;
    if ($n > 0) { $value = 23; } else { $value = 47; }
    return $value;
}
my $result = choose(17);
`},
		{ssaconfig.ERLANG, `
-module(branch).
choose(N) -> case N of 0 -> 23; _ -> 47 end.
run() -> choose(17).
`},
		{ssaconfig.RUBY, `
def choose(n)
  value = 99
  if n > 0
    value = 23
  else
    value = 47
  end
  value
end
result = choose(17)
`},
		{ssaconfig.R, `
choose <- function(n) {
  value <- 99
  if (n > 0) { value <- 23 } else { value <- 47 }
  value
}
result <- choose(17)
`},
		{ssaconfig.FORTRAN, `
integer function choose(n) result(value)
  integer, intent(in) :: n
  value = 99
  if (n > 0) then
    value = 23
  else
    value = 47
  end if
end function choose
program demo
  integer :: answer
  answer = CHOOSE(17)
end program demo
`},
	} {
		t.Run(string(tc.lang), func(t *testing.T) {
			prog, err := ssaapi.Parse(tc.code, ssaapi.WithLanguage(tc.lang), ssaapi.WithMemory(), ssaapi.WithStrictMode(true))
			require.NoError(t, err)
			defer prog.Close()
			require.False(t, prog.Program.CompileDiagnostics().Incomplete())
			for _, diag := range prog.GetErrors() {
				require.NotEqual(t, ssa.Error, diag.Kind, diag.String())
			}

			calls := ssa.MatchInstructionByOpcodesResident(prog.Program, ssa.SSAOpcodeCall)
			require.Len(t, calls, 1)
			call, ok := ssa.ToCall(calls[0])
			require.True(t, ok)
			require.NotNil(t, call.GetRange())
			require.Contains(t, call.GetRange().GetText(), "17")
			method, ok := call.GetValueById(call.Method)
			require.True(t, ok)
			fn, ok := ssa.ToFunction(method)
			require.True(t, ok, "unresolved callee: %v", method)
			require.Equal(t, "choose", fn.GetName())
			require.Len(t, fn.Params, 1)
			require.Len(t, call.Args, 1)
			arg, ok := call.GetValueById(call.Args[0])
			require.True(t, ok)
			require.Equal(t, "17", arg.String())

			results := fn.ReturnValue()
			require.Len(t, results, 1)
			phi, ok := ssa.ToPhi(results[0])
			require.True(t, ok, "expected a branch merge, got %v", results[0])
			edges := phi.GetValues()
			require.Len(t, edges, 2)
			require.Equal(t, "23", edges[0].String())
			require.Equal(t, "47", edges[1].String())
			conditions := phi.GetControlFlowConditions()
			require.Len(t, conditions, 1)
			cond, ok := ssa.ToBinOp(conditions[0])
			require.True(t, ok, "unexpected predicate: %v", conditions[0])
			require.Equal(t, fn.Params[0], cond.X)
			branchInst, ok := phi.GetInstructionById(phi.SelectBranch)
			require.True(t, ok)
			branch, ok := ssa.ToIfInstruction(branchInst)
			require.True(t, ok)
			require.Equal(t, cond.GetId(), branch.Cond)
			require.NotEqual(t, branch.True, branch.False)
			require.Len(t, phi.GetBlock().Preds, 2)
		})
	}
}
