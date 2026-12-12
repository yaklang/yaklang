package csource

import (
	"strings"
	"testing"
)

func TestFirstStoreStaysInItsBranch(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  branch v2 -> b2, b3
block b2 @ 0x1003
  0x1003  store v1, v2 [write_memory]
  0x1004  return v2
block b3 @ 0x1005
  0x1005  v3:i64 = constant 0x2a
  0x1006  return v3
`)
	branch, store := strings.Index(text, "if ("), strings.Index(text, " = p1;")
	if branch < 0 || store <= branch || strings.Count(text, " = p1;") != 1 ||
		strings.Index(text, "return p1;") <= store || !strings.Contains(text, "return 0x2aULL;") {
		t.Fatalf("the store belongs to the nonzero path:\n%s", text)
	}
}
