package csource

import (
	"strings"
	"testing"
)

func TestCarryCheckedPointerAddition(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:ptr64 = add v1, v2
  0x1003  v4:i64 = intrinsic @flags.add, v1, v2, v3
  0x1004  v5:i1 = intrinsic @cond.b, v4
  0x1005  return v5`)
	if !strings.Contains(text, "(uint64_t)(p0) + p1") || !strings.Contains(text, " < ") {
		t.Fatalf("carry comparison needs integer addition:\n%s", text)
	}
}

func TestNarrowAddFlagsUseWrappedResult(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i8 = read_register %dil
  0x1001  v2:i8 = read_register %sil
  0x1002  v3:i8 = add v1, v2
  0x1003  v4:i64 = intrinsic @flags.add, v1, v2, v3
  0x1004  v5:i1 = intrinsic @cond.be, v4
  0x1005  return v5`)
	if !strings.Contains(text, "((p0 + p1) & 0xffULL) < (p0 & 0xffULL)") || !strings.Contains(text, "== 0") {
		t.Fatalf("narrow add flags must discard high bits:\n%s", text)
	}
}
