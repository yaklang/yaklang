package lowir2ssa

import (
	"context"
	"slices"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestDominanceFrontierOrdersJoins(t *testing.T) {
	// The same definition reaches all three joins. Phi creation must
	// assign identifiers in the same order for every input map.
	preds := map[core.BlockID][]core.BlockID{
		9: {2, 3}, 5: {2, 3}, 7: {3, 2},
	}
	idom := map[core.BlockID]core.BlockID{1: 1, 2: 1, 3: 1, 5: 1, 7: 1, 9: 1}
	frontier := dominanceFrontier(context.Background(), preds, idom)
	for _, block := range []core.BlockID{2, 3} {
		if !slices.Equal(frontier[block], []core.BlockID{5, 7, 9}) {
			t.Fatalf("block %d creates phis in order %v", block, frontier[block])
		}
	}
}
