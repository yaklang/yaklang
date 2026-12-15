package ssaapi

import (
	"context"
	"fmt"
	"sync/atomic"

	sf "github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type objectItem struct {
	object       *Value
	key          *Value
	member       *Value
	recoverIntra func()
}

type AnalysisType string

const (
	TopDefAnalysis    AnalysisType = "top_def"
	BottomUseAnalysis AnalysisType = "bottom_use"
)

const (
	recursiveStackLimit = 5000
	dataflowValueLimit  = 100
)

var errRecursiveDepth = fmt.Errorf("recursive call is over 10000, stop it")

type AnalyzeContext struct {
	capturedFunctions map[resolvedInstKey]*ssa.Function
	indexedReads      map[resolvedInstKey][]ssa.MemberPair
	// Self
	Self           *Value
	direct         AnalysisType
	config         *OperationConfig
	untilMatch     Values
	matchedSymbols map[sf.InstructionKey]struct{}
	transfer       *callContinuation
	// recursive depth limited
	depth               int
	reachedDepthLimited bool
	interruption        DataflowInterruption
	// cross process manager
	*processAnalysisManager
	//object
	_objectStack *utils.Stack[*objectItem]

	callStack *utils.Stack[*ssa.Call]

	// Use for recursive depth limit
	recursiveCounter int64

	// savedPathEdges counts saveDataflowPath calls in this descent; SavePath
	// stops building the edge graph once it reaches maxSavedPathEdges. Bounds
	// the live DependOn/EffectOn graph for a long/heavy rule (path display is
	// best-effort; taint result unaffected).
	savedPathEdges int64

	// memberWritesCache memoizes the writer list of one object field for the
	// rest of THIS descent. memberWrites scans the whole member table of the
	// object, so a package-level struct with many fields pays that scan once per
	// distinct field instead of once per read.
	memberWritesCache map[memberWriteKey][]ssa.Value

	// widenedMembers records the member reads already widened during THIS
	// descent, and memberWidenBudget caps how many widenings one descent may
	// perform. The memo keeps a read reached by several paths to a single
	// widening; the budget bounds a chain of widenings across different reads.
	widenedMembers     map[memberWidenKey]struct{}
	memberWidenBudget  int
	activePackageField string // Avoid re-expanding the same slot at each writer.

	// Several phi nodes can share the same switch and invocation.
	switchArms map[switchSite]int

	// savedPath map[*Value]struct{}
	path []node

	// resolvedInstCache memoizes the resolved underlying instruction for each
	// (program, inst-id) touched during THIS descent (one GetTopDefs /
	// GetBottomUses AnalyzeContext lifetime). A2 in scan-perf-optimization-plan:
	// on large projects the ProgramCache instruction residency has a short TTL /
	// small cap, so the same inst-id can be evicted and re-resolved (re-running
	// AnyToBytes / rune-offset / NewLazyInstructionFromIrCode / range) many times
	// within one descent. Caching the resolved instruction here skips that repeat
	// work. The cache is scoped to the descent and dropped when the AnalyzeContext
	// is discarded, so it never leaks across rules / paths (design principle 1).
	// A descent is single-threaded, so no locking is needed.
	resolvedInstCache map[resolvedInstKey]ssa.Instruction

	// widen counts object/member widening done during THIS descent. It exists
	// only to explain a "too many values" limit hit and is nil unless the
	// opt-in tracer is enabled (YAK_SSA_DATAFLOW_TRACE), so the hot path pays
	// a single nil check in the normal case.
	widen *widenTrace
}

type workNode struct {
	program *Program
	id      int64
	frame   crossProcessEdge
	typeOf  AnalysisType
}

func (a *AnalyzeContext) exceedsWorkBudget(v *Value) bool {
	budget := a.config.workBudget
	if budget == nil || budget.Limit() <= 0 {
		return false
	}
	id := v.GetId()
	if id <= 0 {
		return budget.EnterWork()
	}
	return budget.EnterDistinctWork(workNode{v.ParentProgram, id, a.crossProcessStack.Peek(), a.direct})
}

