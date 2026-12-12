package csource

import (
	"strings"
	"testing"
)

func TestReloadPreservesStoredRegisterValue(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:i32 = load v1 [read_memory]
  0x1003  write_register %edx, v3
  0x1004  v4:i32 = read_register %edx
  0x1005  store v2, v4 [write_memory]
  0x1006  write_register %rdi, v2
  0x1007  call @modify
  0x1008  v5:i32 = load v2 [read_memory]
  0x1009  return v5
`)
	before, after, called := strings.Cut(text, "modify(p1)")
	src, dst := strings.Index(before, "*)(p0)"), strings.Index(before, "*)(p1)")
	if !called || src < 0 || dst <= src || !strings.Contains(after, "*)(p1)") {
		t.Fatalf("original read must precede the store and reload:\n%s", text)
	}
}

// A call can modify the destination. Reusing the first read as the second
// SSA operand would fold the xor to zero even when the values differ.
func TestReloadPreservesIndependentReads(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:i64 = load v1 [read_memory]
  0x1003  store v2, v3 [write_memory]
  0x1004  write_register %rdi, v2
  0x1005  call @modify
  0x1006  v4:i64 = load v2 [read_memory]
  0x1007  v5:i64 = xor v3, v4
  0x1008  return v5
`)
	_, after, called := strings.Cut(text, "modify(p1)")
	if !called || !strings.Contains(after, "*)(p1)") || !strings.Contains(after, " ^ ") {
		t.Fatalf("the reload must be independent of the first read:\n%s", text)
	}
}
