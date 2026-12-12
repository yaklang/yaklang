package csource

import (
	"strings"
	"testing"
)

func TestTemporaryLivesThroughInlinedReaders(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:i64 = constant 0x7
  0x1003  v4:i64 = udiv v1, v3
  0x1004  v5:i64 = xor v4, v3
  0x1005  v6:i64 = udiv v2, v3
  0x1006  v7:i64 = add v5, v6
  0x1007  return v7
`)
	var names []string
	for _, line := range strings.Split(text, "\n") {
		lhs, rhs, ok := strings.Cut(strings.TrimSpace(line), " = ")
		if ok && strings.Contains(rhs, " / ") {
			names = append(names, lhs)
		}
	}
	if len(names) != 2 || names[0] == names[1] {
		t.Fatalf("both quotients must survive until the return:\n%s", text)
	}
}
