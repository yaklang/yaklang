package lowir2ssa

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// The first argument is forwarded unchanged, the second was prepared in
// this block, and the callback itself occupies the third argument register.
// The earlier scratch register beyond the callback must not extend the list.
func TestCallbackForwardsUnchangedFirstInput(t *testing.T) {
	const body = `function apply @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x19
  0x1002  write_register %rcx, v2
  0x1003  branch v1 -> b2, b3
block b2 @ 0x1010
  0x1010  v3:i64 = read_register %rcx
  0x1011  write_register %rsi, v3
  0x1012  v4:i64 = read_register %rdx
  0x1013  v5:ptr64 = copy v4
  0x1014  call v5 [call]
  0x1015  return
block b3 @ 0x1020
  0x1020  return`
	for _, tc := range []struct {
		name, code string
		want       int
	}{
		{"forward", body, 2},
		{"target without cast", strings.Replace(body, "call v5", "call v4", 1), 2},
		{"sibling call", strings.Replace(body, "0x1020  return", "0x1020  call @other\n  0x1021  return", 1), 2},
		{"prior call", strings.Replace(body, "0x1010  v3:", "0x100f  call @other\n  0x1010  v3:", 1), 0},
		{"unused first input", strings.Replace(body, "branch v1", "branch v2", 1), 0},
		{"narrowed target", strings.Replace(body, "v5:ptr64 = copy", "v5:i32 = trunc", 1), 0},
		{"different target", strings.Replace(body, "read_register %rdx", "read_register %r8", 1), 0},
		{"first argument is callback", strings.Replace(body, "read_register %rdx", "read_register %rdi", 1), 0},
		{"no preparation", strings.Replace(body, "write_register %rsi", "write_register %rbx", 1), 0},
		{"hole before callback", strings.NewReplacer(
			"write_register %rsi", "write_register %rdx", "read_register %rdx", "read_register %rcx",
			"write_register %rcx", "write_register %r8", "read_register %rcx", "read_register %r8",
		).Replace(body), 0},
		{"explicit input", strings.Replace(body, "call v5", "call v5, v2", 1), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, _, program := convertAndRender(t, x86Header+tc.code)
			fn := program.GetFunction("apply", "")
			for _, bid := range fn.Blocks {
				block, _ := fn.GetBasicBlockByID(bid)
				for _, id := range block.Insts {
					inst, _ := fn.GetInstructionById(id)
					call, ok := ssa.ToCall(inst)
					if !ok {
						continue
					}
					callee, _ := fn.GetValueById(call.Method)
					if _, direct := ssa.ToFunction(callee); direct {
						continue
					}
					if len(call.Args) != tc.want || tc.want == 2 && call.Args[0] != fn.Params[0] {
						t.Fatalf("callback arguments = %v, expected %d:\n%s", call.Args, tc.want, text)
					}
					if tc.want > 0 {
						last, _ := fn.GetValueById(call.Args[tc.want-1])
						val, ok := ssa.ToConstInst(last)
						if !ok {
							t.Fatalf("callback lost the prepared constant:\n%s", text)
						}
						if n, ok := constInteger(val); !ok || n != 0x19 {
							t.Fatalf("callback lost the prepared constant:\n%s", text)
						}
					}
					return
				}
			}
			t.Fatalf("missing callback:\n%s", text)
		})
	}
}
