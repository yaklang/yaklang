package csource

import (
	"strings"
	"testing"
)

func TestPostCallMemory(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x7
  0x1002  store v1, v2 [write_memory]
  0x1003  call @modify, v1 [call]
  0x1004  v3:i64 = load v1 [read_memory]
  0x1005  return v3
`)
	if strings.Count(text, "*)(p0)") != 2 || strings.Contains(text, "return 0x7") {
		t.Fatalf("a call can change its pointee:\n%s", text)
	}
}
