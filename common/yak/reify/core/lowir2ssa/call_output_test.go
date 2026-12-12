package lowir2ssa

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

const pairForward = x86Header + `function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = constant 0x31
  0x1001  write_register %rdx, v1
  0x1002  call @producer [call]
  0x1003  v2:i64 = read_register %rdx
  0x1003  write_register %rsi, v2
  0x1004  v3:i32 = read_register %eax
  0x1004  write_register %edi, v3
  0x1005  call @consume [call]
  0x1006  return`

func TestPostCallRegister(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		warn         bool
	}{
		{"pair", pairForward, true},
		{"partial write", strings.Replace(pairForward, "write_register %rsi", "write_register %sil", 1), false},
		{"narrow source", strings.Replace(pairForward, "v2:i64 = read_register %rdx", "v2:i32 = read_register %edx", 1), false},
		{"saved", strings.Replace(pairForward, "saved=rbp", "saved=rdx,rbp", 1), false},
		{"overwrite", strings.Replace(pairForward, "  0x1003  v2", "  0x1003  write_register %rdx, v1\n  0x1003  v2", 1), false},
		{"no result", strings.Replace(pairForward, "%eax", "%ecx", 1), false},
		{"overlap", strings.Replace(pairForward, "write_register %rsi", "write_register %rax", 1), false},
		{"same destination", strings.Replace(pairForward, "write_register %edi", "write_register %esi", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ir, err := lowirtext.Parse(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			r, err := Convert(context.Background(), ir, WithMachineModel())
			if err != nil {
				t.Fatal(err)
			}
			defer r.Program.Cache.CloseWithoutSave()
			got := false
			for _, d := range r.Diagnostics {
				if d.Partial && d.Code == "lowir2ssa-post-call-register" && strings.Contains(d.Message, "rdx at 0x1003") && strings.Contains(d.Message, "0x1002") {
					got = true
				}
			}
			if got != tc.warn {
				t.Fatalf("diagnostics: %+v", r.Diagnostics)
			}
		})
	}
}
