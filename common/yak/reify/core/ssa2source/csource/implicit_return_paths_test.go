package csource

import (
	"strings"
	"testing"
)

func TestImplicitReturnPaths(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  branch v1 -> b3, b2
block b2 @ 0x1002
  0x1002  return
block b3 @ 0x1003
  0x1003  call @produce [call]
  0x1004  return
`)
	if !strings.Contains(text, "return 0;") || strings.Count(text, "return produce(") != 1 {
		t.Fatalf("the empty path has no return register write:\n%s", text)
	}
}
