package pass

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestFoldReturnTailsPreservesExplicitReturns(t *testing.T) {
	for _, tc := range []struct {
		name     string
		operands []core.Operand
	}{
		{"value", []core.Operand{value(1, integer(64))}},
		{"argument-register", []core.Operand{register("rdi", 64)}},
		{"narrow-register", []core.Operand{register("eax", 32)}},
		{"literal", []core.Operand{literal(42)}},
		{"multiple", []core.Operand{register("rax", 64), register("rdx", 64)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fn := functionWithBlocks(
				core.Block{ID: 1, Instructions: []core.Instruction{
					{Kind: core.OpReadRegister, Results: []core.Value{{ID: 1, Type: integer(64)}}, Operands: []core.Operand{register("rdi", 64)}},
					jumpTo(2, 0x1001),
				}},
				core.Block{ID: 2, Instructions: []core.Instruction{
					{Kind: core.OpBranch, Operands: []core.Operand{value(1, integer(64))}, Targets: []core.BlockID{3, 4}},
				}},
				core.Block{ID: 3, Instructions: []core.Instruction{returnWithRAX(0x1003)}},
				core.Block{ID: 4, Instructions: []core.Instruction{jumpTo(5, 0x1004)}},
				core.Block{ID: 5, Instructions: []core.Instruction{{Kind: core.OpReturn, Operands: tc.operands}}},
			)
			FoldReturnTails(&fn, x86Facts())
			for _, i := range []int{0, 3} {
				block := fn.Blocks[i]
				if last := block.Instructions[len(block.Instructions)-1]; last.Kind != core.OpJump {
					t.Errorf("b%d lost explicit return %v: %+v", block.ID, tc.operands, last)
				}
			}
		})
	}
}

func TestFoldReturnTailsRequiresMatchingRegisterRead(t *testing.T) {
	for _, tc := range []struct {
		name string
		bits uint16
		fold bool
	}{
		{"rax", 64, true},
		{"eax", 32, false},
		{"rdi", 64, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fn := functionWithBlocks(
				core.Block{ID: 1, Instructions: []core.Instruction{jumpTo(2, 0x1000)}},
				core.Block{ID: 2, Instructions: []core.Instruction{
					{Kind: core.OpReadRegister, Results: []core.Value{{ID: 1, Type: integer(tc.bits)}}, Operands: []core.Operand{register(tc.name, tc.bits)}},
					{Kind: core.OpReturn, Operands: []core.Operand{value(1, integer(tc.bits))}},
				}},
			)
			FoldReturnTails(&fn, x86Facts())
			if got := fn.Blocks[0].Instructions[0].Kind; (got == core.OpReturn) != tc.fold {
				t.Errorf("jump to return %s became %s, want fold=%v", tc.name, got, tc.fold)
			}
		})
	}
}
