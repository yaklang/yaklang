package lowir2ssa

import (
	"context"
	"math"
	"sort"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// idfStats records placement work and allocations for observability and benchmarks.
type idfStats struct {
	Queries                int
	NodesVisited           int
	EdgesVisited           int
	Placements             int
	FullDFEntriesAllocated int
}

// idfTree computes iterated dominance frontiers directly over the dominator
// tree using depth-bucketed priority traversal and generation stamps, avoiding
// the O(V^2) full dominance frontier table.
//
// Internal indices are dense 1..n ordered by ascending BlockID so index 0 is
// reserved as the empty-bucket sentinel and sorted output indices yield
// deterministic ascending BlockID order.
type idfTree struct {
	n        int
	entryIdx int
	hasJoin  bool
	maxDepth int

	idOf  []core.BlockID // len n+1; idOf[1..n] sorted ascending by BlockID
	idxOf map[core.BlockID]int

	depth     []int // len n+1
	childOff  []int // len n+2 (CSR offsets for dominator children)
	childData []int
	succOff   []int // len n+2 (CSR offsets for reachable CFG successors)
	succData  []int

	// Reusable per-tree scratch arrays with generation stamps.
	gen       uint32
	queuedGen []uint32
	seenGen   []uint32
	outGen    []uint32
	head      []int // len maxDepth+1
	next      []int // len n+1
	stack     []int
	outIdx    []int

	stats idfStats
}

// newIDFTree builds a reusable direct-IDF solver from a canonical CFG and its
// precomputed dominator map. Returns (nil, false) if ctx is cancelled or if the
// dominator tree is incomplete / does not have entry as its unique root.
func newIDFTree(
	ctx context.Context,
	entry core.BlockID,
	preds, succs map[core.BlockID][]core.BlockID,
	idom map[core.BlockID]core.BlockID,
) (*idfTree, bool) {
	n := len(idom)
	if n == 0 {
		return &idfTree{}, true
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, false
	}
	entryParent, ok := idom[entry]
	if !ok || entryParent != entry {
		return nil, false
	}

	// Dense 1..n numbering sorted by ascending BlockID.
	idOf := make([]core.BlockID, n+1)
	k := 1
	for id := range idom {
		idOf[k] = id
		k++
	}
	sort.Slice(idOf[1:], func(i, j int) bool { return idOf[i+1] < idOf[j+1] })

	idxOf := make(map[core.BlockID]int, n)
	for i := 1; i <= n; i++ {
		idxOf[idOf[i]] = i
	}
	entryIdx := idxOf[entry]

	// Check whether any reachable block can ever appear in a dominance frontier:
	// a block v can be in DF(u) only if v has >=2 reachable predecessors, a
	// self-edge v->v, or (in non-canonical inputs) v == entry with >=1 pred.
	hasJoin := false
	inCount := make([]int, n+1)
	succCount := make([]int, n+1)
	totalSuccs := 0
	for u := 1; u <= n; u++ {
		if u&255 == 0 && ctx != nil && ctx.Err() != nil {
			return nil, false
		}
		uid := idOf[u]
		sc := 0
		for _, vid := range succs[uid] {
			v, ok := idxOf[vid]
			if !ok {
				continue
			}
			sc++
			inCount[v]++
			if v == u || inCount[v] >= 2 || (v == entryIdx && inCount[v] >= 1) {
				hasJoin = true
			}
		}
		succCount[u] = sc
		totalSuccs += sc
	}
	if !hasJoin {
		// Also verify preds in case a caller passed asymmetric maps.
		for v := 1; v <= n; v++ {
			reachPreds := 0
			vid := idOf[v]
			for _, pid := range preds[vid] {
				if _, ok := idxOf[pid]; ok {
					reachPreds++
					if pid == vid || reachPreds >= 2 || v == entryIdx {
						hasJoin = true
						break
					}
				}
			}
			if hasJoin {
				break
			}
		}
	}

	// Build CSR dominator children (count -> prefix sums -> fill).
	childCount := make([]int, n+1)
	for v := 1; v <= n; v++ {
		if v == entryIdx {
			continue
		}
		pid, ok := idom[idOf[v]]
		if !ok {
			return nil, false
		}
		p, ok := idxOf[pid]
		if !ok || p == v {
			return nil, false
		}
		childCount[p]++
	}
	childOff := make([]int, n+2)
	for i := 1; i <= n; i++ {
		childOff[i+1] = childOff[i] + childCount[i]
	}
	childData := make([]int, childOff[n+1])
	childCursor := make([]int, n+1)
	copy(childCursor, childOff[:n+1])
	for v := 1; v <= n; v++ {
		if v == entryIdx {
			continue
		}
		p := idxOf[idom[idOf[v]]]
		childData[childCursor[p]] = v
		childCursor[p]++
	}

	// Single BFS over the dominator tree computes depths and verifies tree completeness.
	depth := make([]int, n+1)
	queue := make([]int, 0, n)
	queue = append(queue, entryIdx)
	maxDepth := 0
	for head := 0; head < len(queue); head++ {
		if head&255 == 0 && ctx != nil && ctx.Err() != nil {
			return nil, false
		}
		u := queue[head]
		du := depth[u]
		if du > maxDepth {
			maxDepth = du
		}
		for e := childOff[u]; e < childOff[u+1]; e++ {
			v := childData[e]
			depth[v] = du + 1
			queue = append(queue, v)
		}
	}
	if len(queue) != n {
		return nil, false
	}

	// Fast exit when there are no join points: skip allocating successor CSR and scratch arrays.
	if !hasJoin {
		return &idfTree{
			n:        n,
			entryIdx: entryIdx,
			hasJoin:  false,
			maxDepth: maxDepth,
			idOf:     idOf,
			idxOf:    idxOf,
			depth:    depth,
		}, true
	}

	// Build CSR reachable CFG successors.
	succOff := make([]int, n+2)
	for u := 1; u <= n; u++ {
		succOff[u+1] = succOff[u] + succCount[u]
	}
	succData := make([]int, totalSuccs)
	pos := 0
	for u := 1; u <= n; u++ {
		for _, vid := range succs[idOf[u]] {
			if v, ok := idxOf[vid]; ok {
				succData[pos] = v
				pos++
			}
		}
	}

	return &idfTree{
		n:         n,
		entryIdx:  entryIdx,
		hasJoin:   true,
		maxDepth:  maxDepth,
		idOf:      idOf,
		idxOf:     idxOf,
		depth:     depth,
		childOff:  childOff,
		childData: childData,
		succOff:   succOff,
		succData:  succData,
		queuedGen: make([]uint32, n+1),
		seenGen:   make([]uint32, n+1),
		outGen:    make([]uint32, n+1),
		head:      make([]int, maxDepth+1),
		next:      make([]int, n+1),
	}, true
}

func (t *idfTree) nextGen() uint32 {
	if t.gen == math.MaxUint32 {
		clear(t.queuedGen)
		clear(t.seenGen)
		clear(t.outGen)
		t.gen = 1
		return 1
	}
	t.gen++
	return t.gen
}

// query computes the iterated dominance frontier of defs in deterministic
// ascending BlockID order. If live is non-nil, candidate join blocks where
// live(blockID) is false are neither emitted nor expanded.
// Returns (nil, false) on context cancellation without publishing partial state.
func (t *idfTree) query(ctx context.Context, defs []core.BlockID, live func(core.BlockID) bool) ([]core.BlockID, bool) {
	if t == nil || !t.hasJoin || len(defs) == 0 {
		return nil, true
	}
	t.stats.Queries++
	g := t.nextGen()
	head := t.head
	next := t.next
	depth := t.depth
	queuedGen := t.queuedGen
	seenGen := t.seenGen
	outGen := t.outGen
	childOff := t.childOff
	childData := t.childData
	succOff := t.succOff
	succData := t.succData
	idOf := t.idOf

	topDepth := -1
	for _, id := range defs {
		v, ok := t.idxOf[id]
		if !ok || queuedGen[v] == g {
			continue
		}
		queuedGen[v] = g
		d := depth[v]
		next[v] = head[d]
		head[d] = v
		if d > topDepth {
			topDepth = d
		}
	}
	if topDepth < 0 {
		return nil, true
	}

	stack := t.stack[:0]
	outIdx := t.outIdx[:0]
	steps := 0

	for d := topDepth; d >= 0; d-- {
		for head[d] != 0 {
			if steps&255 == 0 && ctx != nil && ctx.Err() != nil {
				for cd := d; cd >= 0; cd-- {
					head[cd] = 0
				}
				t.stack = stack[:0]
				t.outIdx = outIdx[:0]
				return nil, false
			}
			steps++
			r := head[d]
			head[d] = next[r]
			stack = append(stack, r)
			for len(stack) > 0 {
				k := len(stack) - 1
				u := stack[k]
				stack = stack[:k]
				if seenGen[u] == g {
					continue
				}
				seenGen[u] = g
				t.stats.NodesVisited++
				for ce := childOff[u]; ce < childOff[u+1]; ce++ {
					stack = append(stack, childData[ce])
				}
				for se := succOff[u]; se < succOff[u+1]; se++ {
					t.stats.EdgesVisited++
					v := succData[se]
					if depth[v] > d || outGen[v] == g {
						continue
					}
					if live != nil && !live(idOf[v]) {
						continue
					}
					outGen[v] = g
					outIdx = append(outIdx, v)
					if queuedGen[v] != g {
						queuedGen[v] = g
						dv := depth[v]
						next[v] = head[dv]
						head[dv] = v
					}
				}
			}
		}
	}

	t.stack = stack[:0]
	t.outIdx = outIdx[:0]
	if len(outIdx) == 0 {
		return nil, true
	}
	sort.Ints(outIdx)
	res := make([]core.BlockID, len(outIdx))
	for i, v := range outIdx {
		res[i] = idOf[v]
	}
	t.stats.Placements += len(res)
	return res, true
}

// queryDense is identical to query but takes a dense 1..n boolean mask indexed
// by t.idxOf[blockID], avoiding per-edge callback overhead for liveness filters.
func (t *idfTree) queryDense(ctx context.Context, defs []core.BlockID, liveDense []bool) ([]core.BlockID, bool) {
	if liveDense == nil {
		return t.query(ctx, defs, nil)
	}
	if t == nil || !t.hasJoin || len(defs) == 0 {
		return nil, true
	}
	t.stats.Queries++
	g := t.nextGen()
	head := t.head
	next := t.next
	depth := t.depth
	queuedGen := t.queuedGen
	seenGen := t.seenGen
	outGen := t.outGen
	childOff := t.childOff
	childData := t.childData
	succOff := t.succOff
	succData := t.succData
	idOf := t.idOf

	topDepth := -1
	for _, id := range defs {
		v, ok := t.idxOf[id]
		if !ok || queuedGen[v] == g {
			continue
		}
		queuedGen[v] = g
		d := depth[v]
		next[v] = head[d]
		head[d] = v
		if d > topDepth {
			topDepth = d
		}
	}
	if topDepth < 0 {
		return nil, true
	}

	stack := t.stack[:0]
	outIdx := t.outIdx[:0]
	steps := 0

	for d := topDepth; d >= 0; d-- {
		for head[d] != 0 {
			if steps&255 == 0 && ctx != nil && ctx.Err() != nil {
				for cd := d; cd >= 0; cd-- {
					head[cd] = 0
				}
				t.stack = stack[:0]
				t.outIdx = outIdx[:0]
				return nil, false
			}
			steps++
			r := head[d]
			head[d] = next[r]
			stack = append(stack, r)
			for len(stack) > 0 {
				k := len(stack) - 1
				u := stack[k]
				stack = stack[:k]
				if seenGen[u] == g {
					continue
				}
				seenGen[u] = g
				t.stats.NodesVisited++
				for ce := childOff[u]; ce < childOff[u+1]; ce++ {
					stack = append(stack, childData[ce])
				}
				for se := succOff[u]; se < succOff[u+1]; se++ {
					t.stats.EdgesVisited++
					v := succData[se]
					if depth[v] > d || outGen[v] == g || !liveDense[v] {
						continue
					}
					outGen[v] = g
					outIdx = append(outIdx, v)
					if queuedGen[v] != g {
						queuedGen[v] = g
						dv := depth[v]
						next[v] = head[dv]
						head[dv] = v
					}
				}
			}
		}
	}

	t.stack = stack[:0]
	t.outIdx = outIdx[:0]
	if len(outIdx) == 0 {
		return nil, true
	}
	sort.Ints(outIdx)
	res := make([]core.BlockID, len(outIdx))
	for i, v := range outIdx {
		res[i] = idOf[v]
	}
	t.stats.Placements += len(res)
	return res, true
}
