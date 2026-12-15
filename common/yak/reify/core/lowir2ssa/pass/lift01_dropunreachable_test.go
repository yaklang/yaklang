package pass

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func checkBranchSlotsPreserved(fn core.Function, blockID core.BlockID, wantSlots [2]core.BranchSlot) error {
	for _, b := range fn.Blocks {
		if b.ID != blockID || len(b.Instructions) == 0 {
			continue
		}
		last := b.Instructions[len(b.Instructions)-1]
		if last.Kind != core.OpBranch {
			return fmt.Errorf("block b%d terminator collapsed to %s (targets=%v operands=%d), want OpBranch",
				blockID, last.Kind, last.Targets, len(last.Operands))
		}
		if len(last.Operands) == 0 {
			return fmt.Errorf("block b%d OpBranch lost its condition operand", blockID)
		}
		got := last.ResolveBranchSlots()
		if got != wantSlots {
			return fmt.Errorf("block b%d slots = %+v, want %+v", blockID, got, wantSlots)
		}
		return nil
	}
	return fmt.Errorf("block b%d missing", blockID)
}

// TestLift01DropUnreachablePreservesExternalAndUnresolvedBranchSlots ensures
// DropUnreachable never collapses conditional branches with external/unresolved
// slots into unconditional jumps across all slot combinations.
func TestLift01DropUnreachablePreservesExternalAndUnresolvedBranchSlots(t *testing.T) {
	condVal := value(50, integer(1))
	ext4040 := core.ExternalBranchSlot(0x4040, "")
	ext5050 := core.ExternalBranchSlot(0x5050, "")
	unres := core.UnresolvedBranchSlot("decode-error", 0x1010)

	cases := []struct {
		name      string
		branch    core.Instruction
		wantSlots [2]core.BranchSlot
	}{
		{
			name: "LegacyExternalTaken_LocalFallthrough",
			branch: core.Instruction{
				Kind:    core.OpBranch,
				Address: 0x1004,
				Operands: []core.Operand{
					condVal,
					{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}, Literal: []byte{0x40, 0x40, 0, 0, 0, 0, 0, 0}},
				},
				Targets: []core.BlockID{2},
			},
			wantSlots: [2]core.BranchSlot{ext4040, core.LocalBranchSlot(2)},
		},
		{
			name: "ExplicitExternalTaken_LocalFallthrough",
			branch: func() core.Instruction {
				ins := core.Instruction{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{condVal}}
				ins.SetBranchSlots(ext4040, core.LocalBranchSlot(2))
				return ins
			}(),
			wantSlots: [2]core.BranchSlot{ext4040, core.LocalBranchSlot(2)},
		},
		{
			name: "Reversed_LocalTaken_ExternalFallthrough",
			branch: func() core.Instruction {
				ins := core.Instruction{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{condVal}}
				ins.SetBranchSlots(core.LocalBranchSlot(2), ext4040)
				return ins
			}(),
			wantSlots: [2]core.BranchSlot{core.LocalBranchSlot(2), ext4040},
		},
		{
			name: "DualExternal",
			branch: func() core.Instruction {
				ins := core.Instruction{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{condVal}}
				ins.SetBranchSlots(ext4040, ext5050)
				return ins
			}(),
			wantSlots: [2]core.BranchSlot{ext4040, ext5050},
		},
		{
			name: "LocalTaken_UnresolvedFallthrough",
			branch: func() core.Instruction {
				ins := core.Instruction{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{condVal}}
				ins.SetBranchSlots(core.LocalBranchSlot(2), unres)
				return ins
			}(),
			wantSlots: [2]core.BranchSlot{core.LocalBranchSlot(2), unres},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fn := functionWithBlocks(
				core.Block{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					{Kind: core.OpConstant, Results: []core.Value{{ID: 50, Type: integer(1)}}, Operands: []core.Operand{literal(1)}, Address: 0x1000},
					tc.branch,
				}},
				core.Block{ID: 2, Address: 0x1020, Instructions: []core.Instruction{
					{Kind: core.OpReturn, Address: 0x1020},
				}},
				core.Block{ID: 99, Address: 0x1099, Instructions: []core.Instruction{
					{Kind: core.OpReturn, Address: 0x1099},
				}},
			)
			DropUnreachable(&fn)
			if err := checkBranchSlotsPreserved(fn, 1, tc.wantSlots); err != nil {
				t.Fatal(err)
			}
			for _, b := range fn.Blocks {
				if b.ID == 99 {
					t.Fatal("unreachable block b99 should have been dropped")
				}
			}
		})
	}
}