// widenTrace records object/member widening for one descent. A descent runs on
// one goroutine; the atomics only guard against an aborted descent leaving a
// half-updated trace behind.
type widenTrace struct {
	objectsExpanded     atomic.Int64
	membersEnumerated   atomic.Int64
	maxMembersPerObject atomic.Int64
	nodeVisits          atomic.Int64
	userFanout          atomic.Int64
	calledByFanout      atomic.Int64
}

// dataflowTraceEnabled turns on the widening tracer for limit-hit diagnostics.
// Off by default: the counters are useless in a healthy run and the extra
// bookkeeping is unnecessary on a hot path.
var dataflowTraceEnabled = envFlagEnabled("YAK_SSA_DATAFLOW_TRACE")

// setDataflowTraceEnabled forces the widening tracer on/off and reports the
// previous value. Tests use it to measure fan-out for a specific shape without
// depending on a process-level environment variable.
func setDataflowTraceEnabled(enabled bool) (prev bool) {
	prev = dataflowTraceEnabled
	dataflowTraceEnabled = enabled
	return prev
}

// lastWidenTrace holds the counters of the most recently finished descent.
// Only populated while the tracer is enabled; tests read it right after a
// GetTopDefs / GetBottomUses call to measure one descent's fan-out.
var lastWidenTrace atomic.Pointer[widenTrace]

// resolvedInstKey identifies a resolved instruction by program + inst-id. The
// program pointer is stable for the lifetime of a Program; inst-id is unique
// within a program.
type resolvedInstKey struct {
	prog   *ssa.Program
	instID int64
}

type node struct {
	linked  bool
	resumed bool
	leaf    bool
	node    *Value
}

func (a *AnalyzeContext) structAllowValue(v *Value) bool {
	if a == nil || a.config == nil || a.config.structBound == nil {
		return true
	}
	if v == nil {
		return true
	}
	inst := v.getValue()
	if inst == nil {
		return true
	}
	return a.config.structBound.Allow(inst)
}

// memberWriteKey identifies one object field within a descent. keyText covers
// keys that carry no id (synthetic or still-unassigned placeholders).
type memberWriteKey struct {
	objectID int64
	keyID    int64
	keyText  string
}

// memberWidenLimit bounds how many member reads one descent may widen. A
// descent is a single top-def or bottom-use query, so this is a per-query cost
// ceiling: a large program with thousands of field reads stops widening after
// this many and keeps the ordinary resolution for the rest.
const memberWidenLimit = 256

// memberWritesCacheLimit bounds the per-descent field cache. A descent that
// touches more distinct fields than this stops growing the cache instead of
// paying an unbounded amount of memory for a diagnostic-only lookup.
const memberWritesCacheLimit = 256

// memberWidenKey identifies one member read by its underlying instruction.
// The program participates so a relocated overlay value cannot collide with a
// same-numbered instruction of another program.
type memberWidenKey struct {
	program *ssa.Program
	id      int64
}

// beginMemberWiden reports whether a member read still needs widening in this
// descent, and consumes one unit of the descent's widening budget. A read that
// was already widened is not widened again: its writers were followed once
// already, and repeating that on every path would multiply the cost without
// adding an answer.
func (a *AnalyzeContext) beginMemberWiden(v *Value) bool {
	if a == nil || v == nil {
		return false
	}
	raw := v.getValue()
	if raw == nil {
		return false
	}
	if a.memberWidenBudget == 0 && a.widenedMembers == nil {
		a.memberWidenBudget = memberWidenLimit
	}

	// The visited set of a descent is path-scoped, so the same instruction is
	// reached again through a different path with a fresh *Value wrapper. Key
	// on the underlying instruction instead of the wrapper, otherwise the read
	// is widened once per path and the cost multiplies.
	key := memberWidenKey{id: raw.GetId()}
	if prog := raw.GetProgram(); prog != nil {
		key.program = prog
	}
	if _, done := a.widenedMembers[key]; done {
		return false
	}
	if a.memberWidenBudget <= 0 {
		a.interrupted(DataflowFanoutLimit)
		return false
	}
	if a.widenedMembers == nil {
		a.widenedMembers = make(map[memberWidenKey]struct{}, 8)
	}
	a.widenedMembers[key] = struct{}{}
	a.memberWidenBudget--
	return true
}

