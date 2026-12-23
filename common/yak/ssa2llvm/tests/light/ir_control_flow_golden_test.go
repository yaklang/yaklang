package light

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa2llvm/runtime/abi"
)

// Golden compile-only cases for the IR shapes behind the #5720 regressions.
// Each case must pass LLVM verification; runtime behavior is covered by the
// full suite.
func TestLight_IRGolden_ControlFlowShapes(t *testing.T) {
	t.Run("closure_writeback", func(t *testing.T) {
		ir := compileToIR(t, `
files = []
add = (skip, path) => {
	if skip { return }
	files = append(files, path)
}
add(false, "file")
println(files[0])`, nil)
		require.Regexp(t, `store i64 [^\n]+, ptr %fv_ptr_`, ir)
	})

	t.Run("conditional_defer", func(t *testing.T) {
		ir := compileToIR(t, `
func check(run) {
	if run { defer println(1) }
	println(2)
}`, nil)
		require.Contains(t, ir, "br i1 %defer_armed_")
	})

	t.Run("try_catch_finally", func(t *testing.T) {
		ir := compileToIR(t, `
try {
	panic(7)
} catch err {
	println(err)
} finally {
	println("done")
}`, nil)
		require.Contains(t, ir, "yak_catch_panic_")
		requireIRContainsGlobalCString(t, ir, "done")
	})

	t.Run("loop_member_update", func(t *testing.T) {
		ir := compileToIR(t, `
func update(values) {
	for i = 0; i < len(values); i++ {
		values[i] = values[i] + i
	}
}`, nil)
		require.Contains(t, ir, "br i1")
		require.Contains(t, ir, "call i64 @"+abi.RuntimeGetFieldSymbol)
		require.Contains(t, ir, "call void @"+abi.RuntimeSetFieldSymbol)
	})
}
