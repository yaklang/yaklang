package csource

import (
	"strings"
	"testing"
)

func TestPrivateExitBeforeSharedBreak(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:i64 = read_register %rdx
  0x1003  jump -> b2
block b2 @ 0x1004
  0x1004  branch v2 -> b3, b5
block b3 @ 0x1005
  0x1005  branch v3 -> b2, b4
block b4 @ 0x1006
  0x1006  store v1, v2 [write_memory]
  0x1007  jump -> b5
block b5 @ 0x1008
  0x1008  store v1, v3 [write_memory]
  0x1009  return v3
`)
	if strings.Contains(text, "goto ") || strings.Count(text, "while (1)") != 1 ||
		strings.Count(text, "break;") != 2 || strings.Count(text, " = p1;") != 1 ||
		strings.Count(text, " = p2;") != 1 {
		t.Fatalf("expected a private store on one break and a shared store after the loop:\n%s", text)
	}
}