// TestLift01DropUnreachableUpdatesPhiOnDroppedPredecessor checks that pruning an
// unreachable predecessor block removes only its corresponding (target, operand)
// entry from labeled OpPhi nodes, preserving remaining edge identities.
func TestLift01DropUnreachableUpdatesPhiOnDroppedPredecessor(t *testing.T) {
	fn := functionWithBlocks(
		core.Block{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
			{Kind: core.OpConstant, Results: []core.Value{{ID: 1, Type: integer(1)}}, Operands: []core.Operand{literal(1)}, Address: 0x1000},
			{Kind: core.OpBranch, Operands: []core.Operand{value(1, integer(1))}, Targets: []core.BlockID{2, 3}, Address: 0x1004},
		}},
		core.Block{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
			{Kind: core.OpConstant, Results: []core.Value{{ID: 2, Type: integer(64)}}, Operands: []core.Operand{literal(10)}, Address: 0x1010},
			{Kind: core.OpJump, Targets: []core.BlockID{5}, Address: 0x1014},
		}},
		core.Block{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
			{Kind: core.OpConstant, Results: []core.Value{{ID: 3, Type: integer(64)}}, Operands: []core.Operand{literal(20)}, Address: 0x1020},
			{Kind: core.OpJump, Targets: []core.BlockID{5}, Address: 0x1024},
		}},
		core.Block{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
			{Kind: core.OpConstant, Results: []core.Value{{ID: 4, Type: integer(64)}}, Operands: []core.Operand{literal(99)}, Address: 0x1030},
			{Kind: core.OpJump, Targets: []core.BlockID{5}, Address: 0x1034},
		}},
		core.Block{ID: 5, Address: 0x1040, Instructions: []core.Instruction{
			{
				Kind:     core.OpPhi,
				Address:  0x1040,
				Operands: []core.Operand{value(2, integer(64)), value(4, integer(64)), value(3, integer(64))},
				Targets:  []core.BlockID{2, 4, 3},
				Results:  []core.Value{{ID: 5, Type: integer(64)}},
			},
			{Kind: core.OpReturn, Operands: []core.Operand{value(5, integer(64))}, Address: 0x1044},
		}},
	)
	DropUnreachable(&fn)
	var phi core.Instruction
	for _, b := range fn.Blocks {
		if b.ID == 4 {
			t.Fatal("dead predecessor b4 was not dropped")
		}
		if b.ID == 5 {
			phi = b.Instructions[0]
		}
	}
	if !reflect.DeepEqual(phi.Targets, []core.BlockID{2, 3}) {
		t.Fatalf("phi.Targets = %v, want [2 3]", phi.Targets)
	}
	if len(phi.Operands) != 2 || phi.Operands[0].Value != 2 || phi.Operands[1].Value != 3 {
		t.Fatalf("phi.Operands = %+v, want [v2 v3]", phi.Operands)
	}
}

// TestLift01NegativeControlNaiveTargetsCountRewrite is the required negative
// control proving that a broken rewrite which only checks len(Targets)==1 is
// caught immediately by our branch-slot invariant check.
func TestLift01NegativeControlNaiveTargetsCountRewrite(t *testing.T) {
	ext4040 := core.ExternalBranchSlot(0x4040, "")
	br := core.Instruction{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{value(50, integer(1))}}
	br.SetBranchSlots(ext4040, core.LocalBranchSlot(2))
	fn := functionWithBlocks(
		core.Block{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
			{Kind: core.OpConstant, Results: []core.Value{{ID: 50, Type: integer(1)}}, Operands: []core.Operand{literal(1)}, Address: 0x1000},
			br,
		}},
		core.Block{ID: 2, Address: 0x1020, Instructions: []core.Instruction{{Kind: core.OpReturn, Address: 0x1020}}},
	)

	// Production DropUnreachable passes the invariant check.
	prod := fn
	prod.Blocks = append([]core.Block(nil), fn.Blocks...)
	prod.Blocks[0].Instructions = append([]core.Instruction(nil), fn.Blocks[0].Instructions...)
	DropUnreachable(&prod)
	want := [2]core.BranchSlot{ext4040, core.LocalBranchSlot(2)}
	if err := checkBranchSlotsPreserved(prod, 1, want); err != nil {
		t.Fatalf("production DropUnreachable failed check: %v", err)
	}

	// Mutated bad rewrite: naively counts only len(Targets)==1 and turns OpBranch into OpJump.
	bad := fn
	bad.Blocks = append([]core.Block(nil), fn.Blocks...)
	bad.Blocks[0].Instructions = append([]core.Instruction(nil), fn.Blocks[0].Instructions...)
	last := &bad.Blocks[0].Instructions[len(bad.Blocks[0].Instructions)-1]
	if last.Kind == core.OpBranch && len(last.Targets) == 1 {
		last.Kind = core.OpJump
		last.Operands = nil
		last.BranchSlots = nil
	}
	if err := checkBranchSlotsPreserved(bad, 1, want); err == nil {
		t.Fatal("negative control FAILED: naive len(Targets)==1 rewrite was not caught")
	} else {
		t.Logf("negative control caught naive len(Targets)==1 rewrite: %v", err)
	}
}
