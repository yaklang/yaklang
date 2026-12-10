package ssaapi

import (
	"strings"

	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/lifetime"
)

// Lifetime native calls. Every query reads the relational memory facts of the
// program (or the in-memory fact store) and returns either findings or raw
// values. They share one runner, one seed resolver and one fact-coverage gate.

// NativeCall_UAF finds use-after-free sites via lifetime analysis.
// Double-free is included as a UAF subtype (second free of a Freed object).
// Usage:
//   - *<uaf()> as $uaf                      // all UAF / double-free sites
//   - $ptr<uaf()> as $uaf                   // findings related to $ptr
//   - <uaf(target=$ptr)> as $uaf            // same, named target (receiver may be *)
//   - <uaf(kind="double-free")>             // optional kind filter
//   - free?(* #-> <uaf()>) as $free         // keep free() calls whose pointer has UAF
const NativeCall_UAF = "uaf"

// NativeCall_DoubleFree finds double-free sites (UAF subtype).
// Usage:
//   - *<doubleFree()> as $df
//   - $ptr<doubleFree()> / <doubleFree(target=$ptr)>
const NativeCall_DoubleFree = "doubleFree"

// NativeCall_OOB finds out-of-bounds memory accesses whose offset and object
// capacity are both statically known.
//
// Usage:
//   - *<oob()> as $hit
//   - $buf<oob()> / <oob(target=$buf)>
const NativeCall_OOB = "oob"

// NativeCall_HeapAlloc returns heap allocation sites (malloc/calloc/… wrappers).
// Usage:
//   - *<heapAlloc()> as $alloc
//   - $ptr<heapAlloc()> / <heapAlloc(target=$ptr)>
const NativeCall_HeapAlloc = "heapAlloc"

// NativeCall_FreeCall returns free / MarkFree call sites.
// Usage:
//   - *<freeCall()> as $free
//   - $ptr<freeCall()> / <freeCall(target=$ptr)>
const NativeCall_FreeCall = "freeCall"

// NativeCall_DerefSite returns explicit *p load sites (MarkDeref).
// Usage:
//   - *<derefSite()> as $d
//   - $ptr<derefSite()> / <derefSite(target=$ptr)>
const NativeCall_DerefSite = "derefSite"

// NativeCall_UninitializedRead finds reachable uses of declarations that the
// frontend explicitly marks as uninitialized.
// Usage:
//   - *<uninitializedRead()> as $hit
const NativeCall_UninitializedRead = "uninitializedRead"

// NativeCall_MemLeak finds heap allocations that may leak at function exit.
// Usage:
//   - *<memLeak()> as $leak
//   - $ptr<memLeak()> / <memLeak(target=$ptr)>
const NativeCall_MemLeak = "memLeak"

// NativeCall_NullCheck returns null/non-null branch conditions (if (p), p==NULL, …).
// Usage:
//   - *<nullCheck()> as $chk
//   - $ptr<nullCheck()> / <nullCheck(target=$ptr)>
const NativeCall_NullCheck = "nullCheck"

// Lifetime queries.

func nativeCallUAF(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, lifetimeQuery{
		opName: NativeCall_UAF,
		findings: func(prog *ssa.Program, seeds []ssa.Value, full bool) []*lifetime.Finding {
			if full {
				return lifetime.FindUAFUses(prog)
			}
			return lifetime.FindUAFUsesRelated(prog, seeds)
		},
		kindOK: func(kind string) bool {
			return kind == lifetime.KindUAF || kind == lifetime.KindDoubleFree
		},
	})
}

func nativeCallDoubleFree(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, lifetimeQuery{
		opName: NativeCall_DoubleFree,
		findings: func(prog *ssa.Program, seeds []ssa.Value, full bool) []*lifetime.Finding {
			if full {
				return lifetime.FindUAFUses(prog)
			}
			return lifetime.FindUAFUsesRelated(prog, seeds)
		},
		kindOK: func(kind string) bool {
			return kind == lifetime.KindDoubleFree
		},
	})
}

func nativeCallOOB(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, lifetimeQuery{
		opName: NativeCall_OOB,
		findings: func(prog *ssa.Program, seeds []ssa.Value, full bool) []*lifetime.Finding {
			if full {
				return lifetime.FindOOB(prog)
			}
			return lifetime.FindOOBRelated(prog, seeds)
		},
		kindOK: func(kind string) bool {
			return kind == lifetime.KindOOB
		},
	})
}

