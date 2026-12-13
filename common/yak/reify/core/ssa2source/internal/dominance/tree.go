// Package dominance computes dominance for SSA control-flow graphs.
package dominance

import "slices"

// Tree stores only reachable nodes. Indices are in reverse postorder.
type Tree struct {
	order   []int64
	index   map[int64]int
	parent  []int
	in, out []int
}

// Build uses the same predecessor lists for reachability and dominance.
// Unknown IDs and disconnected components do not participate.
func Build(root int64, ids []int64, preds func(int64) []int64) *Tree {
	succs := make(map[int64][]int64, len(ids))
	for _, id := range ids {
		succs[id] = nil
	}
	if _, ok := succs[root]; !ok {
		return nil
	}
	for _, id := range ids {
		for _, pred := range preds(id) {
			if _, ok := succs[pred]; ok {
				succs[pred] = append(succs[pred], id)
			}
		}
	}
	t := &Tree{index: make(map[int64]int, len(ids)), order: make([]int64, 0, len(ids))}
	// Consume each edge once, without recursing on large functions.
	stack := []int64{root}
	t.index[root] = 0
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		if edges := succs[id]; len(edges) > 0 {
			next := edges[0]
			succs[id] = edges[1:]
			if _, seen := t.index[next]; !seen {
				t.index[next] = 0
				stack = append(stack, next)
			}
			continue
		}
		t.order = append(t.order, id)
		stack = stack[:len(stack)-1]
	}
	slices.Reverse(t.order)
	t.parent = make([]int, len(t.order))
	for i, id := range t.order {
		t.index[id] = i
		t.parent[i] = -1
	}
	t.parent[0] = 0
	// Cooper-Harvey-Kennedy. Every reachable node has a predecessor
	// earlier in reverse postorder, except for the root.
	for changed := true; changed; {
		changed = false
		for i := 1; i < len(t.order); i++ {
			parent := -1
			for _, pred := range preds(t.order[i]) {
				p, ok := t.index[pred]
				if !ok || t.parent[p] < 0 {
					continue
				}
				if parent < 0 {
					parent = p
				} else {
					parent = t.intersect(p, parent)
				}
			}
			if t.parent[i] != parent {
				t.parent[i] = parent
				changed = true
			}
		}
	}
	t.numberSubtrees()
	return t
}

func (t *Tree) intersect(a, b int) int {
	for a != b {
		if a > b {
			a = t.parent[a]
		} else {
			b = t.parent[b]
		}
	}
	return a
}

// Number each subtree as a half-open interval for constant-time queries.
func (t *Tree) numberSubtrees() {
	n := len(t.order)
	t.in, t.out = make([]int, n), make([]int, n)
	first, next := make([]int, n), make([]int, n)
	for i := 1; i < n; i++ {
		p := t.parent[i]
		next[i], first[p] = first[p], i
	}
	clock := 1
	for node := 0; ; {
		if child := first[node]; child != 0 {
			first[node] = next[child]
			t.in[child] = clock
			clock++
			node = child
			continue
		}
		t.out[node] = clock
		if node == 0 {
			break
		}
		node = t.parent[node]
	}
}

// Dominates includes a reachable node's dominance of itself.
func (t *Tree) Dominates(a, b int64) bool {
	if t == nil {
		return false
	}
	i, okA := t.index[a]
	j, okB := t.index[b]
	return okA && okB && t.in[i] <= t.in[j] && t.in[j] < t.out[i]
}

// Common returns the nearest common dominator of two reachable nodes.
func (t *Tree) Common(a, b int64) (int64, bool) {
	if t == nil {
		return 0, false
	}
	i, okA := t.index[a]
	j, okB := t.index[b]
	if !okA || !okB {
		return 0, false
	}
	return t.order[t.intersect(i, j)], true
}

// Parent returns the immediate dominator, or zero for the root and missing IDs.
func (t *Tree) Parent(id int64) int64 {
	if t != nil {
		if i, ok := t.index[id]; ok && i != 0 {
			return t.order[t.parent[i]]
		}
	}
	return 0
}
