package reify

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestMergeLowIRShiftsLocalBranchSlots(t *testing.T) {
	dst := &core.LowIR{
		Functions: []core.Function{{
			Name:   "main",
			Blocks: []core.Block{{ID: 1}, {ID: 2}},
		}},
	}
	src := &core.LowIR{
		Functions: []core.Function{{
			Name: "helper",
			Blocks: []core.Block{
				{
					ID: 1,
					Instructions: []core.Instruction{{
						Kind:    core.OpBranch,
						Targets: []core.BlockID{2, 3},
						BranchSlots: []core.BranchSlot{
							{Kind: core.BranchSlotLocal, Block: 2},
							{Kind: core.BranchSlotLocal, Block: 3},
						},
					}},
				},
				{ID: 2},
				{ID: 3},
			},
		}},
	}
	mergeLowIR(dst, src)
	if len(dst.Functions) != 2 {
		t.Fatalf("merged function count = %d, want 2", len(dst.Functions))
	}
	inst := dst.Functions[1].Blocks[0].Instructions[0]
	if inst.Targets[0] != 4 || inst.Targets[1] != 5 {
		t.Fatalf("shifted targets = %v, want [4 5]", inst.Targets)
	}
	if inst.BranchSlots[0].Block != 4 || inst.BranchSlots[1].Block != 5 {
		t.Fatalf("shifted BranchSlots = %+v, want Block 4 and 5", inst.BranchSlots)
	}
}