// memberWrites returns the writers of object.key, newest first, memoized for
// the rest of this descent. It is the single place that reads the member table
// on behalf of top-def member resolution.
func (a *AnalyzeContext) memberWrites(object, key ssa.Value) []ssa.Value {
	if a == nil || utils.IsNil(object) || utils.IsNil(key) {
		return nil
	}
	cacheKey := memberWriteKey{
		objectID: object.GetId(),
		keyID:    key.GetId(),
		keyText:  ssa.GetKeyString(key),
	}
	if cached, ok := a.memberWritesCache[cacheKey]; ok {
		return cached
	}
	members := ssa.GetMembersByKey(object, key)
	if a.memberWritesCache == nil {
		a.memberWritesCache = make(map[memberWriteKey][]ssa.Value, 8)
	}
	if len(a.memberWritesCache) < memberWritesCacheLimit {
		a.memberWritesCache[cacheKey] = members
	}
	return members
}

func NewAnalyzeContext(opt ...OperationOption) *AnalyzeContext {
	actx := &AnalyzeContext{
		processAnalysisManager: newAnalysisManager(),
		_objectStack:           utils.NewStack[*objectItem](),
		config:                 NewOperations(opt...),
		depth:                  -1,
		callStack:              utils.NewStack[*ssa.Call](),
	}
	if dataflowTraceEnabled {
		actx.widen = &widenTrace{}
	}
	return actx
}

// traceObjectExpansion records one object member enumeration for the opt-in
// limit-hit tracer. It is a no-op in a normal run.
func (a *AnalyzeContext) traceObjectExpansion(members int) {
	if a == nil || a.widen == nil {
		return
	}
	a.widen.objectsExpanded.Add(1)
	a.widen.membersEnumerated.Add(int64(members))
	for {
		max := a.widen.maxMembersPerObject.Load()
		if int64(members) <= max || a.widen.maxMembersPerObject.CompareAndSwap(max, int64(members)) {
			break
		}
	}
}

// traceNodeVisit counts one entry into the recursive descent.
func (a *AnalyzeContext) traceNodeVisit() {
	if a == nil || a.widen == nil {
		return
	}
	a.widen.nodeVisits.Add(1)
}

// traceUserFanout counts values reached by following users (bottom-use) and
// traceCalledByFanout counts values reached by following callers
// (top-def ignore-call-stack fallback).
func (a *AnalyzeContext) traceUserFanout(n int) {
	if a == nil || a.widen == nil || n <= 0 {
		return
	}
	a.widen.userFanout.Add(int64(n))
}

func (a *AnalyzeContext) traceCalledByFanout(n int) {
	if a == nil || a.widen == nil || n <= 0 {
		return
	}
	a.widen.calledByFanout.Add(int64(n))
}

// widenReport renders the widening counters for a limit-hit diagnostic. It
// returns "" when the tracer is off.
func (a *AnalyzeContext) widenReport() string {
	if a == nil || a.widen == nil {
		return ""
	}
	return fmt.Sprintf("objectsExpanded=%d membersEnumerated=%d maxMembersPerObject=%d "+
		"nodeVisits=%d userFanout=%d calledByFanout=%d",
		a.widen.objectsExpanded.Load(), a.widen.membersEnumerated.Load(),
		a.widen.maxMembersPerObject.Load(),
		a.widen.nodeVisits.Load(), a.widen.userFanout.Load(), a.widen.calledByFanout.Load())
}

