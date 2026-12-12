package lowir2ssa

import (
	"strings"
	"testing"
)

func TestDivHighWordClearedBySubregisterXor(t *testing.T) {
	const body = `function divide @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = read_register %edx
  0x1000  v2:i32 = read_register %edx
  0x1000  v3:i32 = xor v1, v2
  0x1000  write_register %edx, v3
  0x1002  v4:i64 = read_register %rdx
  0x1002  v5:i64 = constant 0x80
  0x1002  v6:i64 = read_register %rdi
  0x1002  v7:i64 = intrinsic @x86.div.quot, v4, v5, v6
  0x1004  return v7`
	ir, src, _ := convertAndRender(t, x86Header+body)
	if strings.Contains(ir, "x86.div.quot") || !strings.Contains(src, "/") {
		t.Fatalf("zero high word did not lower to division:\n%s\n%s", ir, src)
	}
	other := strings.Replace(body, "v2:i32 = read_register %edx", "v2:i32 = read_register %ecx", 1)
	ir, _, _ = convertAndRender(t, x86Header+other)
	if !strings.Contains(ir, "x86.div.quot") {
		t.Fatalf("XOR of distinct registers does not prove a zero high word:\n%s", ir)
	}
}
