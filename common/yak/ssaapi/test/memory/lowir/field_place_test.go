package lowir

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// TestLowIRFieldOffsetResolution checks that a LowIR address keeps its byte
// offset. LowIR carries no field names, so the place key must stay an offset.
func TestLowIRFieldOffsetResolution(t *testing.T) {
	p := loadLowIR(t, "normal-nested-struct.lowir")

	offsets := map[int64]bool{}
	named := map[string]bool{}
	p.Program.EachFunction(func(fn *ssa.Function) {
		for _, bid := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(bid)
			if !ok || block == nil {
				continue
			}
			for _, inst := range block.GetInstructionsByIDs(block.Insts) {
				bin, ok := ssa.ToBinOp(inst)
				if !ok || bin == nil || (bin.Op != ssa.OpAdd && bin.Op != ssa.OpSub) {
					continue
				}
				for _, place := range p.Program.ResolvePlaces(bin.GetId()) {
					offsets[place.Start] = true
					if place.Key != "" {
						named[place.Key] = true
					}
				}
			}
		}
	})
	require.True(t, offsets[4], "offset 4 must resolve: %v", offsets)
	require.True(t, offsets[8], "offset 8 must resolve: %v", offsets)
	require.True(t, offsets[12], "offset 12 must resolve: %v", offsets)
	require.Empty(t, named, "LowIR has no field names; keys must stay offsets: %v", named)
}