// getResolvedValue returns the resolved ssa.Value for (inst, id), memoizing the
// fully-resolved value for the rest of this descent. It is the A2 dedup point:
// on large projects the ProgramCache instruction residency has a short TTL /
// small cap, so the same inst-id can be evicted and re-resolved (re-running
// AnyToBytes / rune-offset / NewLazyInstructionFromIrCode / range) many times
// within one descent. Caching the resolved value here skips that repeat work.
//
// The cache is scoped to the descent (AnalyzeContext lifetime) and dropped when
// the descent ends, so it never leaks across rules / paths (design principle 1).
// A descent is single-threaded, so no locking is needed.
func (a *AnalyzeContext) getResolvedValue(inst ssa.Instruction, id int64) (ssa.Value, bool) {
	if a == nil || inst == nil || id <= 0 {
		return nil, false
	}
	prog := inst.GetProgram()
	if prog == nil {
		return nil, false
	}
	if a.resolvedInstCache == nil {
		a.resolvedInstCache = make(map[resolvedInstKey]ssa.Instruction)
	}
	key := resolvedInstKey{prog: prog, instID: id}
	if cached, ok := a.resolvedInstCache[key]; ok {
		if v, ok := ssa.ToValue(cached); ok {
			return v, true
		}
		return nil, false
	}
	v, ok := inst.GetValueById(id)
	if !ok || v == nil {
		return nil, false
	}
	a.resolvedInstCache[key] = v
	return v, true
}

// boundCallable resolves a callback formal using the call site that supplied
// it. Its parameter index belongs to the containing function, not the call
// through the callback.
func (a *AnalyzeContext) boundCallable(callee ssa.Value, caller *ssa.Call) ssa.Value {
	if member, ok := ssa.ToParameterMember(callee); ok {
		if actual, ok := member.GetActualCallParam(caller); ok {
			return actual
		}
		return nil
	}
	if parameter, ok := ssa.ToParameter(callee); ok {
		if parameter.IsFreeValue {
			if owner := parameter.GetFunc(); owner != nil && owner.GetId() == caller.Method {
				value, _ := a.getResolvedValue(caller, caller.Binding[parameter.GetName()])
				return value
			}
			return nil
		}
		index := parameter.FormalParameterIndex
		if index >= 0 && index < len(caller.Args) {
			id := caller.Args[index]
			if target := caller.Binding[ssa.CallableArgumentBinding(index)]; target > 0 {
				if owner := parameter.GetFunc(); owner != nil && owner.GetId() == caller.Method {
					id = target
				}
			}
			value, _ := a.getResolvedValue(caller, id)
			return value
		}
	}
	return nil
}

// A search starting inside a callback's caller has no incoming call stack.
// Refine the callee only when all visible uses are direct calls with the
// same function argument. The boolean says whether uses supersede the
// declaration's default. A nil target then means we must trace all arguments.
func (a *AnalyzeContext) uniqueCallableArgument(parameter *ssa.Parameter) (*ssa.Function, bool) {
	owner := parameter.GetFunc()
	if owner == nil || !a.config.AllowIgnoreCallStack {
		return nil, false
	}
	users, complete := owner.UsersWithinLimit(dataflowValueLimit)
	if !complete {
		return nil, true
	}
	if len(users) == 0 {
		return nil, false
	}
	var target *ssa.Function
	for _, user := range users {
		call, ok := ssa.ToCall(user)
		if !ok || call.Method != owner.GetId() {
			return nil, true
		}
		fn := a.knownCallable(a.boundCallable(parameter, call))
		if fn == nil || (target != nil && target.GetId() != fn.GetId()) {
			return nil, true
		}
		target = fn
	}
	return target, true
}

