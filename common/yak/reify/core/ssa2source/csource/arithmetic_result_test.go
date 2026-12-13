package csource

import (
	"fmt"
	"strings"
	"testing"
)

func TestNumericOperandOfPointerPhi(t *testing.T) {
	for _, tc := range []struct{ op, operator string }{{"add", "+"}, {"sub", "-"}, {"mul", "*"}} {
		src := renderControlFlow(t, fmt.Sprintf(`block b1 @ 0x1000
  0x1000  v1:i64 = read_register %%rdi
  0x1001  v2:i64 = read_register %%rsi
  0x1002  v3:ptr64 = read_register %%rdx
  0x1003  branch v1 -> b2, b3
block b2 @ 0x1004
  0x1004  v4:ptr64 = %s v1, v2
  0x1005  write_register %%rax, v4
  0x1006  jump -> b4
block b3 @ 0x1007
  0x1007  write_register %%rax, v3
  0x1008  jump -> b4
block b4 @ 0x1009
  0x1009  v5:ptr64 = read_register %%rax
  0x100a  v6:i64 = load v5 [read_memory]
  0x100b  store v3, v6 [write_memory]
  0x100c  return v5`, tc.op))
		want := "(void *)((p0 " + tc.operator + " p1))"
		if !strings.Contains(src, want) {
			t.Errorf("%s: numeric input to pointer phi needs conversion:\n%s", tc.op, src)
		}
	}
}

func TestByteAddressPlusIntegerIsStillPointer(t *testing.T) {
	got := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:ptr64 = add v1, v2
  0x1003  return v3`)
	// Main wraps pointer sums in uintptr_t to avoid C pointer-overflow UB.
	if !strings.Contains(got, "(((uintptr_t)(p0)) + ((uintptr_t)(p1)))") || !strings.Contains(got, "return (void *)(uintptr_t)(") {
		t.Fatalf("unexpected conversion of a pointer sum:\n%s", got)
	}
}

func TestPassComputedSizeAsWord(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:ptr64 = add v1, v2
  0x1003  v4:ptr64 = copy v3
  0x1004  v5:i64 = constant 0x1
  0x1005  v6:ptr64 = add v4, v5
  0x1006  call @observe, v6 [call]
  0x1007  v7:ptr64 = call @malloc, v6 [call]
  0x1008  return v7`)
	for _, name := range []string{"observe", "malloc"} {
		if !strings.Contains(text, name+"(((p0 + p1) + 0x1ULL))") {
			t.Fatalf("size argument converted to an address:\n%s", text)
		}
	}
}
