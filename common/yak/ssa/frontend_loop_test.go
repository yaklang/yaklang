//go:build !irify_exclude

package ssa_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Check the cycle itself, not just the presence of unrelated Loop and Phi
// instructions. The second input must read and advance the same header phi.
func TestFrontendLoopPhi(t *testing.T) {
	for _, tc := range []struct {
		lang  ssaconfig.Language
		code  string
		start int64
	}{
		{ssaconfig.SWIFT, `func count(_ n: Int) -> Int {
    var i = 0
    while i < n { i += 1 }
    return i
}`, 0},
		{ssaconfig.OBJC, `int count(int n) {
    int i = 0;
    for (; i < n; ++i) {}
    return i;
}`, 0},
		{ssaconfig.PERL, `sub count {
    my ($n) = @_;
    my $i = 0;
    until ($i >= $n) { ++$i; }
    return $i;
}`, 0},
		// Comprehensions advance the destination list's one-based index.
		{ssaconfig.ERLANG, "-module(demo).\ncopy(Items) -> [X || X <- Items].\n", 1},
		{ssaconfig.RUBY, `def count(n)
  i = 0
  while i < n
    i += 1
  end
  i
end
`, 0},
		{ssaconfig.R, `count <- function(n) {
  i <- 0
  while (i < n) { i <- i + 1 }
  i
}`, 0},
		{ssaconfig.FORTRAN, `integer function count(n) result(i)
  integer, intent(in) :: n
  i = 0
  do while (i < n)
    i = i + 1
  end do
end function count
`, 0},
	} {
		t.Run(string(tc.lang), func(t *testing.T) {
			p, err := ssaapi.Parse(tc.code, ssaapi.WithLanguage(tc.lang), ssaapi.WithMemory(), ssaapi.WithStrictMode(true))
			require.NoError(t, err)
			defer p.Close()
			require.False(t, p.Program.CompileDiagnostics().Incomplete())
			for _, diag := range p.GetErrors() {
				require.NotEqual(t, ssa.Error, diag.Kind, diag.String())
			}
			loops := ssa.MatchInstructionByOpcodesResident(p.Program, ssa.SSAOpcodeLoop)
			require.Len(t, loops, 1)
			loop := loops[0].(*ssa.Loop)
			require.NotEqual(t, loop.Body, loop.Exit)
			header := loop.GetBlock()
			require.Len(t, header.Preds, 2)
			require.Contains(t, header.Succs, loop.Body)
			require.Contains(t, header.Succs, loop.Exit)
			require.NotEmpty(t, header.Phis)
			var counter *ssa.Phi
			for _, id := range header.Phis {
				value, ok := loop.GetValueById(id)
				require.True(t, ok)
				phi, ok := ssa.ToPhi(value)
				require.True(t, ok)
				edges := phi.GetValues()
				require.Len(t, edges, 2)
				start, ok := ssa.EvalConstIntValue(edges[0])
				if !ok || start != tc.start {
					continue
				}
				step, ok := ssa.ToBinOp(edges[1])
				if !ok || step.Op != ssa.OpAdd || step.X != phi.GetId() {
					continue
				}
				delta, ok := step.GetValueById(step.Y)
				require.True(t, ok)
				one, ok := ssa.EvalConstIntValue(delta)
				require.True(t, ok)
				require.Equal(t, int64(1), one)
				counter = phi
			}
			require.NotNil(t, counter, "no loop-carried counter phi")
			if tc.lang != ssaconfig.ERLANG {
				results := loop.GetFunc().ReturnValue()
				require.Len(t, results, 1)
				require.Equal(t, counter.GetId(), results[0].GetId(), "must return the final counter")
			}
		})
	}
}