func nativeCallUninitializedRead(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, lifetimeQuery{
		opName: NativeCall_UninitializedRead,
		findings: func(prog *ssa.Program, seeds []ssa.Value, full bool) []*lifetime.Finding {
			if full {
				return lifetime.FindUninitializedReads(prog)
			}
			return lifetime.FindUninitializedReadsRelated(prog, seeds)
		},
		kindOK: func(kind string) bool {
			return kind == lifetime.KindUninitializedRead
		},
	})
}

func nativeCallMemLeak(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, lifetimeQuery{
		opName: NativeCall_MemLeak,
		findings: func(prog *ssa.Program, seeds []ssa.Value, full bool) []*lifetime.Finding {
			if full {
				return lifetime.FindMemLeaks(prog)
			}
			return lifetime.FindMemLeaksRelated(prog, seeds)
		},
		kindOK: func(kind string) bool {
			return kind == lifetime.KindLeak
		},
	})
}

func nativeCallNPD(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, lifetimeQuery{
		opName: "npd",
		findings: func(prog *ssa.Program, seeds []ssa.Value, full bool) []*lifetime.Finding {
			if full {
				return lifetime.FindNPDUses(prog)
			}
			return lifetime.FindNPDUsesRelated(prog, seeds)
		},
		kindOK: func(kind string) bool {
			return kind == lifetime.KindNPD
		},
	})
}

// The value queries read the same facts but return raw SSA values, so they need
// no findings, no kind filter and no lifetime graph attachment.

func nativeCallHeapAlloc(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, lifetimeQuery{
		opName: NativeCall_HeapAlloc,
		values: func(prog *ssa.Program, seeds []ssa.Value, full bool) []ssa.Value {
			if full {
				return lifetime.ListHeapAllocs(prog)
			}
			return lifetime.ListHeapAllocsRelated(prog, seeds)
		},
	})
}

func nativeCallFreeCall(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, lifetimeQuery{
		opName: NativeCall_FreeCall,
		values: func(prog *ssa.Program, seeds []ssa.Value, full bool) []ssa.Value {
			if full {
				return lifetime.ListFreeCalls(prog)
			}
			return lifetime.ListFreeCallsRelated(prog, seeds)
		},
	})
}

func nativeCallDerefSite(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, lifetimeQuery{
		opName: NativeCall_DerefSite,
		values: func(prog *ssa.Program, seeds []ssa.Value, full bool) []ssa.Value {
			if full {
				return lifetime.ListDerefSites(prog)
			}
			return lifetime.ListDerefSitesRelated(prog, seeds)
		},
	})
}

