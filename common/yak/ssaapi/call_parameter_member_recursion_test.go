package ssaapi

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A self-recursive callee used to synthesize one more member hop per recursion
// from its own growing ParameterMembers: Walk(v, n.left) inside Walk(v, n)
// turned the members produced by the previous recursion into new ones.
// common/javascript/walk.go:Walk reached 3.88M members and 6.4GB before the OOM
// killer, and ir_offsets grew to 8.2M rows from that one 400-byte function.
//
// The guards bound the chain: a self-recursive callee keeps only the members the
// callee already has, and any chain stops at maxParameterMemberDepth /
// maxFunctionParameterMembers. Real cross-procedural taint is one to three hops.
// The test parses the real file, which is the exact shape that exploded.
func TestCallParameterMemberRecursionStops(t *testing.T) {
	src, err := os.ReadFile("../../javascript/walk.go")
	require.NoError(t, err)

	started := time.Now()
	prog, err := Parse(string(src), WithLanguage(ssaconfig.GO))
	require.NoError(t, err)
	elapsed := time.Since(started)
	require.Less(t, elapsed, 2*time.Second,
		"self-recursive member synthesis must stop quickly, took %v", elapsed)

	largest, total := 0, 0
	prog.Program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn == nil {
			return true
		}
		if n := len(fn.ParameterMembers); n > largest {
			largest = n
		}
		total += len(fn.ParameterMembers)
		return true
	})
	require.LessOrEqual(t, largest, 64,
		"one function must not accumulate unbounded parameter members: largest=%d total=%d", largest, total)
}

// The depth cap must not break ordinary member chains: `n.a.b.c` is a
// three-hop chain and has to stay reachable through a rule.
func TestCallParameterMemberDeepChainStillReachable(t *testing.T) {
	const src = `package main

type leaf struct{ c string }
type mid struct{ b *leaf }
type node struct{ a *mid }

func sink(any) {}

func taint(n *node) {
	sink(n.a.b.c)
}
`
	prog, err := Parse(src, WithLanguage(ssaconfig.GO))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`sink(* as $v)`)
	require.NoError(t, err)
	require.NotEmpty(t, res.GetValues("v"), "three-hop member chain must reach the sink")
}
