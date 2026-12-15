package pass

import (
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func le64(v uint64) []byte {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	return b[:]
}

func le32(v uint32) []byte {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	return b[:]
}

func reachableBlocksFromEntry(fn *core.Function) map[core.BlockID]bool {
	byID := make(map[core.BlockID]core.Block, len(fn.Blocks))
	for _, b := range fn.Blocks {
		byID[b.ID] = b
	}
	seen := make(map[core.BlockID]bool)
	if len(fn.Blocks) == 0 {
		return seen
	}
	queue := []core.BlockID{fn.Blocks[0].ID}
	seen[fn.Blocks[0].ID] = true
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		b, ok := byID[id]
		if !ok || len(b.Instructions) == 0 {
			continue
		}
		last := b.Instructions[len(b.Instructions)-1]
		var succs []core.BlockID
		if last.Kind == core.OpBranch {
			succs = last.LocalBranchTargets()
		} else {
			succs = last.Targets
		}
		for _, next := range succs {
			if _, exists := byID[next]; exists && !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return seen
}

// TestFoldReturnTailEdges covers MODE-01's positive fold case and all 6
// negative side-effect / return-value / cycle cases on pass.FoldReturnTails.
func TestFoldReturnTailEdges(t *testing.T) {
	facts := core.ArchFacts{
		Frame: core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{
			Naming: core.RegisterNamingX86,
			Return: "rax",
			Width:  64,
		},
	}
	t64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	t32 := core.ValueType{Kind: core.TypeInteger, Bits: 32}
	ptr64 := core.ValueType{Kind: core.TypePointer, Bits: 64}

	// Positive case: write rax=7; jump b2 @ 0x1008 -> pure return b2.
	// Must fold source block terminator to OpReturn reading %rax while preserving 0x1008.
	t.Run("PositivePureReturnFold", func(t *testing.T) {
		fn := &core.Function{
			ID: 1, Name: "fold_pos", Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Type: t64, Literal: le64(7)}}, Results: []core.Value{{ID: 1, Type: t64}}, Address: 0x1000},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: t64}, {Kind: core.OperandValue, Value: 1, Type: t64}}, Effects: core.EffectWriteRegister, Address: 0x1004},
					{Kind: core.OpJump, Targets: []core.BlockID{2}, Address: 0x1008},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					{Kind: core.OpReturn, Address: 0x1010},
				}},
			},
		}
		FoldReturnTails(fn, facts)
		last := fn.Blocks[0].Instructions[len(fn.Blocks[0].Instructions)-1]
		if last.Kind != core.OpReturn {
			t.Fatalf("expected source jump to fold into OpReturn, got %+v", last)
		}
		if last.Address != 0x1008 {
			t.Fatalf("folded OpReturn lost jump address: got 0x%x want 0x1008", last.Address)
		}
		if len(last.Operands) != 1 || last.Operands[0].Kind != core.OperandRegister || last.Operands[0].Name != "rax" {
			t.Fatalf("folded OpReturn must read %%rax, got %+v", last.Operands)
		}
	})

	// Negative cases: target block contains an observable effect, narrow write to
	// eax, or self-loop; source block MUST keep OpJump -> b2 and b2's effect must
	// remain reachable from entry after DropUnreachable.
	negatives := []struct {
		name      string
		targetBlk core.Block
		checkInst func(core.Instruction) bool
	}{
		{
			name: "AbortCall",
			targetBlk: core.Block{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
				{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "abort"}}, Effects: core.EffectCall | core.EffectMayTrap, Address: 0x1010},
				{Kind: core.OpReturn, Address: 0x1014},
			}},
			checkInst: func(in core.Instruction) bool {
				return in.Kind == core.OpCall && len(in.Operands) > 0 && in.Operands[0].Name == "abort"
			},
		},
		{
			name: "Trap",
			targetBlk: core.Block{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
				{Kind: core.OpTrap, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "x86.ud2"}}, Effects: core.EffectMayTrap, Address: 0x1010},
				{Kind: core.OpReturn, Address: 0x1014},
			}},
			checkInst: func(in core.Instruction) bool { return in.Kind == core.OpTrap },
		},
		{
			name: "Store",
			targetBlk: core.Block{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
				{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: ptr64}}, Results: []core.Value{{ID: 2, Type: ptr64}}, Effects: core.EffectReadRegister, Address: 0x1010},
				{Kind: core.OpStore, Operands: []core.Operand{{Kind: core.OperandValue, Value: 2, Type: ptr64}, {Kind: core.OperandValue, Value: 1, Type: t64}}, Effects: core.EffectWriteMemory, Address: 0x1012},
				{Kind: core.OpReturn, Address: 0x1014},
			}},
			checkInst: func(in core.Instruction) bool { return in.Kind == core.OpStore },
		},
		{
			name: "MayTrapOnlyIntrinsic",
			targetBlk: core.Block{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "x86.div.check"}}, Effects: core.EffectMayTrap, Address: 0x1010},
				{Kind: core.OpReturn, Address: 0x1014},
			}},
			checkInst: func(in core.Instruction) bool {
				return in.Kind == core.OpIntrinsic && in.Effects == core.EffectMayTrap
			},
		},
		{
			name: "NarrowWriteEAX",
			targetBlk: core.Block{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Type: t32, Literal: le32(99)}}, Results: []core.Value{{ID: 3, Type: t32}}, Address: 0x1010},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "eax", Type: t32}, {Kind: core.OperandValue, Value: 3, Type: t32}}, Effects: core.EffectWriteRegister, Address: 0x1012},
				{Kind: core.OpReturn, Address: 0x1014},
			}},
			checkInst: func(in core.Instruction) bool {
				return in.Kind == core.OpWriteRegister && len(in.Operands) > 0 && in.Operands[0].Name == "eax"
			},
		},
		{
			name: "SelfLoop",
			targetBlk: core.Block{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
				{Kind: core.OpJump, Targets: []core.BlockID{2}, Address: 0x1010},
			}},
			checkInst: func(in core.Instruction) bool {
				return in.Kind == core.OpJump && len(in.Targets) == 1 && in.Targets[0] == 2
			},
		},
	}

	for _, tc := range negatives {
		t.Run("Negative_"+tc.name, func(t *testing.T) {
			fn := &core.Function{
				ID: 1, Name: "fold_neg_" + tc.name, Address: 0x1000,
				Blocks: []core.Block{
					{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Type: t64, Literal: le64(7)}}, Results: []core.Value{{ID: 1, Type: t64}}, Address: 0x1000},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: t64}, {Kind: core.OperandValue, Value: 1, Type: t64}}, Effects: core.EffectWriteRegister, Address: 0x1004},
						{Kind: core.OpJump, Targets: []core.BlockID{2}, Address: 0x1008},
					}},
					tc.targetBlk,
				},
			}
			FoldReturnTails(fn, facts)
			DropUnreachable(fn)

			last := fn.Blocks[0].Instructions[len(fn.Blocks[0].Instructions)-1]
			if last.Kind != core.OpJump || len(last.Targets) != 1 || last.Targets[0] != 2 {
				t.Fatalf("%s: source jump was wrongly folded: %+v", tc.name, last)
			}
			reachable := reachableBlocksFromEntry(fn)
			if !reachable[2] {
				t.Fatalf("%s: target block b2 became unreachable after FoldReturnTails+DropUnreachable", tc.name)
			}
			foundEffect := false
			for _, b := range fn.Blocks {
				if !reachable[b.ID] || b.ID != 2 {
					continue
				}
				for _, in := range b.Instructions {
					if tc.checkInst(in) {
						foundEffect = true
					}
				}
			}
			if !foundEffect {
				t.Fatalf("%s: expected reachable effect in b2 disappeared", tc.name)
			}
		})
	}
}
