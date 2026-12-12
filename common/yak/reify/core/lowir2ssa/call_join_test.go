package lowir2ssa

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestCallResultsAtJoin(t *testing.T) {
	text, _, program := convertAndRender(t, x86Header+`function choose @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x7
  0x1002  write_register %rax, v2
  0x1003  branch v1 -> b2, b3
block b2 @ 0x1010
  0x1010  call @left [call]
  0x1011  jump -> b4
block b3 @ 0x1020
  0x1020  call @right [call]
  0x1021  jump -> b4
block b4 @ 0x1030
  0x1030  v3:i64 = read_register %rax
  0x1031  call @consume, v3 [call]
  0x1032  return v3
`)
	fn := program.GetFunction("choose", "")
	got := map[string]bool{}
	var consumed, returned int64
	for _, id := range fn.Blocks {
		block, _ := fn.GetBasicBlockByID(id)
		for _, iid := range block.Insts {
			inst, _ := fn.GetInstructionById(iid)
			if call, ok := ssa.ToCall(inst); ok {
				callee, _ := fn.GetValueById(call.Method)
				if callee.GetName() == "consume" && len(call.Args) == 1 {
					consumed = call.Args[0]
				}
			}
			if ret, ok := ssa.ToReturn(inst); ok {
				if len(ret.Results) != 1 {
					t.Fatalf("missing return value:\n%s", text)
				}
				returned = ret.Results[0]
				phi, ok := ssa.ToPhi(ret.GetValues()[0])
				if !ok || len(phi.Edge) != 2 {
					t.Fatalf("return register lost branch inputs:\n%s", text)
				}
				for _, input := range phi.GetValues() {
					if call, ok := ssa.ToCall(input); ok {
						callee, _ := fn.GetValueById(call.Method)
						got[callee.GetName()] = true
					}
				}
			}
		}
	}
	if consumed != returned || !got["left"] || !got["right"] {
		t.Fatalf("expected both return values, got %v:\n%s", got, text)
	}
}