// resolveCallable selects the live binding of a callback before considering
// a captured function's initial reference. For indirect self-recursion, trace
// the arguments instead of entering the same body again.
func (a *AnalyzeContext) resolveCallable(call *ssa.Call, value ssa.Value) *ssa.Function {
	if direct, ok := ssa.ToFunction(value); ok {
		return direct
	}
	parameter, formal := ssa.ToParameter(value)
	if !formal {
		if ref, ok := ssa.ToFunction(value.GetReference()); ok {
			return ref
		}
	}
	indirect := func(target *ssa.Function) *ssa.Function {
		if target != nil {
			if owner := call.GetFunc(); owner != nil && target.GetId() == owner.GetId() {
				return nil
			}
		}
		return target
	}
	if frame := a.getLastCauseCall(TopDefAnalysis); frame != nil {
		if caller, ok := ssa.ToCall(frame.getValue()); ok {
			if actual := a.boundCallable(value, caller); !utils.IsNil(actual) {
				// A callback may pass through several formals. Only follow
				// frames whose callee declares this parameter, never an unrelated
				// call which happens to have an argument in the same position.
				// Walk a copy of the linked stack once. Repeated indexed
				// lookups would rescan the prefix for every forwarding frame.
				frames := *a.causeStack
				frames.Pop()
				for !frames.IsEmpty() {
					p, ok := ssa.ToParameter(actual)
					if !ok || p.IsFreeValue || p.GetFunc() == nil {
						break
					}
					frame := frames.Pop()
					if frame == nil {
						break
					}
					outer, ok := ssa.ToCall(frame.getValue())
					if !ok || outer.Method != p.GetFunc().GetId() {
						break
					}
					next := a.boundCallable(p, outer)
					if utils.IsNil(next) {
						break
					}
					actual = next
				}
				return indirect(a.knownCallable(actual))
			}
		}
	} else if formal {
		if fn, bound := a.uniqueCallableArgument(parameter); bound {
			return indirect(fn)
		}
	}
	if !formal {
		return indirect(a.knownCallable(value))
	}
	if ref, ok := ssa.ToFunction(value.GetReference()); ok {
		return indirect(ref)
	}
	if parameter.IsFreeValue {
		return indirect(a.lexicalFunction(parameter))
	}
	return nil
}

// Resolving a captured callback adds a path through the callee body.
// Preserve the call-site use of its argument as well, but only after
// reaching the corresponding formal from a return. Linking all arguments
// of an indirect call would reintroduce paths through ignored arguments.
func (a *AnalyzeContext) saveCapturedArgument(called *Value, call *ssa.Call, arg *Value) {
	if a.savedPathEdges >= maxSavedPathEdges {
		return
	}
	method, ok := a.getResolvedValue(call, call.Method)
	if !ok {
		return
	}
	param, ok := ssa.ToParameter(method)
	if !ok || !param.IsFreeValue {
		return
	}
	saveDataflowPath(TopDefAnalysis, called, arg)
	a.savedPathEdges++
}

func (a *AnalyzeContext) pushCall(call *ssa.Call) {
	a.callStack.Push(call)
}
func (a *AnalyzeContext) popCall() *ssa.Call {
	return a.callStack.Pop()
}
func (a *AnalyzeContext) peekCall(index int) *ssa.Call {
	return a.callStack.PeekN(index)
}

func saveDataflowPath(direct AnalysisType, from, to *Value) {
	switch direct {
	case TopDefAnalysis:
		// from(user) -> to(def)
		from.AppendDependOn(to)
	case BottomUseAnalysis:
		// from(def) -> to(user)
		from.AppendEffectOn(to)
	}
}

// maxSavedPathEdges caps the TOTAL dataflow-path edges one AnalyzeContext
// (one getTopDefs/getBottomUses descent) will record via saveDataflowPath. The
// per-Value cap (maxDataflowEdgesPerValue) bounds a single hub; this caps the
// whole descent so a rule that explores millions of nodes can't accumulate an
// unbounded edge graph (the #1 live allocator on javacms-core, retained for
// the whole rule). Path display is best-effort; the taint result is unaffected.
const maxSavedPathEdges = 200000

func (a *AnalyzeContext) SavePath(result Values) {
	last := len(a.path) - 1
	if last < 1 || !a.path[last].leaf || a.savedPathEdges >= maxSavedPathEdges {
		return
	}
	for _, v := range result {
		if !ValueCompare(a.path[last].node, v) {
			continue
		}
		// Live frames form one path. Once its prefix has been linked by
		// another leaf, walking it again can only add duplicate edges. In
		// particular, walking a long chain must not require repeated PeekN
		// scans or silently discard it at an arbitrary depth.
		for i := last; i > 0 && a.savedPathEdges < maxSavedPathEdges; i-- {
			child, parent := &a.path[i], &a.path[i-1]
			if child.linked || parent.resumed {
				break
			}
			saveDataflowPath(a.direct, parent.node, child.node)
			child.linked = true
			a.savedPathEdges++
		}
		return
	}
}

