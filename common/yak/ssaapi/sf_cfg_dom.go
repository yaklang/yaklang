package ssaapi

import (
	"sync"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// ---- CFG dominator cache (intra-procedural) ----

type cfgDomCacheKey struct {
	funcID int64
}

// domCache keeps the two dominator projections separate. Post-dominators are
// much more expensive than dominators (same O(B^2) set construction) and are
// only read by cfgPostDominates; building them for every cfgConditionValues
// query doubled the analysis cost for rules that never use them. Each field is
// filled lazily and once, guarded by mu.
type domCache struct {
	mu       sync.Mutex
	idom     map[int64]int64
	idomDone bool
	postIDom map[int64]int64
	postDone bool
}

// computeDominators computes immediate dominators for all reachable blocks (block-level).
func computeDominators(fn *ssa.Function) map[int64]int64 {
	dom, _ := computeDominatorsChecked(fn, nil)
	return dom
}

// computeDominatorsChecked is computeDominators with a cancellation check. The
// boolean is true when check stopped the computation before it completed; the
// caller must not publish the partial (nil) result.
func computeDominatorsChecked(fn *ssa.Function, check func() bool) (map[int64]int64, bool) {
	if fn == nil || fn.EnterBlock <= 0 {
		return nil, false
	}

	blocks := fn.Blocks
	if len(blocks) == 0 {
		return nil, false
	}
	if check != nil && check() {
		return nil, true
	}

	entry := fn.EnterBlock
	all := make(map[int64]struct{}, len(blocks))
	for _, bid := range blocks {
		all[bid] = struct{}{}
	}

	dom := make(map[int64]map[int64]struct{}, len(blocks))
	for i, n := range blocks {
		if check != nil && i%64 == 0 && check() {
			return nil, true
		}
		dom[n] = make(map[int64]struct{}, len(all))
		if n == entry {
			dom[n][entry] = struct{}{}
		} else {
			for k := range all {
				dom[n][k] = struct{}{}
			}
		}
	}

	changed := true
	for changed {
		if check != nil && check() {
			return nil, true
		}
		changed = false
		for i, n := range blocks {
			if check != nil && i%64 == 0 && check() {
				return nil, true
			}
			if n == entry {
				continue
			}
			b, ok := fn.GetBasicBlockByID(n)
			if !ok || b == nil {
				continue
			}
			newDom := make(map[int64]struct{}, len(all))
			newDom[n] = struct{}{}

			first := true
			var inter map[int64]struct{}
			for _, pid := range b.Preds {
				if _, ok := dom[pid]; !ok {
					continue
				}
				if first {
					inter = make(map[int64]struct{}, len(dom[pid]))
					for k := range dom[pid] {
						inter[k] = struct{}{}
					}
					first = false
					continue
				}
				for k := range inter {
					if _, ok := dom[pid][k]; !ok {
						delete(inter, k)
					}
				}
			}
			for k := range inter {
				newDom[k] = struct{}{}
			}

			if len(newDom) != len(dom[n]) {
				dom[n] = newDom
				changed = true
				continue
			}
			for k := range newDom {
				if _, ok := dom[n][k]; !ok {
					dom[n] = newDom
					changed = true
					break
				}
			}
		}
	}

	idom := make(map[int64]int64, len(blocks))
	idom[entry] = 0
	for i, n := range blocks {
		if check != nil && i%64 == 0 && check() {
			return nil, true
		}
		if n == entry {
			continue
		}
		var cands []int64
		for d := range dom[n] {
			if d == n {
				continue
			}
			cands = append(cands, d)
		}
		var best int64
		for _, d := range cands {
			isBest := true
			for _, d2 := range cands {
				if d2 == d {
					continue
				}
				if _, ok := dom[d][d2]; ok {
					isBest = false
					break
				}
			}
			if isBest {
				best = d
				break
			}
		}
		idom[n] = best
	}
	return idom, false
}

// computePostDominators computes minimal block-level post-dominators using virtual exit.
func computePostDominators(fn *ssa.Function) map[int64]int64 {
	dom, _ := computePostDominatorsChecked(fn, nil)
	return dom
}

func computePostDominatorsChecked(fn *ssa.Function, check func() bool) (map[int64]int64, bool) {
	if fn == nil || fn.EnterBlock <= 0 {
		return nil, false
	}
	blocks := fn.Blocks
	if len(blocks) == 0 {
		return nil, false
	}
	if check != nil && check() {
		return nil, true
	}

	const vExit int64 = -1

	all := make(map[int64]struct{}, len(blocks)+1)
	for _, bid := range blocks {
		all[bid] = struct{}{}
	}
	all[vExit] = struct{}{}

	getSuccs := func(bid int64) []int64 {
		if bid == vExit {
			return nil
		}
		b, ok := fn.GetBasicBlockByID(bid)
		if !ok || b == nil {
			return nil
		}
		if len(b.Succs) == 0 {
			return []int64{vExit}
		}
		return b.Succs
	}

	pdom := make(map[int64]map[int64]struct{}, len(blocks)+1)
	for k := range all {
		if check != nil && k%64 == 0 && check() {
			return nil, true
		}
		pdom[k] = make(map[int64]struct{}, len(all))
		if k == vExit {
			pdom[k][vExit] = struct{}{}
		} else {
			for a := range all {
				pdom[k][a] = struct{}{}
			}
		}
	}

	changed := true
	for changed {
		if check != nil && check() {
			return nil, true
		}
		changed = false
		for i, n := range blocks {
			if check != nil && i%64 == 0 && check() {
				return nil, true
			}
			succs := getSuccs(n)
			newSet := make(map[int64]struct{}, len(all))
			newSet[n] = struct{}{}
			first := true
			var inter map[int64]struct{}
			for _, s := range succs {
				if _, ok := pdom[s]; !ok {
					continue
				}
				if first {
					inter = make(map[int64]struct{}, len(pdom[s]))
					for k := range pdom[s] {
						inter[k] = struct{}{}
					}
					first = false
					continue
				}
				for k := range inter {
					if _, ok := pdom[s][k]; !ok {
						delete(inter, k)
					}
				}
			}
			for k := range inter {
				newSet[k] = struct{}{}
			}

			if len(newSet) != len(pdom[n]) {
				pdom[n] = newSet
				changed = true
				continue
			}
			for k := range newSet {
				if _, ok := pdom[n][k]; !ok {
					pdom[n] = newSet
					changed = true
					break
				}
			}
		}
	}

	ipdom := make(map[int64]int64, len(blocks))
	for i, n := range blocks {
		if check != nil && i%64 == 0 && check() {
			return nil, true
		}
		var cands []int64
		for d := range pdom[n] {
			if d == n {
				continue
			}
			cands = append(cands, d)
		}
		var best int64
		for _, d := range cands {
			isBest := true
			for _, d2 := range cands {
				if d2 == d {
					continue
				}
				if _, ok := pdom[d][d2]; ok {
					isBest = false
					break
				}
			}
			if isBest {
				best = d
				break
			}
		}
		if best == vExit {
			ipdom[n] = 0
		} else {
			ipdom[n] = best
		}
	}
	return ipdom, false
}

// loadOrBuildDomCache returns the shared cache shell for one function. Callers
// then materialize only the projection they need, and concurrent callers for
// the same function serialize on the shell's mutex instead of each computing
// their own O(B^2) maps.
func loadOrBuildDomCache(p *Program, funcID int64) *domCache {
	if p != nil && p.Program != nil {
		key := cfgDomCacheKey{funcID: funcID}
		actual, _ := p.Program.AnalysisCache.LoadOrStore(key, &domCache{})
		if c, ok := actual.(*domCache); ok && c != nil {
			return c
		}
	}
	return &domCache{}
}

func (c *domCache) ensureIDom(p *Program, funcID int64, check func() bool) map[int64]int64 {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.idomDone {
		return c.idom
	}
	fn, err := getFunctionByID(p, funcID)
	if err != nil || fn == nil {
		// Do not cache a lookup failure: a later rule may be able to resolve it.
		return map[int64]int64{}
	}
	idom, canceled := computeDominatorsChecked(fn, check)
	if canceled {
		// A deadline/budget abort must not poison the shared cache.
		return nil
	}
	if idom == nil {
		idom = map[int64]int64{}
	}
	c.idom, c.idomDone = idom, true
	return c.idom
}

func (c *domCache) ensurePostIDom(p *Program, funcID int64, check func() bool) map[int64]int64 {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.postDone {
		return c.postIDom
	}
	fn, err := getFunctionByID(p, funcID)
	if err != nil || fn == nil {
		return map[int64]int64{}
	}
	postIDom, canceled := computePostDominatorsChecked(fn, check)
	if canceled {
		return nil
	}
	if postIDom == nil {
		postIDom = map[int64]int64{}
	}
	c.postIDom, c.postDone = postIDom, true
	return c.postIDom
}

// getOrBuildDomCache returns dominators for funcID. Post-dominators are not
// computed here; call cfgPostDominates / getOrBuildPostDomCache for those.
func getOrBuildDomCache(p *Program, funcID int64) *domCache {
	return getOrBuildDomCacheWithCheck(p, funcID, nil)
}

func getOrBuildDomCacheWithCheck(p *Program, funcID int64, check func() bool) *domCache {
	c := loadOrBuildDomCache(p, funcID)
	c.ensureIDom(p, funcID, check)
	return c
}

// getOrBuildPostDomCache returns the cache with post-dominators materialized.
// It deliberately does not build idom first.
func getOrBuildPostDomCache(p *Program, funcID int64, check func() bool) *domCache {
	c := loadOrBuildDomCache(p, funcID)
	c.ensurePostIDom(p, funcID, check)
	return c
}

func cfgInstIndexInBlock(blk *ssa.BasicBlock, instID int64) (idx int, ok bool) {
	if blk == nil || instID <= 0 {
		return 0, false
	}
	for i, iid := range blk.Insts {
		if iid == instID {
			return i, true
		}
	}
	return 0, false
}

func cfgSameBlockOrderedInsts(p *Program, a, b *CfgCtxValue) (bothInst bool, ia, ib int) {
	if p == nil || a == nil || b == nil {
		return false, 0, 0
	}
	if a.FuncID != b.FuncID || a.BlockID != b.BlockID {
		return false, 0, 0
	}
	fn, err := getFunctionByID(p, a.FuncID)
	if err != nil || fn == nil {
		return false, 0, 0
	}
	blk, err := getBlockByID(fn, a.BlockID)
	if err != nil || blk == nil {
		return false, 0, 0
	}
	var okA, okB bool
	ia, okA = cfgInstIndexInBlock(blk, a.InstID)
	ib, okB = cfgInstIndexInBlock(blk, b.InstID)
	if !okA || !okB {
		return false, 0, 0
	}
	return true, ia, ib
}

// dominates implements cfgDominates: whether the frame `target` dominates the pipeline `receiver`
// (graph-theoretically dominates(target, receiver)). Arguments follow SyntaxFlow surface order.
func dominates(p *Program, receiver, target *CfgCtxValue) bool {
	return dominatesWithCheck(p, receiver, target, nil)
}

func dominatesWithCheck(p *Program, receiver, target *CfgCtxValue, check func() bool) bool {
	dominator, dominated := target, receiver
	if dominator == nil || dominated == nil || dominator.IsEmpty() || dominated.IsEmpty() {
		return false
	}
	if dominator.FuncID != dominated.FuncID {
		return false
	}
	if both, ia, ib := cfgSameBlockOrderedInsts(p, dominator, dominated); both {
		return ia <= ib
	}
	cache := getOrBuildDomCacheWithCheck(p, dominator.FuncID, check)
	if cache == nil || cache.idom == nil {
		return false
	}
	cur := dominated.BlockID
	for cur != 0 && cur != dominator.BlockID {
		cur = cache.idom[cur]
	}
	return cur == dominator.BlockID
}

// postDominates implements cfgPostDominates: whether the frame `target` post-dominates the pipeline `receiver`
// (graph-theoretically postDominates(target, receiver)). Arguments follow SyntaxFlow surface order.
func postDominates(p *Program, receiver, target *CfgCtxValue) bool {
	return postDominatesWithCheck(p, receiver, target, nil)
}

func postDominatesWithCheck(p *Program, receiver, target *CfgCtxValue, check func() bool) bool {
	postDom, site := target, receiver
	if postDom == nil || site == nil || postDom.IsEmpty() || site.IsEmpty() {
		return false
	}
	if postDom.FuncID != site.FuncID {
		return false
	}
	if both, ia, ib := cfgSameBlockOrderedInsts(p, postDom, site); both {
		return ia >= ib
	}
	cache := getOrBuildPostDomCache(p, postDom.FuncID, check)
	if cache == nil || cache.postIDom == nil {
		return false
	}
	cur := site.BlockID
	for cur != 0 && cur != postDom.BlockID {
		cur = cache.postIDom[cur]
	}
	return cur == postDom.BlockID
}
