package ppc

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// TestPPCBranchOutsideRegionKeepsControlTransfer covers a branch whose target
// and following instruction both fall outside the decoded blocks. The lift must
// keep the control transfer visible instead of slicing an empty successor list.
func TestPPCBranchOutsideRegionKeepsControlTransfer(t *testing.T) {
	// b +0x1000, the only instruction in the region: the target lies outside and
	// there is no following block.
	result := parseAt(t, 0x1000, words(0x48001000))
	instruction, ok := findInstruction(result.IR, core.OpJump, nil)
	if !ok {
		t.Fatal("branch outside the region emitted no jump")
	}
	if len(instruction.Targets) != 0 {
		t.Fatalf("unexpected successors: %v", instruction.Targets)
	}
	if instruction.Effects&core.EffectUnknown == 0 {
		t.Fatalf("effects %v do not mark the unknown target", instruction.Effects)
	}
}
