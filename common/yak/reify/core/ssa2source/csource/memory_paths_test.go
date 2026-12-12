package csource

import (
	"strings"
	"testing"
)

func TestMemoryPathsSibling(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:i64 = constant 0x7
  0x1003  store v1, v3 [write_memory]
  0x1004  branch v2 -> b3, b2
block b2 @ 0x1005
  0x1005  v4:i64 = load v1 [read_memory]
  0x1006  return v4
block b3 @ 0x1007
  0x1007  v5:i64 = constant 0x9
  0x1008  store v1, v5 [write_memory]
  0x1009  return v3
`)
	if strings.Contains(text, "return 0x9") || strings.Count(text, "*)(p0)") < 3 && strings.Count(text, "return 0x7") < 2 {
		t.Fatalf("a sibling's store was forwarded to the load:\n%s", text)
	}
}

func TestMemoryPathsJoin(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  branch v2 -> b3, b2
block b2 @ 0x1003
  0x1003  v3:i64 = constant 0x7
  0x1004  store v1, v3 [write_memory]
  0x1005  jump -> b4
block b3 @ 0x1006
  0x1006  v4:i64 = constant 0x9
  0x1007  store v1, v4 [write_memory]
  0x1008  jump -> b4
block b4 @ 0x1009
  0x1009  v5:i64 = load v1 [read_memory]
  0x100a  call @consume, v5 [call]
  0x100b  return v5
`)
	if !strings.Contains(text, "consume(v") || strings.Contains(text, "return 0x") {
		t.Fatalf("a join must reload from the selected store:\n%s", text)
	}
}
