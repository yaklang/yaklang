package csource

import (
	"strings"
	"testing"
)

func TestSignBitBranchBecomesNegativeComparison(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i32 = read_register %edi
  0x1001  v2:i64 = sext v1
  0x1002  v3:i64 = constant 0x1f
  0x1003  v4:i64 = lshr v2, v3
  0x1004  v5:i64 = constant 0x1
  0x1005  v6:i64 = and v4, v5
  0x1006  v7:i64 = constant 0x0
  0x1007  v8:i1 = eq v6, v7
  0x1008  v9:i1 = not v8
  0x1009  branch v9 -> b2
block b2 @ 0x100a
  0x100a  return v1
`)
	if strings.Contains(text, ">> 0x1fULL") || strings.Contains(text, "& 0x1ULL") {
		t.Fatalf("sign-bit mask survived:\n%s", text)
	}
	if !strings.Contains(text, "< 0") || strings.Contains(text, "!(((") {
		t.Fatalf("expected a signed negative test:\n%s", text)
	}
}

func TestBooleanNotBranchFlipsComparison(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x0
  0x1002  v3:i1 = eq v1, v2
  0x1003  v4:i1 = not v3
  0x1004  branch v4 -> b2
block b2 @ 0x1005
  0x1005  return v1
`)
	if strings.Contains(text, "!((v1 == 0))") || strings.Contains(text, "!(v1 == 0)") {
		t.Fatalf("negated equality survived:\n%s", text)
	}
	if !strings.Contains(text, "p0 != 0") {
		t.Fatalf("expected direct inequality:\n%s", text)
	}
}