// nativeCallNullCheck is the only value query that does not need the memory
// facts: branch conditions come from the CFG alone.
func nativeCallNullCheck(vs sfvm.Values, frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (bool, sfvm.Values, error) {
	return runLifetimeNativeCall(vs, frame, params, lifetimeQuery{
		opName:        NativeCall_NullCheck,
		optionalFacts: true,
		values: func(prog *ssa.Program, seeds []ssa.Value, full bool) []ssa.Value {
			if full {
				return lifetime.FindNullChecks(prog)
			}
			return lifetime.FindNullChecksRelated(prog, seeds)
		},
	})
}

// Runner.

type lifetimeFindFn func(prog *ssa.Program, seeds []ssa.Value, fullScan bool) []*lifetime.Finding
type lifetimeValueFn func(prog *ssa.Program, seeds []ssa.Value, fullScan bool) []ssa.Value

// lifetimeQuery is one native call: exactly one of findings and values is set.
// optionalFacts skips the memory-fact coverage gate for queries that do not
// read those facts.
type lifetimeQuery struct {
	opName        string
	findings      lifetimeFindFn
	values        lifetimeValueFn
	kindOK        func(kind string) bool
	optionalFacts bool
}

func runLifetimeNativeCall(
	vs sfvm.Values,
	frame *sfvm.SFFrame,
	params *sfvm.NativeCallActualParams,
	q lifetimeQuery,
) (bool, sfvm.Values, error) {
	prog, err := fetchProgram(vs)
	if err != nil || prog == nil || prog.Program == nil {
		return false, sfvm.NewEmptyValues(), utils.Errorf("%s: no program context: %v", q.opName, err)
	}
	if !q.optionalFacts {
		if ok, reason := prog.MemoryFactsCoverage(); !ok {
			return false, sfvm.NewEmptyValues(), memoryFactsUnavailableError(q.opName, reason)
		}
	}

	targetSeeds, targetSpecified := resolveLifetimeTargetSeeds(frame, params)
	seeds := collectSSAValues(vs)
	if targetSpecified {
		seeds = targetSeeds
	}
	// A bare program receiver, or no receiver at all, means a whole-program scan.
	fullScan := !targetSpecified && (receiverIsProgramOnly(vs) || len(seeds) == 0)

	var vals []ssa.Value
	if q.values != nil {
		vals = q.values(prog.Program, seeds, fullScan)
		id2val, results := ssaValuesToSFVM(prog, vals)
		if !targetSpecified && !fullScan {
			propagateRelatedSSAAnchors(vs, func(inner ssa.Value) []ssa.Value {
				return q.values(prog.Program, []ssa.Value{inner}, false)
			}, id2val, frame, q.opName)
		}
		for _, r := range results {
			if rv, ok := r.(*Value); ok {
				attachFallbackCallPredecessor(prog, frame, q.opName, rv)
			}
		}
		return finishLifetimeSFVM(results)
	}

	// Findings carry their own graph (origin, free call, allocation), so values
	// are created here instead of through ssaValuesToSFVM.
	kindFilter := ""
	if params != nil {
		kindFilter = strings.ToLower(strings.TrimSpace(params.GetString("kind")))
	}
	id2val := make(map[int64]*Value)
	results := make([]sfvm.ValueOperator, 0, len(vals))
	for _, f := range q.findings(prog.Program, seeds, fullScan) {
		if f == nil || f.Use == nil {
			continue
		}
		if q.kindOK != nil && !q.kindOK(f.Kind) {
			continue
		}
		if kindFilter != "" && f.Kind != kindFilter {
			continue
		}
		id := f.Use.GetId()
		if _, ok := id2val[id]; ok {
			continue
		}
		val, err := prog.NewValue(f.Use)
		if err != nil || val == nil {
			continue
		}
		attachFindingGraph(prog, frame, q.opName, f, val)
		id2val[id] = val
		results = append(results, val)
	}
	if len(results) == 0 {
		return false, sfvm.NewEmptyValues(), nil
	}
	if !targetSpecified && !fullScan {
		propagateRelatedSSAAnchors(vs, func(inner ssa.Value) []ssa.Value {
			var out []ssa.Value
			for _, f := range q.findings(prog.Program, []ssa.Value{inner}, false) {
				if f != nil && f.Use != nil {
					out = append(out, f.Use)
				}
			}
			return out
		}, id2val, frame, q.opName)
	}
	return finishLifetimeSFVM(results)
}

// Value helpers.

func collectSSAValues(vs sfvm.Values) []ssa.Value {
	if vs == nil {
		return nil
	}
	var seeds []ssa.Value
	_ = vs.Recursive(func(operator sfvm.ValueOperator) error {
		v, ok := operator.(*Value)
		if !ok || v == nil {
			return nil
		}
		if iv := v.getValue(); iv != nil {
			seeds = append(seeds, iv)
		}
		return nil
	})
	return seeds
}

func receiverIsProgramOnly(vs sfvm.Values) bool {
	onlyProgram := true
	_ = vs.Recursive(func(operator sfvm.ValueOperator) error {
		switch operator.(type) {
		case *Program:
		default:
			onlyProgram = false
		}
		return nil
	})
	return onlyProgram
}

// resolveLifetimeTargetSeeds reads target=$ptr (also positional 0 / var).
// specified is true when the native call named a target, even if the symbol is empty.
func resolveLifetimeTargetSeeds(frame *sfvm.SFFrame, params *sfvm.NativeCallActualParams) (seeds []ssa.Value, specified bool) {
	if params == nil {
		return nil, false
	}
	raw := strings.TrimSpace(params.GetString(0, "target", "var"))
	if raw == "" && !params.Existed("target") && !params.Existed("var") && !params.Existed(0) {
		return nil, false
	}
	name := strings.TrimPrefix(raw, "$")
	if name == "" || frame == nil {
		return nil, true
	}
	vals, ok := frame.GetSymbolByName(name)
	if !ok || vals == nil {
		return nil, true
	}
	return collectSSAValues(vals), true
}

func forEachReceiverValue(vs sfvm.Values, fn func(op sfvm.ValueOperator, inner ssa.Value)) {
	if vs == nil || fn == nil {
		return
	}
	_ = vs.Recursive(func(operator sfvm.ValueOperator) error {
		v, ok := operator.(*Value)
		if !ok || v == nil {
			return nil
		}
		inner := v.getValue()
		if inner == nil {
			return nil
		}
		fn(operator, inner)
		return nil
	})
}

func ssaValuesToSFVM(prog *Program, vals []ssa.Value) (map[int64]*Value, []sfvm.ValueOperator) {
	id2val := make(map[int64]*Value, len(vals))
	results := make([]sfvm.ValueOperator, 0, len(vals))
	if prog == nil {
		return id2val, results
	}
	for _, iv := range vals {
		if iv == nil || iv.GetId() <= 0 {
			continue
		}
		id := iv.GetId()
		if _, ok := id2val[id]; ok {
			continue
		}
		val, err := prog.NewValue(iv)
		if err != nil || val == nil {
			continue
		}
		id2val[id] = val
		results = append(results, val)
	}
	return id2val, results
}

func finishLifetimeSFVM(results []sfvm.ValueOperator) (bool, sfvm.Values, error) {
	if len(results) == 0 {
		return false, sfvm.NewEmptyValues(), nil
	}
	return true, sfvm.NewValues(results), nil
}

func appendLifetimePredecessor(dst *Value, src sfvm.ValueOperator, frame *sfvm.SFFrame, label string) {
	if dst == nil || frame == nil || utils.IsNil(src) {
		return
	}
	if sv, ok := src.(*Value); ok && sv != nil && dst.getValue() != nil && sv.getValue() != nil {
		if dst.getValue().GetId() == sv.getValue().GetId() {
			return
		}
	}
	_ = dst.AppendPredecessor(src, frame.WithPredecessorContext(label))
}

func newSSAPredecessor(prog *Program, iv ssa.Value) *Value {
	if prog == nil || iv == nil || iv.GetId() <= 0 {
		return nil
	}
	val, err := prog.NewValue(iv)
	if err != nil || val == nil {
		return nil
	}
	return val
}

func attachFindingGraph(prog *Program, frame *sfvm.SFFrame, opName string, f *lifetime.Finding, val *Value) {
	if val == nil || f == nil {
		return
	}
	if f.Origin != nil {
		if origin := newSSAPredecessor(prog, f.Origin); origin != nil {
			appendLifetimePredecessor(val, origin, frame, opName+":origin")
		}
	}
	if f.FreeCall != nil {
		if fc := newSSAPredecessor(prog, f.FreeCall); fc != nil {
			appendLifetimePredecessor(val, fc, frame, opName+":free")
		}
	}
	if f.FreedObj > 0 && (f.Use == nil || f.Use.GetId() != f.FreedObj) && prog != nil {
		if obj, err := prog.GetValueById(f.FreedObj); err == nil && obj != nil {
			appendLifetimePredecessor(val, obj, frame, opName+":alloc")
		}
	}
}

// propagateRelatedSSAAnchors copies each receiver's anchor bits onto result
// values related to that receiver (so NewValue-based natives work in ?{} /
// func?(...) filters) and hangs the receiver as a predecessor for the
// IRify audit-process graph.
func propagateRelatedSSAAnchors(vs sfvm.Values, related func(inner ssa.Value) []ssa.Value, id2val map[int64]*Value, frame *sfvm.SFFrame, predLabel string) {
	if related == nil || len(id2val) == 0 {
		return
	}
	forEachReceiverValue(vs, func(op sfvm.ValueOperator, inner ssa.Value) {
		for _, iv := range related(inner) {
			if iv == nil {
				continue
			}
			if val, ok := id2val[iv.GetId()]; ok && val != nil {
				sfvm.MergeAnchor(op, val)
				appendLifetimePredecessor(val, op, frame, predLabel)
			}
		}
	})
}

func attachFallbackCallPredecessor(prog *Program, frame *sfvm.SFFrame, label string, val *Value) {
	if val == nil || len(val.Predecessors) > 0 {
		return
	}
	inner := val.getValue()
	if inner == nil {
		return
	}
	try := func(iv ssa.Value) bool {
		if iv == nil || iv.GetId() <= 0 || iv.GetId() == inner.GetId() {
			return false
		}
		pred := newSSAPredecessor(prog, iv)
		if pred == nil {
			return false
		}
		appendLifetimePredecessor(val, pred, frame, label)
		return len(val.Predecessors) > 0
	}
	if inner.HasValues() {
		for _, op := range inner.GetValues() {
			if call, ok := ssa.ToCall(op); ok && call != nil && try(call) {
				return
			}
		}
		for _, op := range inner.GetValues() {
			if try(op) {
				return
			}
		}
	}
	for _, u := range inner.GetUsers() {
		if u == nil {
			continue
		}
		if call, ok := ssa.ToCall(u); ok && call != nil && try(call) {
			return
		}
	}
}

func memoryFactsUnavailableError(opName, reason string) error {
	return utils.Wrapf(sfvm.CriticalError, "%s: %s", opName, reason)
}
