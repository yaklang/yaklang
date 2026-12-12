package csource

import (
	"strings"
	"testing"
)

func TestPointerEqualityUsesCompatibleTypes(t *testing.T) {
	for _, tc := range []struct{ rhs, condition, want string }{
		{"v2:ptr64 = read_register %rsi", "e", "p0 == p1"},
		{"v2:i64 = constant 0x0", "ne", "p0 != 0"},
		{"v2:i64 = constant 0x15", "e", "(uint64_t)(p0) == 0x15ULL"},
		{"v2:ptr64 = read_register %rsi", "b", "(uint64_t)(p0) < (uint64_t)(p1)"},
	} {
		text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  `+tc.rhs+`
  0x1002  v3:i64 = intrinsic @flags.cmp, v1, v2
  0x1003  v4:i1 = intrinsic @cond.`+tc.condition+`, v3
  0x1004  return v4`)
		if !strings.Contains(text, tc.want) {
			t.Errorf("want %s in:\n%s", tc.want, text)
		}
	}
}
