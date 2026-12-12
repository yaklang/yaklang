package csource

import (
	"fmt"
	"strings"
	"testing"
)

func TestSubregisterSelfTest(t *testing.T) {
	for _, tc := range []struct{ reg, typ, mask string }{{"dil", "i8", "0xffULL"}, {"di", "i16", "0xffffULL"}, {"edi", "i32", "0xffffffffULL"}} {
		for _, cc := range []string{"e", "ne"} {
			text := renderControlFlow(t, fmt.Sprintf(`block b1 @ 0x1000
  0x1000  v1:%[1]s = read_register %%%[2]s
  0x1001  v2:%[1]s = read_register %%%[2]s
  0x1002  v3:i64 = intrinsic @flags.test, v1, v2
  0x1003  v4:i1 = intrinsic @cond.%[3]s, v3
  0x1004  return v4`, tc.typ, tc.reg, cc))
			if !strings.Contains(text, " & "+tc.mask) {
				t.Errorf("expected low bits of %s for %s:\n%s", tc.reg, cc, text)
			}
		}
	}
}
