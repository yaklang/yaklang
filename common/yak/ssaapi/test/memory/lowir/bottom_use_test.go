package lowir

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

// TestLowIRIndirectStoreBottomUse checks the forward memory edge: a value
// stored through an address must reach the load that reads that address.
func TestLowIRIndirectStoreBottomUse(t *testing.T) {
	p := loadLowIR(t, "normal-indirect-store-bottom.lowir")

	var seed ssa.Value
	loadSites := map[int64]bool{}
	for _, op := range p.Program.MemFacts().AllOps() {
		if op == nil {
			continue
		}
		switch ssadb.MemOpKind(op.OpKind) {
		case ssadb.MemOpStore:
			if seed == nil {
				seed, _ = ssa.GetEx[ssa.Value](p.Program.Cache, ssa.ToValue, op.AuxValueID)
			}
		case ssadb.MemOpLoad:
			loadSites[op.SiteID] = true
		}
	}
	require.NotNil(t, seed, "the stored value must exist")
	require.NotEmpty(t, loadSites, "the may-alias store must keep the load")

	seedValue, err := p.NewValue(seed)
	require.NoError(t, err)
	foundLoad := false
	for _, value := range seedValue.GetBottomUses(ssaapi.WithMemoryAlias()) {
		if loadSites[value.GetId()] {
			foundLoad = true
			break
		}
	}
	require.True(t, foundLoad, "the indirect store must reach the load")
}
