package ssaapi

import (
	sf "github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"slices"
)

// Walk a deterministic run of SSA joins in the current stack frame. The
// caller still visits every instruction, charges node/work budgets, checks
// cancellation and runs hooks. Explicit rule depths always count each step.
func (a *AnalyzeContext) linearPhi(v *Value) *ssa.Phi {
	if !v.IsPhi() || !a.HasUntilNode() || a.config.explicitDepth || a.config.memoryAlias || a.CurrentObjectStack() != nil {
		return nil
	}
	p, ok := ssa.ToPhi(v.getValue())
	if !ok || p.SelectBranch <= 0 || len(p.Edge) != 2 || p.IsMember() || p.IsObject() || p.Masked() {
		return nil
	}
	return p
}

func (a *AnalyzeContext) linearPhiDef(v *Value, opt ...OperationOption) *Value {
	p := a.linearPhi(v)
	if p == nil {
		return nil
	}
	if selected := a.selectedPhiInput(p); selected != nil && selected.GetId() != p.GetId() {
		return v.NewValue(selected)
	}
	// Short-circuit lowering can use the left operand both as a
	// condition and as a result edge. Follow that operand once, after
	// visiting the other branch. Unrelated conditions retain full DFS.
	if a.config.symbolTargets != nil && a.transfer == nil {
		conds := p.GetControlFlowConditions()
		if len(conds) == 1 && conds[0] != nil {
			for i, id := range p.Edge {
				if id != conds[0].GetId() || id == p.GetId() {
					continue
				}
				next, ok := a.getResolvedValue(p, id)
				if !ok {
					break
				}
				if _, ok := ssa.ToPhi(next); !ok {
					break
				}
				other, ok := a.getResolvedValue(p, p.Edge[1-i])
				if !ok {
					break
				}
				v.NewValue(other).getTopDefs(a, opt...)
				if a.reachedDepthLimited || a.foundAllSymbols() {
					return nil
				}
				return v.NewValue(next)
			}
		}
	}
	return nil
}
func (a *AnalyzeContext) linearPhiUse(v *Value, opt ...OperationOption) *Value {
	if a.linearPhi(v) == nil {
		return nil
	}
	users := v.GetUsers()
	if len(users) == 2 && a.config.symbolTargets != nil && a.transfer == nil {
		branch, next := users[0], users[1]
		if next.IsIf() {
			branch, next = next, branch
		}
		if branch.IsIf() && next.IsPhi() && !a.skipPhiUse(v, next) {
			if p := a.linearPhi(next); p != nil && p.SelectBranch == branch.GetId() {
				branch.getBottomUses(a, opt...)
				return next
			}
		}
	}
	if len(users) != 1 || !users[0].IsPhi() || a.skipPhiUse(v, users[0]) {
		return nil
	}
	return users[0]
}

// Unresolved methods may be represented by parameter members even
// when every use simply calls the method on the sole argument. No
// member actual is carried by the caller in this case.
func (a *AnalyzeContext) scalarMethodReads(fn *ssa.Function, site *ssa.Call) bool {
	if len(site.ArgMember) != 0 && len(site.ArgMember) != len(fn.ParameterMembers) {
		return false
	}
	for _, id := range site.ArgMember {
		val, ok := a.getResolvedValue(site, id)
		if !ok {
			return false
		}
		if _, ok := ssa.ToUndefined(val); !ok {
			return false
		}
	}
	for _, id := range fn.ParameterMembers {
		raw, ok := a.getResolvedValue(fn, id)
		if !ok {
			return false
		}
		member, ok := ssa.ToParameterMember(raw)
		if !ok || member.MemberCallKind != ssa.ParameterMemberCall || member.MemberCallObjectIndex != 0 {
			return false
		}
		users := member.GetUsers()
		if len(users) == 0 {
			return false
		}
		for _, user := range users {
			call, ok := ssa.ToCall(user)
			if !ok || call.Method != id || len(call.Args) > 1 || len(call.Args) == 1 && call.Args[0] != fn.Params[0] {
				return false
			}
		}
	}
	return true
}

// A single-argument, single-result call has one scalar continuation in its
// caller. Explore the whole callee normally (including branches and filters)
// before visiting the continuation once. A constant return that does not
// depend on the argument never reaches the continuation.
type callContinuation struct {
	site, formal, callee int64
	methodReceiver       bool
	exits                Values
}

