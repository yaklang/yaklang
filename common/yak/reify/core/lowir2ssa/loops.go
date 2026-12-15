package lowir2ssa

import (
	"context"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type naturalLoop struct {
	Header    core.BlockID
	Latches   []core.BlockID
	Body      map[core.BlockID]bool
	BodyOrder []core.BlockID
	Exits     [][2]core.BlockID
}

type residualSCC struct {
	Blocks  []core.BlockID
	Entries []core.BlockID
}

// loopTopology holds dominator-proven natural loops and iterative-Tarjan
// residual cyclic SCCs (multi-entry irreducible loops) for one canonical CFG.
type loopTopology struct {
	BackEdges       map[[2]core.BlockID]bool
	NaturalLoops    map[core.BlockID]*naturalLoop
	ResidualSCCs    []residualSCC
	InResidualCycle map[core.BlockID]bool
	DomQueries      int
	RevEdgeVisits   int
}

func (lt *loopTopology) isBackEdge(from, to core.BlockID) bool {
	if lt == nil {
		return false
	}
	return lt.BackEdges[[2]core.BlockID{from, to}]
}

func analyzeLoops(ctx context.Context, cfg *functionCFG, idom map[core.BlockID]core.BlockID) *loopTopology {
	lt := &loopTopology{
		BackEdges:       make(map[[2]core.BlockID]bool),
		NaturalLoops:    make(map[core.BlockID]*naturalLoop),
		InResidualCycle: make(map[core.BlockID]bool),
	}
	if cfg == nil || len(cfg.Blocks) == 0 || len(idom) == 0 {
		return lt
	}

	maxSteps := len(idom) + 2
	dominates := func(dom, node core.BlockID) bool {
		lt.DomQueries++
		if dom == node {
			return true
		}
		cur := node
		for steps := 0; steps <= maxSteps; steps++ {
			parent, ok := idom[cur]
			if !ok || parent == 0 || parent == cur {
				return false
			}
			if parent == dom {
				return true
			}
			cur = parent
		}
		return false
	}

	// Step 1: identify all dominator-proven back-edges (u -> h where h dom u).
	latchesByHeader := make(map[core.BlockID][]core.BlockID)
	for idx, u := range cfg.Blocks {
		if idx&255 == 0 && ctx != nil && ctx.Err() != nil {
			return lt
		}
		for _, h := range cfg.Succs[u] {
			if dominates(h, u) {
				edge := [2]core.BlockID{u, h}
				if !lt.BackEdges[edge] {
					lt.BackEdges[edge] = true
					latchesByHeader[h] = append(latchesByHeader[h], u)
				}
			}
		}
	}

	// Step 2: construct each natural loop body by reverse traversal from all
	// latches stopping at the header.
	for _, h := range cfg.Blocks {
		latches := latchesByHeader[h]
		if len(latches) == 0 {
			continue
		}
		if ctx != nil && ctx.Err() != nil {
			return lt
		}
		body := map[core.BlockID]bool{h: true}
		work := make([]core.BlockID, 0, len(latches)+4)
		for _, tail := range latches {
			if !body[tail] {
				body[tail] = true
				work = append(work, tail)
			}
		}
		for len(work) > 0 {
			n := work[len(work)-1]
			work = work[:len(work)-1]
			for _, p := range cfg.Preds[n] {
				lt.RevEdgeVisits++
				if body[p] {
					continue
				}
				if dominates(h, p) {
					body[p] = true
					work = append(work, p)
				}
			}
		}
		bodyOrder := make([]core.BlockID, 0, len(body))
		var exits [][2]core.BlockID
		for _, b := range cfg.Blocks {
			if !body[b] {
				continue
			}
			bodyOrder = append(bodyOrder, b)
			for _, s := range cfg.Succs[b] {
				if !body[s] {
					exits = append(exits, [2]core.BlockID{b, s})
				}
			}
		}
		lt.NaturalLoops[h] = &naturalLoop{
			Header:    h,
			Latches:   latches,
			Body:      body,
			BodyOrder: bodyOrder,
			Exits:     exits,
		}
	}

	// Step 3: iterative Tarjan's SCC on the residual graph (edges - BackEdges)
	// in O(V+E) to detect multi-entry irreducible cyclic regions.
	n := len(cfg.Blocks)
	idxOf := make(map[core.BlockID]int, n)
	for i, id := range cfg.Blocks {
		idxOf[id] = i
	}
	resSuccs := make([][]int, n)
	for i, u := range cfg.Blocks {
		for _, v := range cfg.Succs[u] {
			if lt.BackEdges[[2]core.BlockID{u, v}] {
				continue
			}
			if vi, ok := idxOf[v]; ok {
				resSuccs[i] = append(resSuccs[i], vi)
			}
		}
	}

	disc := make([]int, n)
	low := make([]int, n)
	onStack := make([]bool, n)
	for i := range disc {
		disc[i] = -1
	}
	var tarjanStack []int
	timer := 0
	type callFrame struct {
		u   int
		pos int
	}
	var dfs []callFrame
	for start := 0; start < n; start++ {
		if disc[start] >= 0 {
			continue
		}
		if start&255 == 0 && ctx != nil && ctx.Err() != nil {
			return lt
		}
		disc[start] = timer
		low[start] = timer
		timer++
		tarjanStack = append(tarjanStack, start)
		onStack[start] = true
		dfs = append(dfs, callFrame{u: start})
		for len(dfs) > 0 {
			top := &dfs[len(dfs)-1]
			u := top.u
			if top.pos < len(resSuccs[u]) {
				w := resSuccs[u][top.pos]
				top.pos++
				if disc[w] < 0 {
					disc[w] = timer
					low[w] = timer
					timer++
					tarjanStack = append(tarjanStack, w)
					onStack[w] = true
					dfs = append(dfs, callFrame{u: w})
				} else if onStack[w] && disc[w] < low[u] {
					low[u] = disc[w]
				}
				continue
			}
			dfs = dfs[:len(dfs)-1]
			if len(dfs) > 0 {
				parent := dfs[len(dfs)-1].u
				if low[u] < low[parent] {
					low[parent] = low[u]
				}
			}
			if low[u] == disc[u] {
				var compIdx []int
				for {
					w := tarjanStack[len(tarjanStack)-1]
					tarjanStack = tarjanStack[:len(tarjanStack)-1]
					onStack[w] = false
					compIdx = append(compIdx, w)
					if w == u {
						break
					}
				}
				if len(compIdx) <= 1 {
					continue
				}
				compSet := make(map[core.BlockID]bool, len(compIdx))
				for _, ci := range compIdx {
					bid := cfg.Blocks[ci]
					compSet[bid] = true
					lt.InResidualCycle[bid] = true
				}
				blocks := make([]core.BlockID, 0, len(compIdx))
				var entries []core.BlockID
				for _, bid := range cfg.Blocks {
					if !compSet[bid] {
						continue
					}
					blocks = append(blocks, bid)
					for _, p := range cfg.Preds[bid] {
						if !compSet[p] {
							entries = append(entries, bid)
							break
						}
					}
				}
				lt.ResidualSCCs = append(lt.ResidualSCCs, residualSCC{
					Blocks:  blocks,
					Entries: entries,
				})
			}
		}
	}
	return lt
}
