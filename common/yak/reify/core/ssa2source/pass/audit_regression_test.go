package pass_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	. "github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/pass"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// TestAuditSEM06SimplifyPartialWritesPreservesHighBytes guards SEM-06:
// (old & ~0xff) | (src & 0xff) must NOT drop old's non-zero upper bytes or
// strip src's & 0xff mask!
func TestAuditSEM06SimplifyPartialWritesPreservesHighBytes(t *testing.T) {
	program := parseSSA(t, `keep_high <i64> (1) src
type: (i64) -> i64
entry_0:
    <i64> t0 = <i64> 0x123400
    <i64> t1 = <i64> t0 and-not <i64> 0xff
    <i64> t2 = <i64> src and <i64> 0xff
    <i64> t3 = <i64> t1 or <i64> t2
    ret <i64> t3`)
	SimplifyPartialWrites(program)
	text, err := ssa2source.RenderText(context.Background(), program)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "0x123400") || !strings.Contains(text, "0xff") {
		t.Fatalf("SimplifyPartialWrites dropped non-zero high bytes:\n%s", text)
	}
}

// TestAuditSEM06SummaryZeroArityPreservesCallArgs guards SEM-06:
// trimInternalCallsOn must not strip arguments of a callee whose recorded
// summary arity is 0 (e.g. -O0 stack-parameter function).
func TestAuditSEM06SummaryZeroArityPreservesCallArgs(t *testing.T) {
	program := parseSSA(t, `caller <i64> (1) x
type: (i64) -> i64
entry_0:
    <any> t1 = call <any> stack_callee (<i64> x) binding[] member[]
    ret <any> t1`)
	summary := NewProgramSummary()
	summary.Funcs["stack_callee"] = FunctionSummary{Arity: 0}
	summary.Finalize()

	var fns []*ssa.Function
	program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		fns = append(fns, fn)
		return true
	})
	if err := summary.ApplyFunctions(fns, nil, "trim-internal-calls"); err != nil {
		t.Fatalf("ApplyFunctions: %v", err)
	}
	c := findCall(t, program, "stack_callee")
	if len(c.Args) != 1 {
		t.Fatalf("ApplyFunctions stripped arguments for zero-arity callee: args=%d, want 1", len(c.Args))
	}
}