func (a *AnalyzeContext) linearCall(v *Value, opt ...OperationOption) (next *Value, result Values, handled bool) {
	if a.config.symbolTargets == nil || a.transfer != nil || a.config.explicitDepth || len(a.config.HookEveryNode) > 0 || a.config.memoryAlias || a.config.structBound != nil || (a.direct == TopDefAnalysis && a.CurrentObjectStack() != nil) || !v.IsCall() || v.IsMember() || v.IsObject() && !a.onlyMethodBindings(v) {
		return
	}
	call, ok := ssa.ToCall(v.getValue())
	if !ok || len(call.Args) != 1 || len(call.Binding) != 0 {
		return
	}
	method, ok := a.getResolvedValue(call, call.Method)
	if !ok {
		return
	}
	fn, ok := ssa.ToFunction(method)
	if !ok || fn.IsExtern() || len(fn.Params) != 1 || len(fn.Return) == 0 || !a.scalarMethodReads(fn, call) || len(fn.FreeValues) != 0 || len(fn.SideEffects) != 0 || len(fn.GetPointer()) > 0 {
		return
	}
	if owner := call.GetFunc(); owner == nil || owner.GetId() == fn.GetId() {
		return
	}
	for _, id := range fn.Return {
		r, ok := a.getResolvedValue(fn, id)
		if !ok {
			return
		}
		ret, ok := ssa.ToReturn(r)
		if !ok || len(ret.Results) != 1 {
			return
		}
		// The scalar continuation has no place to keep a returned
		// record's field, even before any caller has attached a read.
		if a.direct == BottomUseAnalysis {
			value, known := a.getResolvedValue(ret, ret.Results[0])
			if !known || value.IsObject() {
				return
			}
		}
	}
	formal, ok := a.getResolvedValue(fn, fn.Params[0])
	if !ok {
		return
	}
	p, ok := ssa.ToParameter(formal)
	if !ok || p.IsFreeValue || p.FormalParameterIndex != 0 || p.GetDefault() != nil {
		return
	}
	arg, ok := a.getResolvedValue(call, call.Args[0])
	if !ok || arg.GetFunc() == nil || arg.GetFunc().GetId() != call.GetFunc().GetId() {
		return
	}
	var entry *Value
	if a.direct == TopDefAnalysis {
		if _, isCall := ssa.ToCall(arg); !isCall {
			return
		}
		next = v.NewValue(arg)
		entry = v.NewValue(fn)
		entry.SetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY, v)
	} else {
		prev := a.getLastRecursiveNode()
		if prev == nil || prev.GetId() != arg.GetId() || ValueCompare(v, a.Self) {
			return
		}
		users := v.GetUsers()
		if len(users) != 1 || !users[0].IsCall() {
			return
		}
		next = users[0]
		entry = v.NewValue(formal)
	}
	step := &callContinuation{site: call.GetId(), formal: p.GetId(), callee: fn.GetId()}
	if len(fn.ParameterMembers) > 0 && len(call.ArgMember) == 0 {
		if actual := v.NewValue(arg); actual.IsObject() && !a.onlyMethodBindings(actual) {
			return nil, nil, false
		}
		step.methodReceiver = true
	}
	a.transfer = step
	defer func() { a.transfer = nil }()
	if a.direct == TopDefAnalysis {
		result = entry.getTopDefs(a, opt...)
	} else {
		a.pushCall(call)
		defer a.popCall()
		result = entry.getBottomUses(a, opt...)
	}
	if len(step.exits) == 0 || a.reachedDepthLimited {
		return nil, result, true
	}
	// A continuation moves from a real formal or return, not directly
	// from the call to the caller's next instruction. Each exit already
	// saved its path to this call, so do not create a shortcut on unwind.
	for _, exit := range step.exits {
		if a.savedPathEdges >= maxSavedPathEdges {
			break
		}
		saveDataflowPath(a.direct, exit, next)
		a.savedPathEdges++
	}
	a.path[len(a.path)-1].resumed = true
	return next, result, true
}

