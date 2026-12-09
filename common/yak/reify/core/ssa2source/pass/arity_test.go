package pass_test

import (
	. "github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/pass"
	"testing"
)

func TestTrimInternalCallsUsesRecoveredArity(t *testing.T) {
	program := parseSSA(t, `zero
type: () -> void
entry_0:
    ret

six <i64> (1) a0, <i64> (2) a1, <i64> (3) a2, <i64> (4) a3, <i64> (5) a4, <i64> (6) a5
type: (i64, i64, i64, i64, i64, i64) -> void
entry_0:
    ret <i64> a0, <i64> a1, <i64> a2, <i64> a3, <i64> a4, <i64> a5

caller
type: () -> void
entry_0:
    <any> t1 = call <any> zero (<i64> 1, <i64> 2) binding[] member[]
    <any> t2 = call <any> six (<i64> 1, <i64> 2, <i64> 3, <i64> 4, <i64> 5, <i64> 6, <i64> 7) binding[] member[]
    ret`)
	zeroCall := findCall(t, program, "zero")
	sixCall := findCall(t, program, "six")

	TrimInternalCalls(program)
	// The callee has no parameters to derive an arity from, so the call keeps
	// the arguments it was lifted with. The emitter maps them onto the
	// recovered signature and would otherwise pad them with zeros.
	if len(zeroCall.Args) != 2 {
		t.Fatalf("zero-parameter call args = %d, want 2", len(zeroCall.Args))
	}
	if len(sixCall.Args) != 6 {
		t.Fatalf("six-parameter call args = %d", len(sixCall.Args))
	}
}

func TestTrimInternalCallsPreservesEightArguments(t *testing.T) {
	program := parseSSA(t, `eight <i64> (1) a0, <i64> (2) a1, <i64> (3) a2, <i64> (4) a3, <i64> (5) a4, <i64> (6) a5, <i64> (7) a6, <i64> (8) a7
type: (i64, i64, i64, i64, i64, i64, i64, i64) -> i64
entry_0:
    ret <i64> a7

caller
type: () -> void
entry_0:
    <any> t1 = call <any> eight (<i64> 1, <i64> 2, <i64> 3, <i64> 4, <i64> 5, <i64> 6, <i64> 7, <i64> 8, <i64> 9) binding[] member[]
    ret`)
	eightCall := findCall(t, program, "eight")
	TrimInternalCalls(program)
	if len(eightCall.Args) != 8 {
		t.Fatalf("eight-parameter call args = %d, want 8", len(eightCall.Args))
	}
}
