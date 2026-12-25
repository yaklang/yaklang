package lowir2ssa

import (
	"container/heap"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type memLatKind uint8

const (
	memLatBottom memLatKind = iota // unreachable / unvisited
	memLatKnown                    // proven single value (or equal constant across all reachable paths)
	memLatTop                      // unknown / clobbered / conflicting / partially overwritten
)

type memSourceID struct {
	BlockID core.BlockID
	InstIdx int
	SubSeq  int
}

type memRegState struct {
	Kind      memLatKind
	StoreVer  memSourceID // non-zero when single dominating store produced this value
	HasSingle bool        // true when all paths share the exact same StoreVer
	HasConst  bool        // true when all paths wrote the same constant bit pattern
	ConstVal  uint64
	Bytes     int64
	ValType   core.ValueType
	Sources   []memSourceID
}

type memEffectKind uint8

const (
	memEffStore memEffectKind = iota
	memEffLoad
	memEffCall
	memEffVecStore
	memEffBulkWrite
	memEffBarrier
)

// memOrderedEffect is the unified per-instruction memory effect description
// shared by MEM-02 dataflow, MEM-03 escape/call/bulk analysis, and emission.
type memOrderedEffect struct {
	BlockID     core.BlockID
	InstIdx     int
	SubSeq      int
	Kind        memEffectKind
	Desc        addrDesc
	HasConst    bool
	ConstVal    uint64
	ValType     core.ValueType
	Volatile    bool
	MayTrap     bool
	Conditional bool
	CallTarget  string
	CallArgs    []core.Operand
}

type memoryDataflow struct {
	Regions      []addrDesc
	RegionByKey  map[string]int
	BlockEffects map[core.BlockID][]memOrderedEffect
	EffectIndex  *effectOverlapIndex
	IN           map[core.BlockID][]memRegState
	OUT          map[core.BlockID][]memRegState
	Indexed      bool
	INTree       map[core.BlockID]pRegMap
	OUTTree      map[core.BlockID]pRegMap
	Stats        memPerfStats
	WorkSteps    int
	Aborted      bool
}

func canonicalRegionKey(d addrDesc) string {
	if !d.Known || d.Bytes <= 0 {
		return ""
	}
	if d.Space == addrSpaceConstant {
		return fmt.Sprintf("c:%s:%d:%x:%d", d.ObjectID, d.BaseVersion, d.UOffset, d.Bytes)
	}
	return fmt.Sprintf("s%d:%s:%d:%d:%d", d.Space, d.ObjectID, d.BaseVersion, d.Offset, d.Bytes)
}

func equalMemSources(a, b []memSourceID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mergeMemSources(a, b []memSourceID) []memSourceID {
	out := make([]memSourceID, 0, len(a)+len(b))
	seen := make(map[memSourceID]bool, len(a)+len(b))
	for _, s := range a {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range b {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func equalMemRegState(a, b memRegState) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind != memLatKnown {
		return true
	}
	return a.HasSingle == b.HasSingle &&
		a.StoreVer == b.StoreVer &&
		a.HasConst == b.HasConst &&
		a.ConstVal == b.ConstVal &&
		a.Bytes == b.Bytes &&
		a.ValType == b.ValType &&
		equalMemSources(a.Sources, b.Sources)
}

func equalMemStateVec(a, b []memRegState) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !equalMemRegState(a[i], b[i]) {
			return false
		}
	}
	return true
}

func meetMemRegState(a, b memRegState, blockID core.BlockID, dominates func(core.BlockID, core.BlockID) bool) memRegState {
	if a.Kind == memLatBottom {
		return b
	}
	if b.Kind == memLatBottom {
		return a
	}
	if a.Kind == memLatTop || b.Kind == memLatTop {
		return memRegState{Kind: memLatTop}
	}
	// Both are memLatKnown.
	if a.HasSingle && b.HasSingle && a.StoreVer == b.StoreVer {
		if dominates(a.StoreVer.BlockID, blockID) {
			res := a
			res.Sources = mergeMemSources(a.Sources, b.Sources)
			return res
		}
		return memRegState{Kind: memLatTop}
	}
	// Distinct store versions writing the exact same constant bit-pattern and width/type (e.g. B1).
	if a.HasConst && b.HasConst && a.ConstVal == b.ConstVal && a.Bytes == b.Bytes && a.ValType == b.ValType {
		return memRegState{
			Kind:     memLatKnown,
			HasConst: true,
			ConstVal: a.ConstVal,
			Bytes:    a.Bytes,
			ValType:  a.ValType,
			Sources:  mergeMemSources(a.Sources, b.Sources),
		}
	}
	return memRegState{Kind: memLatTop}
}

func (c *converter) buildOrderedBlockEffects(function core.Function) (map[core.BlockID][]memOrderedEffect, []addrDesc, map[string]int) {
	effects := make(map[core.BlockID][]memOrderedEffect, len(function.Blocks))
	var regions []addrDesc
	regIdx := make(map[string]int)
	addRegion := func(d addrDesc) {
		if !d.Known || d.Bytes <= 0 {
			return
		}
		k := canonicalRegionKey(d)
		if k == "" {
			return
		}
		if _, exists := regIdx[k]; !exists {
			regIdx[k] = len(regions)
			regions = append(regions, d)
		}
	}

	for _, b := range function.Blocks {
		var list []memOrderedEffect
		for idx, inst := range b.Instructions {
			switch inst.Kind {
			case core.OpStore:
				if len(inst.Operands) < 2 {
					continue
				}
				bits := c.operandWidth(inst.Operands[1], 0)
				bytes := int64(0)
				if bits > 0 && bits%8 == 0 {
					bytes = int64(bits / 8)
				}
				desc := c.resolveAddrDesc(inst.Operands[0], bytes)
				addRegion(desc)
				var hasConst bool
				var constVal uint64
				if inst.Operands[1].Kind == core.OperandConstant {
					constVal = literalUint64(inst.Operands[1].Literal)
					hasConst = true
				} else if inst.Operands[1].Kind == core.OperandValue {
					if cv, ok := c.staticConstUint64(inst.Operands[1].Value, 0); ok {
						constVal = cv
						hasConst = true
					}
				}
				vt := inst.Operands[1].Type
				if vt.Bits == 0 && bits > 0 {
					vt = integerType(bits)
				}
				list = append(list, memOrderedEffect{
					BlockID:  b.ID,
					InstIdx:  idx,
					Kind:     memEffStore,
					Desc:     desc,
					HasConst: hasConst,
					ConstVal: constVal,
					ValType:  vt,
					Volatile: inst.Effects&core.EffectVolatile != 0,
					MayTrap:  inst.Effects&core.EffectMayTrap != 0,
				})
			case core.OpLoad:
				if len(inst.Operands) == 0 {
					continue
				}
				bytes := int64(0)
				var vt core.ValueType
				if len(inst.Results) > 0 {
					vt = inst.Results[0].Type
					if vt.Bits > 0 && vt.Bits%8 == 0 {
						bytes = int64(vt.Bits / 8)
					}
				}
				desc := c.resolveAddrDesc(inst.Operands[0], bytes)
				addRegion(desc)
				list = append(list, memOrderedEffect{
					BlockID:  b.ID,
					InstIdx:  idx,
					Kind:     memEffLoad,
					Desc:     desc,
					ValType:  vt,
					Volatile: inst.Effects&core.EffectVolatile != 0,
					MayTrap:  inst.Effects&core.EffectMayTrap != 0,
				})
			case core.OpCall:
				targetName := ""
				if len(inst.Operands) > 0 && inst.Operands[0].Kind == core.OperandSymbol {
					targetName = inst.Operands[0].Name
				}
				var args []core.Operand
				if len(inst.Operands) > 1 {
					args = inst.Operands[1:]
				}
				list = append(list, memOrderedEffect{
					BlockID:    b.ID,
					InstIdx:    idx,
					Kind:       memEffCall,
					CallTarget: targetName,
					CallArgs:   args,
					MayTrap:    inst.Effects&core.EffectMayTrap != 0,
				})
			case core.OpIntrinsic:
				if len(inst.Operands) == 0 || inst.Operands[0].Kind != core.OperandSymbol {
					continue
				}
				sym := inst.Operands[0].Name
				if sym == "vec.store128" && len(inst.Operands) >= 2 {
					desc := c.resolveAddrDesc(inst.Operands[1], 16)
					addRegion(desc)
					list = append(list, memOrderedEffect{
						BlockID: b.ID,
						InstIdx: idx,
						Kind:    memEffVecStore,
						Desc:    desc,
					})
				} else if sym == "rep.movs" || sym == "rep.stos" || sym == "mem.copy" || sym == "mem.set" {
					list = append(list, memOrderedEffect{
						BlockID: b.ID,
						InstIdx: idx,
						Kind:    memEffBulkWrite,
					})
				} else if inst.Effects&(core.EffectWriteMemory|core.EffectCall|core.EffectVolatile|core.EffectUnknown) != 0 {
					list = append(list, memOrderedEffect{
						BlockID:  b.ID,
						InstIdx:  idx,
						Kind:     memEffBarrier,
						Volatile: inst.Effects&core.EffectVolatile != 0,
					})
				}
			}
		}
		effects[b.ID] = list
	}
	return effects, regions, regIdx
}

// effectOverlapIndex indexes all store/vec-store effects once so forwarding
// queries do not scan every effect in every block of the function.
type effectOverlapIndex struct {
	stores           []addrDesc
	frameIdx         *pPartitionIndex
	constIdx         *pPartitionIndex
	otherIdx         *pPartitionIndex
	hasBulkOrBarrier bool
	hasCall          bool
}

func buildEffectOverlapIndex(effects map[core.BlockID][]memOrderedEffect) *effectOverlapIndex {
	ix := &effectOverlapIndex{}
	for _, effs := range effects {
		for _, eff := range effs {
			switch eff.Kind {
			case memEffStore, memEffVecStore:
				id := len(ix.stores)
				ix.stores = append(ix.stores, eff.Desc)
				switch eff.Desc.Space {
				case addrSpaceFrame:
					ix.frameIdx = ix.frameIdx.insert(eff.Desc, id, "", nil)
				case addrSpaceConstant:
					ix.constIdx = ix.constIdx.insert(eff.Desc, id, "", nil)
				default:
					ix.otherIdx = ix.otherIdx.insert(eff.Desc, id, "", nil)
				}
			case memEffCall:
				ix.hasCall = true
			case memEffBulkWrite, memEffBarrier:
				ix.hasBulkOrBarrier = true
			}
		}
	}
	return ix
}

func (ix *effectOverlapIndex) queryStore(desc addrDesc, visit func(addrDesc)) bool {
	if ix == nil {
		return false
	}
	found := false
	query := func(idx *pPartitionIndex) {
		idx.queryMayOverlap(desc, nil, func(it ivItem) {
			if found || it.regID < 0 || it.regID >= len(ix.stores) {
				return
			}
			if addrIntervalsAlias(ix.stores[it.regID], desc) != aliasNo {
				found = true
				if visit != nil {
					visit(ix.stores[it.regID])
				}
			}
		})
	}
	switch desc.Space {
	case addrSpaceFrame:
		query(ix.frameIdx)
		query(ix.otherIdx)
	case addrSpaceConstant:
		query(ix.constIdx)
		query(ix.otherIdx)
	default:
		query(ix.frameIdx)
		query(ix.constIdx)
		query(ix.otherIdx)
	}
	return found
}

func (ix *effectOverlapIndex) overlapsStore(desc addrDesc) bool {
	if ix == nil {
		return false
	}
	if ix.hasBulkOrBarrier {
		return true
	}
	return ix.queryStore(desc, nil)
}

func (ix *effectOverlapIndex) exactFrameStore(desc addrDesc) bool {
	if ix == nil || ix.frameIdx == nil || !desc.Known || desc.Bytes <= 0 {
		return false
	}
	found := false
	ix.frameIdx.queryMayOverlap(desc, nil, func(it ivItem) {
		if found || it.regID < 0 || it.regID >= len(ix.stores) {
			return
		}
		eff := ix.stores[it.regID]
		if eff.Space == addrSpaceFrame && eff.Known &&
			eff.ObjectID == desc.ObjectID && eff.BaseVersion == desc.BaseVersion &&
			addrIntervalsAlias(eff, desc) != aliasNo {
			found = true
		}
	})
	return found
}

func (c *converter) solveMemoryDataflow(function core.Function, budget int) *memoryDataflow {
	if c.indexedMemory {
		return c.solveMemoryDataflowIndexed(function, budget)
	}
	effects, regions, regIdx := c.buildOrderedBlockEffects(function)
	df := &memoryDataflow{
		Regions:      regions,
		RegionByKey:  regIdx,
		BlockEffects: effects,
		EffectIndex:  buildEffectOverlapIndex(effects),
		IN:           make(map[core.BlockID][]memRegState, len(function.Blocks)),
		OUT:          make(map[core.BlockID][]memRegState, len(function.Blocks)),
	}
	if len(function.Blocks) == 0 || len(regions) == 0 {
		return df
	}

	makeTop := func() []memRegState {
		s := make([]memRegState, len(regions))
		for i := range s {
			s[i] = memRegState{Kind: memLatTop}
		}
		return s
	}

	if budget <= 0 || c.disableMemoryForwarding {
		df.Aborted = true
		for _, b := range function.Blocks {
			df.IN[b.ID] = makeTop()
			df.OUT[b.ID] = makeTop()
		}
		return df
	}

	entry := function.Blocks[0].ID
	if c.cfg != nil && c.cfg.Entry != 0 {
		entry = c.cfg.Entry
	}

	transfer := func(in []memRegState, effs []memOrderedEffect) []memRegState {
		cur := make([]memRegState, len(in))
		copy(cur, in)
		for _, eff := range effs {
			switch eff.Kind {
			case memEffStore:
				src := memSourceID{BlockID: eff.BlockID, InstIdx: eff.InstIdx, SubSeq: eff.SubSeq}
				for r := range regions {
					alias := addrIntervalsAlias(eff.Desc, regions[r])
					switch alias {
					case aliasNo:
						continue
					case aliasMust:
						if eff.Volatile || eff.Desc.Bytes <= 0 {
							cur[r] = memRegState{Kind: memLatTop}
						} else {
							cur[r] = memRegState{
								Kind:      memLatKnown,
								StoreVer:  src,
								HasSingle: true,
								HasConst:  eff.HasConst,
								ConstVal:  eff.ConstVal,
								Bytes:     eff.Desc.Bytes,
								ValType:   eff.ValType,
								Sources:   []memSourceID{src},
							}
						}
					default:
						// PartialAlias or MayAlias kills region to Top.
						cur[r] = memRegState{Kind: memLatTop}
					}
				}
			case memEffVecStore:
				for r := range regions {
					if addrIntervalsAlias(eff.Desc, regions[r]) != aliasNo {
						cur[r] = memRegState{Kind: memLatTop}
					}
				}
			case memEffCall:
				// Conservative call invalidation: kills all non-frame regions,
				// plus frame regions whenever frame address may escape.
				for r := range regions {
					if regions[r].Space != addrSpaceFrame || c.frameAddressEscapes {
						cur[r] = memRegState{Kind: memLatTop}
					}
				}
			case memEffBulkWrite, memEffBarrier:
				for r := range regions {
					cur[r] = memRegState{Kind: memLatTop}
				}
			}
		}
		return cur
	}

	succs := map[core.BlockID][]core.BlockID{}
	if c.cfg != nil {
		succs = c.cfg.Succs
	}
	rank := make(map[core.BlockID]int, len(function.Blocks))
	for i, id := range reversePostorder(entry, succs) {
		rank[id] = i
	}
	for i, b := range function.Blocks {
		if _, ok := rank[b.ID]; !ok {
			rank[b.ID] = len(rank) + i
		}
	}
	queue := &rpoBlockQueue{rank: rank}
	heap.Init(queue)
	heap.Push(queue, entry)
	inQueue := map[core.BlockID]bool{entry: true}

	for queue.Len() > 0 {
		if c.ctx != nil && c.ctx.Err() != nil {
			df.Aborted = true
			break
		}
		if df.WorkSteps >= budget {
			df.Aborted = true
			break
		}
		df.WorkSteps++
		b := heap.Pop(queue).(core.BlockID)
		inQueue[b] = false

		var inState []memRegState
		if b == entry {
			inState = makeTop()
		} else {
			inState = make([]memRegState, len(regions)) // all memLatBottom
			anyPred := false
			for _, p := range c.predsOf[b] {
				pOut, visited := df.OUT[p]
				if !visited {
					continue
				}
				anyPred = true
				for r := range regions {
					inState[r] = meetMemRegState(inState[r], pOut[r], b, c.blockDominates)
				}
			}
			if !anyPred {
				inState = makeTop()
			}
		}
		df.IN[b] = inState
		nextOut := transfer(inState, effects[b])
		prevOut, hadOut := df.OUT[b]
		if !hadOut || !equalMemStateVec(prevOut, nextOut) {
			df.OUT[b] = nextOut
			for _, s := range succs[b] {
				if !inQueue[s] {
					inQueue[s] = true
					heap.Push(queue, s)
				}
			}
		}
	}

	if df.Aborted {
		for _, b := range function.Blocks {
			df.IN[b.ID] = makeTop()
			df.OUT[b.ID] = makeTop()
		}
		return df
	}

	// Ensure any unvisited block gets Top (never temporary Bottom).
	for _, b := range function.Blocks {
		if _, ok := df.IN[b.ID]; !ok {
			df.IN[b.ID] = makeTop()
		}
		if _, ok := df.OUT[b.ID]; !ok {
			df.OUT[b.ID] = makeTop()
		}
	}
	return df
}

// rpoBlockQueue processes lower reverse-postorder ranks first so forward
// dataflow converges in fewer rounds than FIFO insertion order.
type rpoBlockQueue struct {
	items []core.BlockID
	rank  map[core.BlockID]int
}

func (q *rpoBlockQueue) Len() int { return len(q.items) }
func (q *rpoBlockQueue) Less(i, j int) bool {
	ri, oj := q.rank[q.items[i]], q.rank[q.items[j]]
	if ri != oj {
		return ri < oj
	}
	return q.items[i] < q.items[j]
}
func (q *rpoBlockQueue) Swap(i, j int) { q.items[i], q.items[j] = q.items[j], q.items[i] }
func (q *rpoBlockQueue) Push(x any)    { q.items = append(q.items, x.(core.BlockID)) }
func (q *rpoBlockQueue) Pop() any {
	n := len(q.items)
	x := q.items[n-1]
	q.items = q.items[:n-1]
	return x
}

func (c *converter) dfRegionStateAtEntry(blockID core.BlockID, desc addrDesc) (memRegState, bool) {
	if c.memDF == nil || c.memDF.Aborted {
		return memRegState{Kind: memLatTop}, false
	}
	k := canonicalRegionKey(desc)
	if k == "" {
		return memRegState{Kind: memLatTop}, false
	}
	r, ok := c.memDF.RegionByKey[k]
	if !ok {
		return memRegState{Kind: memLatTop}, false
	}
	if c.memDF.Indexed {
		if m, exists := c.memDF.INTree[blockID]; exists {
			return m.get(r), true
		}
		return memRegState{Kind: memLatTop}, false
	}
	in := c.memDF.IN[blockID]
	if r < 0 || r >= len(in) {
		return memRegState{Kind: memLatTop}, false
	}
	return in[r], true
}

func (c *converter) solveMemoryDataflowIndexed(function core.Function, budget int) *memoryDataflow {
	effects, regions, regIdx := c.buildOrderedBlockEffects(function)
	df := &memoryDataflow{
		Regions:      regions,
		RegionByKey:  regIdx,
		BlockEffects: effects,
		EffectIndex:  buildEffectOverlapIndex(effects),
		Indexed:      true,
		INTree:       make(map[core.BlockID]pRegMap, len(function.Blocks)),
		OUTTree:      make(map[core.BlockID]pRegMap, len(function.Blocks)),
	}
	if len(function.Blocks) == 0 || len(regions) == 0 {
		return df
	}
	topMap := pRegMap{defaultKind: memLatTop}
	if budget <= 0 || c.disableMemoryForwarding {
		df.Aborted = true
		for _, b := range function.Blocks {
			df.INTree[b.ID] = topMap
			df.OUTTree[b.ID] = topMap
		}
		return df
	}

	entry := function.Blocks[0].ID
	if c.cfg != nil && c.cfg.Entry != 0 {
		entry = c.cfg.Entry
	}

	regionIdx := buildStaticRegionIndex(regions, &df.Stats)
	domFn := c.blockDominates

	transfer := func(in pRegMap, effs []memOrderedEffect) pRegMap {
		if len(effs) == 0 {
			return in
		}
		cur := in
		for _, eff := range effs {
			switch eff.Kind {
			case memEffStore:
				src := memSourceID{BlockID: eff.BlockID, InstIdx: eff.InstIdx, SubSeq: eff.SubSeq}
				regionIdx.queryMayAlias(eff.Desc, &df.Stats, func(r int) {
					alias := addrIntervalsAlias(eff.Desc, regions[r])
					switch alias {
					case aliasNo:
						return
					case aliasMust:
						if eff.Volatile || eff.Desc.Bytes <= 0 {
							cur = cur.set(r, memRegState{Kind: memLatTop}, entry, domFn, &df.Stats)
						} else {
							cur = cur.set(r, memRegState{
								Kind:      memLatKnown,
								StoreVer:  src,
								HasSingle: true,
								HasConst:  eff.HasConst,
								ConstVal:  eff.ConstVal,
								Bytes:     eff.Desc.Bytes,
								ValType:   eff.ValType,
								Sources:   []memSourceID{src},
							}, entry, domFn, &df.Stats)
						}
					default:
						cur = cur.set(r, memRegState{Kind: memLatTop}, entry, domFn, &df.Stats)
					}
				})
			case memEffVecStore:
				regionIdx.queryMayAlias(eff.Desc, &df.Stats, func(r int) {
					if addrIntervalsAlias(eff.Desc, regions[r]) != aliasNo {
						cur = cur.set(r, memRegState{Kind: memLatTop}, entry, domFn, &df.Stats)
					}
				})
			case memEffCall:
				if c.frameAddressEscapes {
					cur = topMap
				} else if cur.root != nil {
					// Invalidate only currently-Known non-frame entries.
					var toKill []int
					regForEach(cur.root, func(r int, st memRegState) {
						if st.Kind == memLatKnown && regions[r].Space != addrSpaceFrame {
							toKill = append(toKill, r)
						}
					})
					for _, r := range toKill {
						cur = cur.set(r, memRegState{Kind: memLatTop}, entry, domFn, &df.Stats)
					}
				}
			case memEffBulkWrite, memEffBarrier:
				cur = topMap
			}
		}
		return cur
	}

	succs := map[core.BlockID][]core.BlockID{}
	if c.cfg != nil {
		succs = c.cfg.Succs
	}
	rank := make(map[core.BlockID]int, len(function.Blocks))
	for i, id := range reversePostorder(entry, succs) {
		rank[id] = i
	}
	for i, b := range function.Blocks {
		if _, ok := rank[b.ID]; !ok {
			rank[b.ID] = len(rank) + i
		}
	}
	queue := &rpoBlockQueue{rank: rank}
	heap.Init(queue)
	heap.Push(queue, entry)
	inQueue := map[core.BlockID]bool{entry: true}

	for queue.Len() > 0 {
		if c.ctx != nil && c.ctx.Err() != nil {
			df.Aborted = true
			break
		}
		if df.WorkSteps >= budget {
			df.Aborted = true
			break
		}
		df.WorkSteps++
		df.Stats.WorklistPops++
		b := heap.Pop(queue).(core.BlockID)
		inQueue[b] = false

		var inState pRegMap
		if b == entry {
			inState = topMap
		} else {
			inState = pRegMap{defaultKind: memLatBottom}
			anyPred := false
			for _, p := range c.predsOf[b] {
				pOut, visited := df.OUTTree[p]
				if !visited {
					continue
				}
				if !anyPred {
					inState = pOut
					anyPred = true
				} else {
					inState = meetPRegMap(inState, pOut, entry, b, domFn, &df.Stats)
				}
			}
			if !anyPred {
				inState = topMap
			}
		}
		df.INTree[b] = inState
		nextOut := transfer(inState, effects[b])
		prevOut, hadOut := df.OUTTree[b]
		if !hadOut || !equalPRegMap(prevOut, nextOut) {
			df.OUTTree[b] = nextOut
			for _, s := range succs[b] {
				if !inQueue[s] {
					inQueue[s] = true
					heap.Push(queue, s)
				}
			}
		}
	}

	if df.Aborted {
		for _, b := range function.Blocks {
			df.INTree[b.ID] = topMap
			df.OUTTree[b.ID] = topMap
		}
		return df
	}

	for _, b := range function.Blocks {
		if _, ok := df.INTree[b.ID]; !ok {
			df.INTree[b.ID] = topMap
		}
		if _, ok := df.OUTTree[b.ID]; !ok {
			df.OUTTree[b.ID] = topMap
		}
	}
	return df
}

func (c *converter) resolveDataflowValue(st memRegState) ssa.Value {
	if st.Kind != memLatKnown {
		return nil
	}
	if st.HasSingle {
		if v := c.memStoreValBySource[st.StoreVer]; v != nil {
			return v
		}
	}
	if st.HasConst {
		typ := c.typeFor(st.ValType)
		if typ == nil && st.Bytes > 0 {
			typ = c.typeFor(integerType(uint16(st.Bytes * 8)))
		}
		if cst := c.builder.EmitConstInst(int64(st.ConstVal)); cst != nil {
			if typ != nil {
				cst.SetType(typ)
			}
			return cst
		}
	}
	return nil
}