// Only for a pure intersection with a known nonempty set. Once every
// program-qualified target has been observed, further descent cannot add
// to that set. Path predicates and hooks still traverse all branches.
func (a *AnalyzeContext) foundAllSymbols() bool {
	return len(a.matchedSymbols) > 0 && len(a.matchedSymbols) == len(a.config.symbolTargets)
}

type scalarInvocation struct{ block, method int64 }

// Two void calls in the same use list with identical scalar inputs enter
// exactly the same formal, with no result or member binding to return to.
// A materialized side effect is a separate user of its input. A call site
// that is itself a target must always be visited.
func (v *Value) repeatedVoidCall(site *Value, a *AnalyzeContext, seen *map[scalarInvocation]struct{}) bool {
	if a.config.symbolTargets == nil || a.config.explicitDepth || a.config.memoryAlias || a.config.structBound != nil ||
		a.CurrentObjectStack() != nil || !site.IsCall() || v.IsObject() || v.IsMember() {
		return false
	}
	switch v.GetTypeKind() {
	case ssa.NumberTypeKind, ssa.StringTypeKind, ssa.BooleanTypeKind:
	default:
		return false
	}
	call, ok := ssa.ToCall(site.getValue())
	if !ok || len(call.Args) != 1 || call.Args[0] != v.GetId() || len(call.Binding) > 0 || len(call.ArgMember) > 0 || call.GetBlock() == nil {
		return false
	}
	key, ok := sf.InstructionKeyOf(site)
	if !ok {
		return false
	}
	if _, target := a.config.symbolTargets[key]; target {
		return false
	}
	raw, ok := a.getResolvedValue(call, call.Method)
	if !ok {
		return false
	}
	fn, ok := ssa.ToFunction(raw)
	if !ok || fn.IsExtern() || len(fn.Return) != 0 || len(fn.Params) != 1 || len(fn.ParameterMembers) > 0 || len(fn.FreeValues) > 0 || len(fn.SideEffects) > 0 || len(fn.GetPointer()) > 0 {
		return false
	}
	for _, u := range call.GetUsers() {
		effect, ok := ssa.ToSideEffect(u)
		if !ok || effect.CallSite != call.GetId() || effect.Value == call.GetId() {
			return false
		}
	}
	k := scalarInvocation{call.GetBlock().GetId(), fn.GetId()}
	if *seen == nil {
		*seen = make(map[scalarInvocation]struct{})
	}
	if _, duplicate := (*seen)[k]; duplicate {
		return true
	}
	(*seen)[k] = struct{}{}
	return false
}

// A placeholder for an unresolved method does not make its receiver a
// record. Only allow placeholders read as argument members of the sole
// continuation, never data fields or stored callbacks.
func (a *AnalyzeContext) onlyMethodBindings(v *Value) bool {
	pairs := ssa.GetMemberPairs(v.getValue())
	if len(pairs) == 0 {
		return false
	}
	var continuation *ssa.Call
	for _, pair := range pairs {
		field, ok := ssa.ToUndefined(pair.Member)
		if !ok {
			return false
		}
		uses := field.GetUsers()
		if len(uses) != 1 {
			return false
		}
		call, ok := ssa.ToCall(uses[0])
		if !ok || len(call.Args) != 1 || call.Args[0] != v.GetId() || !slices.Contains(call.ArgMember, field.GetId()) {
			return false
		}
		if continuation != nil && call.GetId() != continuation.GetId() {
			return false
		}
		continuation = call
	}
	// Both a field and a deferred method can be represented by an
	// undefined argument member. Only a method-only consumer can resume
	// at its whole argument without losing the selected field.
	callee, ok := a.getResolvedValue(continuation, continuation.Method)
	if !ok {
		return false
	}
	fn, ok := ssa.ToFunction(callee)
	return ok && !fn.IsExtern() && len(fn.Params) == 1 && a.scalarMethodReads(fn, continuation)

}

// A method-only parameter may have been linked before its signature
// was built. With no field actual at the call, its synthetic member
// lookup resumes at the same scalar as an ordinary formal use.
func (t *callContinuation) resumesAt(a *AnalyzeContext, site, formal int64) bool {
	if t == nil || t.site != site || t.formal != formal {
		return false
	}
	item := a.CurrentObjectStack()
	return item == nil || t.methodReceiver && item.object.GetId() == formal
}
