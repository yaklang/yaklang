package lowir2ssa

import (
	"strings"
	"testing"
)

func TestTailCallForwardsUntouchedRegistersAndUsesRewrittenSlots(t *testing.T) {
	for _, tc := range []struct {
		name string
		ir   string
		want string
	}{
		{
			name: "x86 shuffle",
			ir: x86Header + `function wrapper @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rcx
  0x1001  write_register %r8, v1
  0x1002  v2:i64 = read_register %rdx
  0x1003  write_register %rcx, v2
  0x1004  v3:i64 = read_register %rsi
  0x1005  write_register %rdx, v3
  0x1006  v4:i64 = constant 0x0
  0x1007  write_register %rsi, v4
  0x1008  jump 0x2000`,
			want: "sub_0x2000(arg0, 0x0, arg1, arg2, arg3, arg5)",
		},
		{
			name: "arm64 sparse rewrite",
			ir: arm64Header + `function wrapper @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %x2
  0x1004  write_register %x5, v1
  0x1008  jump 0x2000`,
			want: "sub_0x2000(arg0, arg1, arg2, arg3, arg4, arg2, arg6, arg7)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, src, _ := convertAndRender(t, tc.ir)
			if !strings.Contains(src, tc.want) {
				t.Fatalf("missing %s:\n%s", tc.want, src)
			}
		})
	}
}
