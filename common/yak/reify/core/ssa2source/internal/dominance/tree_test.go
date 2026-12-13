package dominance

import "testing"

// Removing a dominator must disconnect the dominated node. Check every
// directed four-node graph, including disconnected cycles and irreducible CFGs.
func TestDominanceByRemovingNodes(t *testing.T) {
	ids := []int64{91, 0, 42, 7}
	for mask := 0; mask < 1<<12; mask++ {
		preds := map[int64][]int64{}
		bit := 1
		for _, a := range ids {
			for _, b := range ids {
				if a == b {
					continue
				}
				if mask&bit != 0 {
					preds[b] = append(preds[b], a)
				}
				bit <<= 1
			}
		}
		const root = 42
		tree := Build(root, ids, func(id int64) []int64 { return preds[id] })
		reach := func(skip int64) map[int64]bool {
			seen := map[int64]bool{root: skip != root}
			for range ids {
				for _, to := range ids {
					if skip == to {
						continue
					}
					for _, from := range preds[to] {
						if seen[from] {
							seen[to] = true
						}
					}
				}
			}
			return seen
		}
		all := reach(-1)
		for _, a := range ids {
			without := reach(a)
			for _, b := range ids {
				if got, want := tree.Dominates(a, b), all[b] && !without[b]; got != want {
					t.Fatalf("graph %x: Dominates(%d,%d)=%t want %t", mask, a, b, got, want)
				}
				common, ok := tree.Common(a, b)
				if ok != (all[a] && all[b]) {
					t.Fatalf("graph %x: Common(%d,%d) found=%t", mask, a, b, ok)
				}
				if !ok {
					continue
				}
				if !tree.Dominates(common, a) || !tree.Dominates(common, b) {
					t.Fatalf("graph %x: not a common dominator", mask)
				}
				for _, other := range ids {
					if tree.Dominates(other, a) && tree.Dominates(other, b) && !tree.Dominates(other, common) {
						t.Fatalf("graph %x: %d closer than %d", mask, other, common)
					}
				}
			}
		}
	}
}

func TestVirtualExitAndMissingEntry(t *testing.T) {
	in := map[int64][]int64{10: {20, 20, 10, 99}, 20: {0}, 30: {30}}
	ids := []int64{10, 20, 30, 0}
	preds := func(id int64) []int64 { return in[id] }
	tree := Build(0, ids, preds)
	if tree.Parent(10) != 20 || tree.Parent(20) != 0 || tree.Dominates(0, 30) || tree.Dominates(99, 10) {
		t.Fatal("bad reverse graph")
	}
	if missing := Build(99, ids, preds); missing != nil || missing.Dominates(0, 10) {
		t.Fatal("invented root")
	}
}
