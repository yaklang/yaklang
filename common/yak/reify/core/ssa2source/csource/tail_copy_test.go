package csource

import (
	"strings"
	"testing"
)

func TestTailCopySharedSmallReturn(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi [read_register]
  0x1001  v2:i64 = read_register %rsi [read_register]
  0x1002  v3:i64 = read_register %rdx [read_register]
  0x1003  v4:i64 = read_register %rcx [read_register]
  0x1004  branch v1 -> b2, b3
block b2 @ 0x1005
  0x1005  branch v2 -> b4, b5
block b3 @ 0x1006
  0x1006  jump -> b4
block b4 @ 0x1007
  0x1007  return v3
block b5 @ 0x1008
  0x1008  return v4
`)
	if strings.Contains(text, "goto ") || strings.Count(text, "return ") < 3 {
		t.Fatalf("expected shared return to be duplicated without goto:\n%s", text)
	}
}
