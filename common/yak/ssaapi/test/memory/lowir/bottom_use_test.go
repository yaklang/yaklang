package lowir

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

// TestLowIRIndirectStoreBottomUse checks the forward memory edge: a value
// stored through an address must reach the load that reads that address.
func TestLowIRIndirectStoreBottomUse(t *testing.T) {
	p := loadLowIR(t, "normal-indirect-store-bottom.lowir")

	var store *ssa.BinOp
	var seed ssa.Value
	loads := 0
	p.Program.EachFunction(func(fn *ssa.Function) {
		for _, bid := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(bid)
			if !ok || block == nil {
				continue
			}
			for _, inst := range block.GetInstructionsByIDs(block.Insts) {
				if bin, ok := ssa.ToBinOp(inst); ok && bin != nil && bin.Op == ssa.OpStore && store == nil {
					store = bin
					seed, _ = bin.GetValueById(bin.Y)
				}
				if un, ok := ssa.ToUnOp(inst); ok && un != nil && un.Op == ssa.OpLoad {
					loads++
				}
			}
		}
	})
	require.NotNil(t, store, "the indirect store must exist")
	require.NotNil(t, seed, "the stored value must exist")
	require.Positive(t, loads, "the may-alias store must keep the load")

	seedValue, err := p.NewValue(seed)
	require.NoError(t, err)
	foundLoad := false
	for _, value := range seedValue.GetBottomUses(ssaapi.WithMemoryAlias()) {
		un, ok := ssa.ToUnOp(value.GetSSAInst())
		if ok && un != nil && un.Op == ssa.OpLoad {
			foundLoad = true
			break
		}
	}
	require.True(t, foundLoad, "the indirect store must reach the load")
}
