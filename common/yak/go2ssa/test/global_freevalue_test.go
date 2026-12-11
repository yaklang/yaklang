package test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

// A closure that reads a package global must resolve the global directly from
// the static member table.  The old builder copied every package global into
// the function scope, so each copied name became a FreeValue, then propagated
// as a SideEffect and merged into Phi rows at branch joins.  A package global
// is not a closure variable: no value reached through the global name may be a
// FreeValue, and the closure captures nothing.
func TestGoClosureReadsPackageGlobalWithoutFreeValue(t *testing.T) {
	buildGoProgram(t, map[string]string{
		"main.go": `package main

var counter = 41

func main() {
	bump := func() { counter++ }
	bump()
	println(counter)
}
`,
	}, func(t *testing.T, prog *ssaapi.Program) {
		for _, v := range prog.Ref("counter") {
			require.NotEqual(t, "FreeValue", v.GetOpcode(), "a package global must not be captured as a free value")
		}

		bump := prog.Ref("bump")
		require.Len(t, bump, 1)
		fn, ok := bump[0].GetSSAInst().(*ssa.Function)
		require.True(t, ok, "bump must be a function value")
		require.Empty(t, fn.FreeValues, "the closure captures no variable")
	})
}
