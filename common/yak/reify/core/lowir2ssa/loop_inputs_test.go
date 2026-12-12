package lowir2ssa

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestLoopExitDoesNotFeedBackedge(t *testing.T) {
	const body = `function poll @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x11
  0x1002  write_register %r12, v2
  0x1003  v3:ptr64 = constant 0x8000
  0x1004  store v3, v2 [write_memory]
  0x1005  jump -> b2
block b2 @ 0x1010
  0x1010  v4:i64 = read_register %r12
  0x1011  v5:i64 = load v3 [read_memory]
  0x1012  branch v1 -> b3, b4
block b3 @ 0x1020
  0x1020  v6:i64 = constant 0x2b
  0x1021  write_register %r12, v6
  0x1022  store v3, v6 [write_memory]
  0x1023  return v4, v5
block b4 @ 0x1030
  0x1030  v7:i64 = constant 0x03
  0x1031  write_register %r9, v7
  0x1032  jump -> b2`
	// Reversing the condition changes which of the exit and the latch is
	// visited first. Only a store on the latch may become the next value.
	for _, order := range []string{"b3, b4", "b4, b3"} {
		for _, write := range []bool{false, true} {
			ir := strings.Replace(body, "b3, b4", order, 1)
			if write {
				ir = strings.Replace(ir, "  0x1032  jump", `  0x1032  write_register %r12, v7
  0x1033  store v3, v7 [write_memory]
  0x1034  jump`, 1)
			}
			text, _, program := convertAndRender(t, x86Header+ir)
			fn := program.GetFunction("poll", "")
			var results []ssa.Value
			for _, id := range fn.Blocks {
				block, _ := fn.GetBasicBlockByID(id)
				for _, id := range block.Insts {
					inst, _ := fn.GetInstructionById(id)
					if ret, ok := ssa.ToReturn(inst); ok {
						for _, id := range ret.Results {
							value, _ := fn.GetValueById(id)
							results = append(results, value)
						}
					}
				}
			}
			if len(results) != 2 {
				t.Fatalf("missing loop values:\n%s", text)
			}
			for _, result := range results {
				values := []int64{result.GetId()}
				if phi, ok := ssa.ToPhi(result); ok {
					values = phi.Edge
				}
				if len(values) == 0 || write && len(values) != 2 {
					t.Fatalf("lost loop value:\n%s", text)
				}
				for i, id := range values {
					want := int64(17)
					if i > 0 && write {
						want = 3
					}
					v, _ := fn.GetValueById(id)
					if got, ok := constIntegerValue(v); !ok || got != want {
						t.Fatalf("order %s, latch writes %v: edge %d got %v want %d:\n%s", order, write, i, got, want, text)
					}
				}
			}
		}
	}
}

func TestLoopEntryIgnoresSiblingRegister(t *testing.T) {
	text, _, _ := convertAndRender(t, x86Header+`function poll @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x11
  0x1002  write_register %r12, v2
  0x1003  branch v1 -> b2, b3
block b2 @ 0x1010
  0x1010  v3:i64 = constant 0x2b
  0x1011  write_register %r12, v3
  0x1012  return v3
block b3 @ 0x1020
  0x1020  v4:i64 = read_register %r12
  0x1021  branch v1 -> b3, b4
block b4 @ 0x1030
  0x1030  return v4`)
	if strings.Contains(text, "phi [43") || !strings.Contains(text, "phi [17") && !strings.Contains(text, "ret <i64> 17") {
		t.Fatalf("loop must enter with the dominating register value:\n%s", text)
	}
}
