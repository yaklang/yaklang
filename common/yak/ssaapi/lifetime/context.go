package lifetime

import (
	"context"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// programState holds per-Program analysis caches: registry, function index,
// callee summaries, and memoized full-program findings.
type programState struct {
	reg  *registry
	prog *ssa.Program

	indexOnce       sync.Once
	byID            map[int64]*ssa.Function
	byName          map[string][]*ssa.Function // exact name and basename keys
	callsOnce       sync.Once
	callersByCallee map[int64][]int64 // callee id -> caller function ids

	summaryOnce sync.Once
	summaries   *calleeSummaries

	sizeArgsOnce sync.Once
	sizeArgs     map[int64]map[int]int64 // callee function -> param index -> unique constant

	uafOnce     sync.Once
	uafFindings []*Finding

	npdOnce     sync.Once
	npdFindings []*Finding

	leakOnce     sync.Once
	leakFindings []*Finding
}

func getState(prog *ssa.Program) *programState {
	if prog == nil {
		return nil
	}
	store := prog.MemFacts()
	if store == nil {
		return nil
	}
	state, _ := store.GetAnalysisState(func() any {
		return &programState{reg: &registry{store: store}, prog: prog}
	}).(*programState)
	return state
}

// getReg returns the heap/kill/deref registry for prog (via programState).
func getReg(prog *ssa.Program) *registry {
	st := getState(prog)
	if st == nil {
		return nil
	}
	return st.reg
}

func (st *programState) ensureIndex(prog *ssa.Program) {
	if st == nil || prog == nil {
		return
	}
	st.indexOnce.Do(func() {
		st.byID = make(map[int64]*ssa.Function)
		st.byName = make(map[string][]*ssa.Function)
		st.callersByCallee = make(map[int64][]int64)
		// Query function rows directly instead of walking every function body.
		// On DB-backed programs this is one indexed read; on in-memory programs
		// it only filters the resident instruction snapshot.
		for _, inst := range ssa.MatchInstructionByOpcodes(context.Background(), prog, ssa.SSAOpcodeFunction) {
			fn, ok := ssa.ToFunction(inst)
			if !ok || fn == nil || fn.GetId() <= 0 {
				continue
			}
			st.byID[fn.GetId()] = fn
			name := fn.GetName()
			if name == "" {
				continue
			}
			st.byName[name] = append(st.byName[name], fn)
			base := name
			if i := strings.LastIndex(base, "."); i >= 0 {
				base = base[i+1:]
			}
			base = strings.TrimPrefix(base, "Function-")
			if base != "" && base != name {
				st.byName[base] = append(st.byName[base], fn)
			}
		}
	})
}

// ensureCallers builds the reverse call graph after ensureIndex completed.
// resolveCalleeFuncIDs consults ensureIndex, so this pass must run outside the
// index Once callback.
func (st *programState) ensureCallers(prog *ssa.Program) {
	if st == nil || prog == nil {
		return
	}
	st.callsOnce.Do(func() {
		st.ensureIndex(prog)
		st.callersByCallee = make(map[int64][]int64)
		// Query call rows directly; do not materialize every function body just
		// to discover the small subset of functions that contain calls.
		for _, inst := range ssa.MatchInstructionByOpcodes(context.Background(), prog, ssa.SSAOpcodeCall) {
			call, ok := ssa.ToCall(resolveInstruction(inst))
			if !ok || call == nil {
				continue
			}
			caller := call.GetFunc()
			if caller == nil || caller.GetId() <= 0 {
				continue
			}
			fid := caller.GetId()
			for _, callee := range resolveCalleeFuncIDs(call) {
				st.callersByCallee[callee] = append(st.callersByCallee[callee], fid)
			}
		}
	})
}

// ensureSizeArgs resolves constant sizes passed to allocator wrappers. An
// allocation inside a callee often records the callee's size parameter rather
// than a literal. Scanning only callers of those callees keeps this pass out of
// unrelated functions.
func (st *programState) ensureSizeArgs(prog *ssa.Program) {
	if st == nil || prog == nil {
		return
	}
	st.sizeArgsOnce.Do(func() {
		st.sizeArgs = make(map[int64]map[int]int64)
		store := prog.MemFacts()
		if store == nil {
			return
		}
		targets := make(map[int64]map[int]struct{})
		for _, obj := range store.ObjectsByKind(ssadb.MemObjectHeap) {
			if obj == nil || obj.SizeValueID <= 0 {
				continue
			}
			value := resolveInstructionValue(prog, obj.SizeValueID)
			param, ok := value.(*ssa.Parameter)
			if !ok || param == nil {
				continue
			}
			fn := param.GetFunc()
			if fn == nil || fn.GetId() <= 0 {
				continue
			}
			index := -1
			for i, id := range fn.Params {
				if id == param.GetId() {
					index = i
					break
				}
			}
			if index < 0 {
				continue
			}
			if targets[fn.GetId()] == nil {
				targets[fn.GetId()] = make(map[int]struct{})
			}
			targets[fn.GetId()][index] = struct{}{}
		}
		if len(targets) == 0 {
			return
		}
		st.ensureCallers(prog)
		// Collect one constant per (callee, param). A call with an unknown or
		// different argument makes that param unusable: a single capacity cannot
		// describe all call sites.
		seen := make(map[int64]map[int]map[int64]struct{})
		for calleeID := range targets {
			seen[calleeID] = make(map[int]map[int64]struct{})
			for index := range targets[calleeID] {
				seen[calleeID][index] = make(map[int64]struct{})
			}
		}
		unknown := make(map[int64]map[int]bool)
		for calleeID := range targets {
			unknown[calleeID] = make(map[int]bool)
		}
		visited := make(map[int64]struct{})
		for calleeID := range targets {
			for _, callerID := range st.callersByCallee[calleeID] {
				if _, ok := visited[callerID]; ok {
					continue
				}
				visited[callerID] = struct{}{}
				fn := st.funcByID(callerID)
				if fn == nil {
					continue
				}
				for _, bid := range fn.Blocks {
					block, ok := fn.GetBasicBlockByID(bid)
					if !ok || block == nil {
						continue
					}
					for _, iid := range block.Insts {
						inst, ok := block.GetInstructionById(iid)
						if !ok || inst == nil {
							continue
						}
						call, ok := ssa.ToCall(resolveInstruction(inst))
						if !ok || call == nil {
							continue
						}
						for _, calledID := range resolveCalleeFuncIDs(call) {
							params := targets[calledID]
							if len(params) == 0 {
								continue
							}
							for index := range params {
								if index >= len(call.Args) {
									unknown[calledID][index] = true
									continue
								}
								arg, ok := call.GetValueById(call.Args[index])
								if !ok || arg == nil {
									unknown[calledID][index] = true
									continue
								}
								if n, ok := ssa.EvalConstIntValue(arg); ok && n >= 0 {
									seen[calledID][index][n] = struct{}{}
								} else {
									unknown[calledID][index] = true
								}
							}
						}
					}
				}
			}
		}
		for calleeID, params := range targets {
			values := make(map[int]int64)
			for index := range params {
				if unknown[calleeID][index] || len(seen[calleeID][index]) != 1 {
					continue
				}
				for n := range seen[calleeID][index] {
					values[index] = n
				}
			}
			if len(values) > 0 {
				st.sizeArgs[calleeID] = values
			}
		}
	})
}

// resolveSizeValue returns a constant size, following one function parameter
// back to the unique constant passed by its callers, or one call result back to
// a constant return value.
func (st *programState) resolveSizeValue(prog *ssa.Program, id int64) (int64, bool) {
	return st.resolveSizeValueDepth(prog, id, 0)
}

func (st *programState) resolveSizeValueDepth(prog *ssa.Program, id int64, depth int) (int64, bool) {
	if depth > 4 {
		return 0, false
	}
	value := resolveInstructionValue(prog, id)
	if value == nil {
		return 0, false
	}
	if n, ok := ssa.EvalConstIntValue(value); ok && n >= 0 {
		return n, true
	}
	switch v := value.(type) {
	case *ssa.Parameter:
		fn := v.GetFunc()
		if fn == nil {
			return 0, false
		}
		st.ensureSizeArgs(prog)
		index := -1
		for i, pid := range fn.Params {
			if pid == v.GetId() {
				index = i
				break
			}
		}
		if index < 0 {
			return 0, false
		}
		n, ok := st.sizeArgs[fn.GetId()][index]
		return n, ok
	case *ssa.Call:
		return st.resolveCallSize(prog, v, depth+1)
	}
	return 0, false
}

// resolveCallSize returns a constant only when every reachable return of every
// directly resolved callee yields the same value.
func (st *programState) resolveCallSize(prog *ssa.Program, call *ssa.Call, depth int) (int64, bool) {
	if call == nil {
		return 0, false
	}
	st.ensureIndex(prog)
	var result int64
	found := false
	for _, calleeID := range resolveCalleeFuncIDs(call) {
		fn := st.funcByID(calleeID)
		if fn == nil {
			return 0, false
		}
		returned := false
		for _, bid := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(bid)
			if !ok || block == nil {
				continue
			}
			for _, iid := range block.Insts {
				inst, ok := block.GetInstructionById(iid)
				if !ok || inst == nil {
					continue
				}
				ret, ok := ssa.ToReturn(resolveInstruction(inst))
				if !ok || ret == nil || len(ret.Results) == 0 {
					continue
				}
				returned = true
				n, ok := st.resolveSizeValueDepth(prog, ret.Results[0], depth)
				if !ok {
					return 0, false
				}
				if found && n != result {
					return 0, false
				}
				result = n
				found = true
			}
		}
		if !returned {
			return 0, false
		}
	}
	return result, found
}

func (st *programState) funcByID(id int64) *ssa.Function {
	if st == nil || id <= 0 {
		return nil
	}
	if fn := st.byID[id]; fn != nil {
		return fn
	}
	if st.prog == nil {
		return nil
	}
	inst, ok := st.prog.GetInstructionById(id)
	if !ok || inst == nil {
		return nil
	}
	fn, ok := ssa.ToFunction(inst)
	if !ok || fn == nil {
		return nil
	}
	return fn
}

func (st *programState) funcsByName(name string) []*ssa.Function {
	if st == nil || name == "" {
		return nil
	}
	return st.byName[name]
}

func (st *programState) ensureSummaries(prog *ssa.Program) *calleeSummaries {
	if st == nil || prog == nil {
		return &calleeSummaries{
			freeParams:      make(map[int64]map[int]struct{}),
			freeDerefParams: make(map[int64]map[int]struct{}),
			derefParams:     make(map[int64]map[int]struct{}),
		}
	}
	st.summaryOnce.Do(func() {
		st.ensureIndex(prog)
		st.summaries = buildCalleeSummaries(prog, st.reg)
	})
	return st.summaries
}
