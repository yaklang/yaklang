package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestInvertedComparison(t *testing.T) {
	for _, tc := range []struct {
		op   ssa.BinaryOpcode
		want string
	}{
		{ssa.OpEq, "!="}, {ssa.OpNotEq, "=="},
		{ssa.OpLt, ">="}, {ssa.OpLtEq, ">"},
		{ssa.OpGt, "<="}, {ssa.OpGtEq, "<"},
	} {
		if got := comparisonText(tc.op, "read()", "x", true, true); got != "read() "+tc.want+" x" {
			t.Errorf("negated %s: %s", tc.op, got)
		}
		if tc.op == ssa.OpEq || tc.op == ssa.OpNotEq {
			continue
		}
		if got := comparisonText(tc.op, "x", "y", true, false); got != "!(x "+binaryOperator(tc.op)+" y)" {
			t.Fatalf("unordered operands must retain negation: %s", got)
		}
	}
}

func TestBranchComparisonEvaluatedOnce(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = call @probe_input [call]
  0x1001  v2:i64 = constant 0x7
  0x1002  v3:i64 = intrinsic @flags.cmp, v1, v2
  0x1003  v4:i1 = intrinsic @cond.e, v3
  0x1004  branch v4 -> b2, b3
block b2 @ 0x1005
  0x1005  call @other [call]
  0x1006  jump -> b3
block b3 @ 0x1007
  0x1007  return v2
`)
	_, body, _ := strings.Cut(text, "static ")
	if strings.Count(body, "probe_input(") != 1 || !strings.Contains(body, "if (probe_input() != 0x7ULL)") {
		t.Fatalf("expected one direct test of the call result:\n%s", body)
	}
}
