package lifetime

import (
	"context"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// calleeSummaries aggregates interprocedural formal-parameter effects:
// which formals are freed, freed through *, or dereferenced.
type calleeSummaries struct {
	freeParams      map[int64]map[int]struct{}
	freeDerefParams map[int64]map[int]struct{}
	derefParams     map[int64]map[int]struct{}
}

func emptyCalleeSummaries() *calleeSummaries {
	return &calleeSummaries{
		freeParams:      make(map[int64]map[int]struct{}),
		freeDerefParams: make(map[int64]map[int]struct{}),
		derefParams:     make(map[int64]map[int]struct{}),
	}
}

func ensureIdxMap(m map[int64]map[int]struct{}, fid int64) map[int]struct{} {
	dst := m[fid]
	if dst == nil {
		dst = make(map[int]struct{})
		m[fid] = dst
	}
	return dst
}

func pruneEmpty(m map[int64]map[int]struct{}, fid int64) {
	if len(m[fid]) == 0 {
		delete(m, fid)
	}
}

// summaryCall is one call site kept for summary propagation. Resolving the
// callee once avoids re-walking every function for each fixpoint round.
type summaryCall struct {
	call    *ssa.Call
	callees []int64
	isFree  bool
}

// buildCalleeSummaries derives direct free/deref effects from relational facts,
// then propagates them through the call graph. Only functions that own a
// lifecycle fact, or that contain a call, are materialized.
func buildCalleeSummaries(prog *ssa.Program, st *programState) *calleeSummaries {
	out := emptyCalleeSummaries()
	if prog == nil || st == nil {
		return out
	}
	store := prog.MemFacts()
	if store == nil {
		return out
	}

	markDeref := func(aliases map[int64]int, deref map[int]struct{}, v ssa.Value) {
		if v == nil {
			return
		}
		if idx, ok := aliases[v.GetId()]; ok {
			deref[idx] = struct{}{}
		}
		if pid := paramObjectID(v); pid > 0 {
			if idx, ok := aliases[pid]; ok {
				deref[idx] = struct{}{}
			}
		}
	}

	aliasesCache := make(map[int64]map[int64]int)
	aliasesFor := func(fn *ssa.Function) map[int64]int {
		if fn == nil {
			return nil
		}
		if aliases, ok := aliasesCache[fn.GetId()]; ok {
			return aliases
		}
		aliases := collectParamAliases(fn)
		aliasesCache[fn.GetId()] = aliases
		return aliases
	}
	getFunction := func(id int64) *ssa.Function {
		if id <= 0 {
			return nil
		}
		return st.funcByID(id)
	}

	// Pass 1: direct effects come from the fact rows emitted by the frontend.
	// Load/Store targets are pointer dereferences; field projections also emit
	// a Deref row, so this covers all languages using the shared EmitLoad /
	// EmitStore / EmitFieldAddr path.
	for _, op := range store.OpsByKinds(
		ssadb.MemOpFree, ssadb.MemOpRealloc, ssadb.MemOpMove,
		ssadb.MemOpDeref, ssadb.MemOpDerefBase, ssadb.MemOpLoad, ssadb.MemOpStore,
	) {
		if op == nil || op.FuncID <= 0 || op.TargetID <= 0 {
			continue
		}
		fn := getFunction(op.FuncID)
		if fn == nil {
			continue
		}
		aliases := aliasesFor(fn)
		av := resolveProgValue(prog, op.TargetID)
		if av == nil {
			continue
		}
		switch ssadb.MemOpKind(op.OpKind) {
		case ssadb.MemOpDeref, ssadb.MemOpDerefBase, ssadb.MemOpLoad, ssadb.MemOpStore:
			if len(aliases) > 0 {
				markDeref(aliases, ensureIdxMap(out.derefParams, fn.GetId()), av)
			}
		case ssadb.MemOpFree, ssadb.MemOpRealloc, ssadb.MemOpMove:
			idx, throughStar, hit := classifyFreeArg(av, aliases)
			if !hit {
				continue
			}
			if throughStar {
				ensureIdxMap(out.freeDerefParams, fn.GetId())[idx] = struct{}{}
			} else {
				ensureIdxMap(out.freeParams, fn.GetId())[idx] = struct{}{}
			}
		}
	}

	callsByFunc := make(map[int64][]summaryCall)
	callers := make(map[int64][]int64)
	functions := make(map[int64]*ssa.Function)

	// Pass 2: collect call edges without materializing every function body.
	for _, inst := range ssa.MatchInstructionByOpcodes(context.Background(), prog, ssa.SSAOpcodeCall) {
		call, ok := ssa.ToCall(resolveInstruction(inst))
		if !ok || call == nil {
			continue
		}
		fn := call.GetFunc()
		if fn == nil || fn.GetId() <= 0 {
			continue
		}
		fid := fn.GetId()
		functions[fid] = fn
		callees := resolveCalleeFuncIDs(call)
		if len(callees) == 0 {
			continue
		}
		callsByFunc[fid] = append(callsByFunc[fid], summaryCall{
			call:    call,
			callees: callees,
			isFree:  isFreeCall(call, st.reg),
		})
		for _, cid := range callees {
			callers[cid] = append(callers[cid], fid)
		}
	}

	// Pass 3: worklist over the call graph. A caller is revisited only when a
	// callee summary changed.
	queue := make([]int64, 0, len(callsByFunc))
	queued := make(map[int64]bool, len(callsByFunc))
	enqueue := func(fid int64) {
		if fid <= 0 || queued[fid] {
			return
		}
		queued[fid] = true
		queue = append(queue, fid)
	}
	for fid := range callsByFunc {
		enqueue(fid)
	}
	for len(queue) > 0 {
		fid := queue[0]
		queue = queue[1:]
		queued[fid] = false
		fn := functions[fid]
		if fn == nil {
			continue
		}
		aliases := aliasesFor(fn)
		freed := ensureIdxMap(out.freeParams, fid)
		freedStar := ensureIdxMap(out.freeDerefParams, fid)
		deref := ensureIdxMap(out.derefParams, fid)
		beforeFree := len(freed)
		beforeStar := len(freedStar)
		beforeDeref := len(deref)

		for _, site := range callsByFunc[fid] {
			call := site.call
			if call == nil {
				continue
			}
			for _, cid := range site.callees {
				if !site.isFree {
					if idxs, ok := out.freeParams[cid]; ok {
						for idx := range idxs {
							if idx < 0 || idx >= len(call.Args) {
								continue
							}
							aid := call.Args[idx]
							if pidx, ok := aliases[aid]; ok {
								freed[pidx] = struct{}{}
								continue
							}
							if av, ok := call.GetValueById(aid); ok && av != nil {
								if p, ok := ssa.ToParameter(av); ok && p != nil && !p.IsFreeValue {
									freed[p.FormalParameterIndex] = struct{}{}
								}
							}
						}
					}
					if idxs, ok := out.freeDerefParams[cid]; ok {
						for idx := range idxs {
							if idx < 0 || idx >= len(call.Args) {
								continue
							}
							aid := call.Args[idx]
							if pidx, ok := aliases[aid]; ok {
								freedStar[pidx] = struct{}{}
								continue
							}
							if av, ok := call.GetValueById(aid); ok && av != nil {
								if i, _, hit := classifyFreeArg(av, aliases); hit {
									freedStar[i] = struct{}{}
								}
							}
						}
					}
				}
				if idxs, ok := out.derefParams[cid]; ok {
					for idx := range idxs {
						if idx < 0 || idx >= len(call.Args) {
							continue
						}
						if av, ok := call.GetValueById(call.Args[idx]); ok {
							markDeref(aliases, deref, av)
						}
					}
				}
			}
		}
		pruneEmpty(out.freeParams, fid)
		pruneEmpty(out.freeDerefParams, fid)
		pruneEmpty(out.derefParams, fid)
		if len(freed) > beforeFree || len(freedStar) > beforeStar || len(deref) > beforeDeref {
			for _, caller := range callers[fid] {
				enqueue(caller)
			}
		}
	}
	return out
}
