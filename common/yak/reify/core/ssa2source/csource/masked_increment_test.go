package csource

import (
	"strings"
	"testing"
)

func TestMaskedIncrementComparison(t *testing.T) {
	const body = `block b1 @ 0x1000
  0x1000  v16:i64 = read_register %rdi
  0x1000  v1:i64 = add v16, v16
  0x1000  call @observe, v1, v1, v1 [call]
  0x1001  v2:i32 = trunc v1
  0x1002  v3:i64 = zext v2
  0x1003  v4:i32 = trunc v3
  0x1004  v5:i32 = constant 0x7f
  0x1005  v6:i32 = and v4, v5
  0x1006  v7:i64 = zext v6
  0x1007  v8:i32 = trunc v7
  0x1008  v9:i32 = constant 0x1
  0x1009  v10:i32 = add v8, v9
  0x100a  v11:i64 = zext v10
  0x100b  v12:i8 = trunc v11
  0x100c  v13:i8 = constant 0x1
  0x100d  v14:i64 = intrinsic @flags.cmp, v12, v13
  0x100e  v15:i1 = intrinsic @cond.le, v14
  0x100f  return v15`
	for _, tc := range []struct{ name, from, to, want string }{
		{"endpoints", "", "", "((p0 & 0x7fULL) == 0) || ((p0 & 0x7fULL) == 0x7fULL)"},
		{"interior", "cond.le", "cond.g", "((p0 & 0x7fULL) != 0) && ((p0 & 0x7fULL) != 0x7fULL)"},
		{"different mask", "0x7f", "0xff", ""},
		{"different increment", "v9:i32 = constant 0x1", "v9:i32 = constant 0x2", ""},
		{"unsigned comparison", "cond.le", "cond.be", ""},
		{"different bound", "v13:i8 = constant 0x1", "v13:i8 = constant 0x2", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := renderControlFlow(t, strings.Replace(body, tc.from, tc.to, 1))
			_, args, ok := strings.Cut(s, "    observe(")
			name, _, _ := strings.Cut(args, ",")
			if !ok || !validIdentifier(name) {
				t.Fatalf("missing saved input:\n%s", s)
			}
			want := strings.ReplaceAll(tc.want, "p0", name)
			if want != "" && !strings.Contains(s, want) || want == "" && (strings.Contains(s, " || ") || strings.Contains(s, " && ")) {
				t.Fatalf("unexpected comparison:\n%s", s)
			}
		})
	}
}
