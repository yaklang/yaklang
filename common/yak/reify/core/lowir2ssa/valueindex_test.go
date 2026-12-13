package lowir2ssa

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestValueIndexSparseAndDenseIDs(t *testing.T) {
	const high = ^core.ValueID(0)
	blocks := []core.Block{{Instructions: []core.Instruction{
		{Results: []core.Value{{ID: high}, {ID: 0}}},
		{Results: []core.Value{{ID: 2}, {ID: 4}}},
		{Results: []core.Value{{ID: high}}},
	}}}
	var c converter
	c.resetFunctionState()
	c.indexDefinitions(blocks)
	for id, i := range map[core.ValueID]int{0: 0, 2: 1, 4: 1, high: 2} {
		if got := c.defs.get(id); got != &blocks[0].Instructions[i] {
			t.Fatalf("wrong definition for v%d", id)
		}
		if c.values.get(id) != nil {
			t.Fatalf("v%d already has a value", id)
		}
		c.values.set(id, &ssa.Parameter{})
	}
	if c.valueKey(high-1) != "v18446744073709551614" {
		t.Fatal("missing sparse definition")
	}
	for _, id := range []core.ValueID{1, 3, high - 1} {
		if c.defs.get(id) != nil || c.values.get(id) != nil {
			t.Fatalf("unexpected entry for v%d", id)
		}
	}
	for _, id := range []core.ValueID{0, 2, 4, high} {
		if c.values.get(id) == nil || c.defs.get(id) == nil {
			t.Fatalf("lost entry for v%d", id)
		}
	}
	// Shrink and grow the retained storage across functions.
	for _, n := range []int{1, 3} {
		c.resetFunctionState()
		c.indexDefinitions([]core.Block{{Instructions: make([]core.Instruction, n)}})
		for _, id := range []core.ValueID{0, 2, 4, high} {
			if c.defs.get(id) != nil || c.values.get(id) != nil {
				t.Fatalf("stale entry for v%d", id)
			}
		}
	}
}
