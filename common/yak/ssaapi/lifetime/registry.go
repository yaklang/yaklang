package lifetime

import (
	"sort"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// ObjectState is the lifetime state of a heap object on a CFG path.
type ObjectState int

const (
	StateAlive ObjectState = iota
	StateFreed
)

// registry is a read-only view over the memory facts maintained by the SSA
// builder. Lifetime analyses no longer own alloc/free/deref state.
type registry struct {
	store *ssa.MemFactStore
}

func (r *registry) derefPtr(siteID int64) (int64, bool) {
	if r == nil || r.store == nil || siteID <= 0 {
		return 0, false
	}
	for _, op := range r.store.OpsBySite(siteID) {
		if op == nil {
			continue
		}
		if ssadb.MemOpKind(op.OpKind) == ssadb.MemOpDeref && op.TargetID > 0 {
			return op.TargetID, true
		}
	}
	return 0, false
}

func (r *registry) isAlloc(id int64) bool {
	if r == nil || r.store == nil || id <= 0 {
		return false
	}
	obj, ok := r.store.GetObject(id)
	return ok && obj != nil && ssadb.MemObjectKind(obj.Kind) == ssadb.MemObjectHeap
}

// IsAlloc reports whether value id is a registered heap allocation.
func IsAlloc(prog *ssa.Program, id int64) bool {
	if prog == nil {
		return false
	}
	return (&registry{store: prog.MemFacts()}).isAlloc(id)
}

func (r *registry) snapshotAlloc() map[int64]struct{} {
	out := make(map[int64]struct{})
	if r == nil || r.store == nil {
		return out
	}
	for _, obj := range r.store.ObjectsByKind(ssadb.MemObjectHeap) {
		if obj != nil && obj.ObjectID > 0 {
			out[obj.ObjectID] = struct{}{}
		}
	}
	return out
}

func (r *registry) snapshotKills() map[int64][]int64 {
	out := make(map[int64][]int64)
	if r == nil || r.store == nil {
		return out
	}
	for _, op := range r.store.OpsByKinds(ssadb.MemOpFree, ssadb.MemOpRealloc, ssadb.MemOpMove) {
		if op == nil || op.SiteID <= 0 || op.TargetID <= 0 {
			continue
		}
		out[op.SiteID] = append(out[op.SiteID], op.TargetID)
	}
	return out
}

func (r *registry) snapshotDerefs() map[int64]int64 {
	out := make(map[int64]int64)
	if r == nil || r.store == nil {
		return out
	}
	for _, op := range r.store.OpsByKinds(ssadb.MemOpDeref) {
		if op == nil || op.SiteID <= 0 || op.TargetID <= 0 {
			continue
		}
		out[op.SiteID] = op.TargetID
	}
	return out
}

func (r *registry) killArgs(callID int64) []int64 {
	if r == nil || r.store == nil || callID <= 0 {
		return nil
	}
	var out []int64
	for _, op := range r.store.OpsBySite(callID) {
		if op == nil || op.TargetID <= 0 {
			continue
		}
		switch ssadb.MemOpKind(op.OpKind) {
		case ssadb.MemOpFree, ssadb.MemOpRealloc, ssadb.MemOpMove:
			out = append(out, op.TargetID)
		}
	}
	return out
}

func resolveProgValue(prog *ssa.Program, id int64) ssa.Value {
	if prog == nil || id <= 0 {
		return nil
	}
	inst, ok := prog.GetInstructionById(id)
	if !ok || inst == nil {
		return nil
	}
	inst = resolveInstruction(inst)
	v, _ := inst.(ssa.Value)
	return v
}

// ListHeapAllocs returns registered / stamped heap allocation values in prog.
func ListHeapAllocs(prog *ssa.Program) []ssa.Value {
	if prog == nil {
		return nil
	}
	seen := make(map[int64]struct{})
	var out []ssa.Value
	add := func(v ssa.Value) {
		if v == nil || v.GetId() <= 0 {
			return
		}
		id := v.GetId()
		if _, ok := seen[id]; ok {
			return
		}
		if !isHeapAllocValue(v) && !IsAlloc(prog, id) {
			return
		}
		seen[id] = struct{}{}
		out = append(out, v)
	}
	r := &registry{store: prog.MemFacts()}
	for id := range r.snapshotAlloc() {
		add(resolveProgValue(prog, id))
	}
	prog.EachFunction(func(fn *ssa.Function) {
		if fn == nil {
			return
		}
		defer func() { _ = recover() }()
		for _, bid := range fn.Blocks {
			b, ok := fn.GetBasicBlockByID(bid)
			if !ok || b == nil {
				continue
			}
			for _, iid := range append(append([]int64{}, b.Phis...), b.Insts...) {
				inst, ok := b.GetInstructionById(iid)
				if !ok || inst == nil {
					continue
				}
				if v, ok := resolveInstruction(inst).(ssa.Value); ok {
					add(v)
				}
			}
		}
	})
	return out
}

// ListFreeCalls returns free calls recorded in memory facts.
func ListFreeCalls(prog *ssa.Program) []ssa.Value {
	if prog == nil {
		return nil
	}
	seen := make(map[int64]struct{})
	var out []ssa.Value
	add := func(v ssa.Value) {
		if v == nil || v.GetId() <= 0 {
			return
		}
		if _, ok := seen[v.GetId()]; ok {
			return
		}
		seen[v.GetId()] = struct{}{}
		out = append(out, v)
	}
	r := &registry{store: prog.MemFacts()}
	for id := range r.snapshotKills() {
		add(resolveProgValue(prog, id))
	}
	// Pick up free() calls that may lack a recorded effect (e.g. DB reload).
	prog.EachFunction(func(fn *ssa.Function) {
		if fn == nil {
			return
		}
		defer func() { _ = recover() }()
		for _, bid := range fn.Blocks {
			b, ok := fn.GetBasicBlockByID(bid)
			if !ok || b == nil {
				continue
			}
			for _, iid := range b.Insts {
				inst, ok := b.GetInstructionById(iid)
				if !ok || inst == nil {
					continue
				}
				call, ok := ssa.ToCall(resolveInstruction(inst))
				if !ok || call == nil || !isFreeCall(call, r) {
					continue
				}
				add(call)
			}
		}
	})
	return out
}

// ListDerefSites returns explicit *p load sites recorded in memory facts.
func ListDerefSites(prog *ssa.Program) []ssa.Value {
	if prog == nil {
		return nil
	}
	r := &registry{store: prog.MemFacts()}
	var out []ssa.Value
	seen := make(map[int64]struct{})
	for siteID := range r.snapshotDerefs() {
		v := resolveProgValue(prog, siteID)
		if write, ok := ssa.ToBinOp(v); ok && write.Op == ssa.OpStore {
			continue // derefSite() selects reads; stores still participate in lifetime checks.
		}
		if v == nil || v.GetId() <= 0 {
			continue
		}
		if _, ok := seen[v.GetId()]; ok {
			continue
		}
		seen[v.GetId()] = struct{}{}
		out = append(out, v)
	}
	return out
}

// ListHeapAllocsRelated filters ListHeapAllocs by pointer/object seed relatedness.
func ListHeapAllocsRelated(prog *ssa.Program, seeds []ssa.Value) []ssa.Value {
	return filterValuesBySeeds(ListHeapAllocs(prog), seeds)
}

// ListFreeCallsRelated filters ListFreeCalls by seed relatedness (call or killed args).
func ListFreeCallsRelated(prog *ssa.Program, seeds []ssa.Value) []ssa.Value {
	if len(seeds) == 0 {
		return nil
	}
	seedIDs := expandLifetimeSeedIDs(seeds)
	if len(seedIDs) == 0 {
		return nil
	}
	r := &registry{store: prog.MemFacts()}
	var out []ssa.Value
	for _, c := range ListFreeCalls(prog) {
		if c == nil {
			continue
		}
		if _, ok := seedIDs[c.GetId()]; ok {
			out = append(out, c)
			continue
		}
		for _, aid := range r.killArgs(c.GetId()) {
			if _, ok := seedIDs[aid]; ok {
				out = append(out, c)
				break
			}
		}
		if call, ok := ssa.ToCall(c); ok && call != nil {
			for _, aid := range call.Args {
				if _, ok := seedIDs[aid]; ok {
					out = append(out, c)
					break
				}
			}
		}
	}
	return out
}

// ListDerefSitesRelated filters deref sites whose pointer operand relates to seeds.
func ListDerefSitesRelated(prog *ssa.Program, seeds []ssa.Value) []ssa.Value {
	if len(seeds) == 0 {
		return nil
	}
	seedIDs := expandLifetimeSeedIDs(seeds)
	if len(seedIDs) == 0 {
		return nil
	}
	r := &registry{store: prog.MemFacts()}
	var out []ssa.Value
	for _, site := range ListDerefSites(prog) {
		if site == nil {
			continue
		}
		if _, ok := seedIDs[site.GetId()]; ok {
			out = append(out, site)
			continue
		}
		if ptrID, ok := r.derefPtr(site.GetId()); ok {
			if _, hit := seedIDs[ptrID]; hit {
				out = append(out, site)
				continue
			}
		}
		if ptr := registeredDerefPointer(site, r); ptr != nil {
			if _, ok := seedIDs[ptr.GetId()]; ok {
				out = append(out, site)
			}
		}
	}
	return out
}

func filterValuesBySeeds(vals []ssa.Value, seeds []ssa.Value) []ssa.Value {
	if len(seeds) == 0 {
		return nil
	}
	seedIDs := expandLifetimeSeedIDs(seeds)
	if len(seedIDs) == 0 {
		return nil
	}
	var out []ssa.Value
	for _, v := range vals {
		if v == nil {
			continue
		}
		if _, ok := seedIDs[v.GetId()]; ok {
			out = append(out, v)
			continue
		}
		if pid := paramObjectID(v); pid > 0 {
			if _, ok := seedIDs[pid]; ok {
				out = append(out, v)
			}
		}
	}
	return out
}

// sortedIDs is used by tests and deterministic reports.
func sortedIDs(ids []int64) []int64 {
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}
