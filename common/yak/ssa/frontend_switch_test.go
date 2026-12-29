//go:build !irify_exclude

package ssa_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Every switch-like construct must reach a merge phi whose edges are the
// three selected constants. Checking the return operands rejects a frontend
// that emits an unrelated phi or drops one of the arms.
func TestFrontendSwitchPhi(t *testing.T) {
	for _, tc := range []struct {
		lang          ssaconfig.Language
		name          string
		code          string
		hasSwitchInst bool
	}{
		{ssaconfig.SWIFT, "route", `
func route(_ k: Int) -> Int {
    var value = 0
    switch k {
    case 1: value = 23
    case 2: value = 47
    default: value = 99
    }
    return value
}
let result = route(1)
`, false},
		{ssaconfig.OBJC, "route", `
int route(int k) {
    int value = 0;
    switch (k) {
    case 1: value = 23; break;
    case 2: value = 47; break;
    default: value = 99;
    }
    return value;
}
int run(void) { return route(1); }
`, true},
		{ssaconfig.PERL, "route", `
sub route {
    my ($k) = @_;
    my $value = 0;
    given ($k) {
        when (1) { $value = 23; }
        when (2) { $value = 47; }
        default { $value = 99; }
    }
    return $value;
}
my $result = route(1);
`, true},
		{ssaconfig.ERLANG, "route", `
-module(switch_demo).
-export([route/1]).
route(K) -> case K of 1 -> 23; 2 -> 47; _ -> 99 end.
`, false},
		{ssaconfig.RUBY, "route", `
def route(k)
  case k
  when 1 then 23
  when 2 then 47
  else 99
  end
end
result = route(1)
`, false},
		{ssaconfig.R, "route", `
route <- function(k) switch(k, a = 23, b = 47, 99)
result <- route("a")
`, true},
		{ssaconfig.FORTRAN, "route", `
integer function route(k) result(value)
  integer, intent(in) :: k
  value = 0
  select case (k)
  case (1)
    value = 23
  case (2)
    value = 47
  case default
    value = 99
  end select
end function route
program demo
  integer :: result
  result = route(1)
end program demo
`, true},
	} {
		t.Run(string(tc.lang), func(t *testing.T) {
			prog, err := ssaapi.Parse(tc.code, ssaapi.WithLanguage(tc.lang), ssaapi.WithMemory(), ssaapi.WithStrictMode(true))
			require.NoError(t, err)
			defer prog.Close()
			require.False(t, prog.Program.CompileDiagnostics().Incomplete())
			for _, diag := range prog.GetErrors() {
				require.NotEqual(t, ssa.Error, diag.Kind, diag.String())
			}

			var fn *ssa.Function
			prog.Program.Funcs.ForEach(func(_ string, item *ssa.Function) bool {
				if item != nil && item.GetName() == tc.name {
					fn = item
					return false
				}
				return true
			})
			require.NotNil(t, fn, "missing function %q", tc.name)

			sawPhi := false
			seen := map[int64]bool{}
			var leaves []string
			var collect func(ssa.Value)
			collect = func(v ssa.Value) {
				require.NotNil(t, v)
				if phi, ok := ssa.ToPhi(v); ok {
					sawPhi = true
					if seen[phi.GetId()] {
						leaves = append(leaves, "<cycle>")
						return
					}
					seen[phi.GetId()] = true
					for _, edge := range phi.GetValues() {
						collect(edge)
					}
					return
				}
				if constInst, ok := ssa.ToConstInst(v); ok {
					leaves = append(leaves, fmt.Sprint(constInst.GetRawValue()))
					return
				}
				leaves = append(leaves, v.String())
			}
			results := fn.ReturnValue()
			require.Len(t, results, 1)
			collect(results[0])
			require.True(t, sawPhi, "return is not a branch merge: %v", results[0])
			slices.Sort(leaves)
			require.Equal(t, []string{"23", "47", "99"}, leaves)

			controls := ssa.MatchInstructionByOpcodesResident(prog.Program, ssa.SSAOpcodeIf, ssa.SSAOpcodeSwitch)
			require.NotEmpty(t, controls, "missing branch termination")
			if tc.hasSwitchInst {
				switches := 0
				for _, control := range controls {
					if control.GetOpcode() == ssa.SSAOpcodeSwitch {
						switches++
					}
				}
				require.Positive(t, switches, "frontend must lower this construct to Switch")
			}
		})
	}
}