// check determines whether to switch the analysis stack based on cross-process and intra-process analysis.
// It ensures that the SSA API analysis maintains correct paths and avoids excessive recursion.
// Returns:
//   - needExit: A boolean indicating whether the analysis should exit early.
//   - recoverStack: A function to restore the state of the analysis stack if needed.
func (a *AnalyzeContext) check(v *Value) (needExit bool, recoverStack func()) {
	if v.IsCall() && a.unresolvedFieldRead(v) {
		a.interrupted(DataflowUnresolvedProjection)
	}
	defer func() {
		a.needRollBack = false
	}()
	// 跨过程分析
	exit, recoverCrossProcess := a.tryCrossProcess(v)
	if exit {
		return true, recoverCrossProcess
	}
	// 过程内分析
	n := len(a.path)
	if n > 0 {
		a.path[n-1].leaf = false
	}
	a.path = append(a.path, node{leaf: true, node: v})

	needVisited, recoverIntraProcess := a.valueShould(v)
	recoverStack = func() {
		recoverCrossProcess()
		recoverIntraProcess()
		a.path[n] = node{}
		a.path = a.path[:n]
	}
	if !needVisited {
		return true, recoverStack
	}

	needExit = true
	// depth limited check
	if a.reachedDepthLimited {
		// log.Warnf("reached depth limit,stop it")
		return
	}
	a.enterRecursive()
	// Per-rule total-work budget: bounds cumulative node visits across ALL
	// sources in one dataflow analysis (shared via OperationConfig.workBudget,
	// threaded from sfvm.Config by DataFlowWithSFConfig). Unlike
	// recursiveCounter (per-source, checked next), this is the cross-source
	// bound that prevents N-sources × 5000 node visits on heavy rules. When
	// exceeded it also cancels the rule ctx (budget.cancel) so execRule / other
	// native loops bail via their existing ctx.Done() checks.
	if a.exceedsWorkBudget(v) {
		a.interrupted(DataflowWorkLimit)
		a.reachedDepthLimited = true
		return
	}
	// 1w recursive call check
	// if !utils.InGithubActions() {
	if a.IsRecursiveLimit() {
		log.Warnf("recursive visit limit reached (%d), stop descent", recursiveStackLimit)
		a.interrupted(DataflowVisitLimit)
		a.reachedDepthLimited = true
		return
	}
	// }
	if a.depth > 0 && a.config.MaxDepth > 0 && a.depth > a.config.MaxDepth {
		log.Warnf("reached depth limit,stop it")
		a.interrupted(DataflowDepthLimit)
		a.reachedDepthLimited = true
		return
	}
	if a.depth < 0 && a.config.MinDepth < 0 && a.depth < a.config.MinDepth {
		log.Warnf("reached depth limit,stop it")
		a.interrupted(DataflowDepthLimit)
		a.reachedDepthLimited = true
		return
	}

	ctx := a.getContext()
	select {
	case <-ctx.Done():
		a.interrupted(DataflowCancelled)
		return true, recoverStack
	default:
	}

	needExit = false
	return
}

func (a *AnalyzeContext) getContext() context.Context {
	if a.config != nil && a.config.ctx != nil {
		return a.config.ctx
	}
	return context.Background()
}

// needCrossProcess If the SSA-ID of the function from-value ·and to-value is different,
// it is considered to cross the function boundary,
// which means it is trying to cross process.
func (a *AnalyzeContext) needCrossProcess(from *Value, to *Value) bool {
	_, crosses := processTransition(from, to)
	return crosses
}

func (a *AnalyzeContext) hook(i *Value) error {
	if i.IsLazy() {
		return nil
	}
	if len(a.config.HookEveryNode) > 0 {
		for _, hook := range a.config.HookEveryNode {
			if err := hook(i); err != nil {
				if err.Error() != "abort" {
					log.Errorf("hook-every-node error: %v", err)
				}
				return err
			}
		}
	}
	return nil
}

func (a *AnalyzeContext) isUntilNode(v *Value) bool {
	if a.config.UntilNode != nil {
		if a.config.UntilNode(v) {
			if v.IsCall() && a.excludedByGuard(v.getValue()) {
				return false
			}
			if a.config.symbolTargets != nil {
				if key, ok := sf.InstructionKeyOf(v); ok {
					if _, target := a.config.symbolTargets[key]; target {
						if _, found := a.matchedSymbols[key]; found {
							return true
						}
						if a.matchedSymbols == nil {
							a.matchedSymbols = make(map[sf.InstructionKey]struct{})
						}
						a.matchedSymbols[key] = struct{}{}
					}
				}
			}
			a.untilMatch = append(a.untilMatch, v)
			return true
		} else {
			return false
		}
	}
	return false
}

func (a *AnalyzeContext) HasUntilNode() bool {
	return a.config.UntilNode != nil
}

// ========================================== Recursive Depth Limit ==========================================

func (a *AnalyzeContext) IsRecursiveLimit() bool {
	return atomic.LoadInt64(&a.recursiveCounter) >= recursiveStackLimit
}

func (a *AnalyzeContext) enterRecursive() {
	atomic.AddInt64(&a.recursiveCounter, 1)

}

// ========================================== OBJECT STACK ==========================================

func (g *AnalyzeContext) pushObject(obj, key, member *Value) error {
	if utils.IsNil(obj) || utils.IsNil(key) || utils.IsNil(member) {
		return utils.Errorf("objectStack cannot push nil value")
	}
	if !obj.IsObject() {
		return utils.Errorf("BUG: (objectStack is not clean!) ObjectStack cannot recv")
	}
	shouldVisited, recoverIntra := g.theObjectShouldBeVisited(obj, key, member)
	if !shouldVisited {
		return utils.Errorf("This make object(%d) key(%d) member(%d) valueVisited, skip", obj.GetId(), key.GetId(), member.GetId())
	}
	g._objectStack.Push(&objectItem{
		object:       obj,
		key:          key,
		member:       member,
		recoverIntra: recoverIntra,
	})
	return nil
}

func (g *AnalyzeContext) popObject() (*Value, *Value, *Value) {
	if g._objectStack.Len() <= 0 {
		return nil, nil, nil
	}
	item := g._objectStack.Pop()
	item.recoverIntra()
	return item.object, item.key, item.member
}

func (g *AnalyzeContext) getCurrentObject() (*Value, *Value, *Value) {
	if g._objectStack.Len() <= 0 {
		return nil, nil, nil
	}
	item := g._objectStack.Peek()
	return item.object, item.key, item.member
}
func (g *AnalyzeContext) foreachObjectStack(f func(*Value, *Value, *Value) bool) {
	for i := 0; i < g._objectStack.Len(); i++ {
		item := g._objectStack.PeekN(i)
		if !f(item.object, item.key, item.member) {
			return
		}
	}
}
func (g *AnalyzeContext) CurrentObjectStack() *objectItem {
	return g._objectStack.Peek()
}

func (a *AnalyzeContext) theObjectShouldBeVisited(object, key, member *Value) (bool, func()) {
	return a.objectShould(object, key, member)
}

func (g *AnalyzeContext) AllowIgnoreCallStack() bool {
	if g == nil || g.config == nil {
		return false
	}
	return g.config.AllowIgnoreCallStack
}

// A lookup can consume a pending field when it resolves it against an
// earlier object. An unresolved lookup must still release its own frame
// before a sibling input is visited. Never pop an enclosing lookup.
func (a *AnalyzeContext) finishMemberRead(frame *objectItem) {
	if frame != nil && a.CurrentObjectStack() == frame {
		a.popObject()
	}
}

// The general walk cuts repeated recursive edges. Report unresolved
// inputs before that boundary, even on a visited edge. A forward search
// following a return already has the result and does not read inputs.
func (a *AnalyzeContext) unresolvedFieldRead(v *Value) bool {
	if a.direct == BottomUseAnalysis {
		prev := a.peekNode()
		if prev == nil || prev.IsReturn() || ValueCompare(v, a.Self) {
			return false
		}
	}
	call, ok := ssa.ToCall(v.getValue())
	if !ok || !(call.HasDeferredMembers() || a.recursiveFieldCall(call)) {
		return false
	}
	if a.config != nil {
		if id, ok := sf.InstructionKeyOf(v); ok {
			if _, target := a.config.symbolTargets[id]; target {
				return false
			}
		}
	}
	return true
}
