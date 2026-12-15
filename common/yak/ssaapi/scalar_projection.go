package ssaapi

import (
	sf "github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A scalar expression with one literal and one operand transfers
// exactly that operand's dependencies. Keep the full walk if any part
// of the expression can itself satisfy the query.
func (a *AnalyzeContext) literalOperand(expr *Value) *Value {
	if !a.scalarSearch(expr) {
		return nil
	}
	op, ok := ssa.ToBinOp(expr.getValue())
	if !ok {
		return nil
	}
	lhs, l := a.getResolvedValue(op, op.X)
	rhs, r := a.getResolvedValue(op, op.Y)
	if !l || !r || lhs == nil || rhs == nil {
		return nil
	}
	if !ssa.IsConstInst(rhs) {
		lhs, rhs = rhs, lhs
	}
	if !a.unmatchedLiteral(expr.NewValue(rhs)) {
		return nil
	}
	return expr.NewValue(lhs)
}

// Represent the internal edges of a proven transfer without opening a
// DFS frame for each. The enclosing query still pays the distinct-work
// cost for each instruction. Retain all path edges for callers and do
// not add an artificial direct edge between the endpoints on unwind.
func (a *AnalyzeContext) linkTransfer(next *Value, via ...*Value) bool {
	if a.transfer != nil || len(a.path) == 0 {
		return false
	}
	for _, v := range via {
		key, ok := sf.InstructionKeyOf(v)
		if !ok {
			return false
		}
		if _, wanted := a.config.symbolTargets[key]; wanted {
			return false
		}
	}
	frame := &a.path[len(a.path)-1]
	prev := frame.node
	// The continuation resumes below this frame. Materialize its prefix
	// while it is still a leaf, before linking the projected operands.
	a.SavePath(Values{prev})
	for _, v := range via {
		if a.exceedsWorkBudget(v) {
			a.interrupted(DataflowWorkLimit)
			a.reachedDepthLimited = true
			return false
		}
		if a.savedPathEdges < maxSavedPathEdges {
			saveDataflowPath(a.direct, prev, v)
			a.savedPathEdges++
		}
		prev = v
	}
	if a.savedPathEdges < maxSavedPathEdges {
		saveDataflowPath(a.direct, prev, next)
		a.savedPathEdges++
	}
	frame.resumed = true
	return true
}

func (a *AnalyzeContext) literalProjection(site *Value, call *ssa.Call, fn *ssa.Function, expr *Value) *Value {
	if !expr.IsBinOp() || a.transfer != nil || call.IsEllipsis || len(call.ArgMember) != 0 || len(fn.ParameterMembers) != 0 || len(fn.SideEffects) != 0 || fn.VariadicParameterIndex() >= 0 {
		return nil
	}
	formal := a.literalOperand(expr)
	if formal == nil || !a.scalarSearch(formal) {
		return nil
	}
	p, ok := ssa.ToParameter(formal.getValue())
	if !ok || p.IsFreeValue || p.GetDefault() != nil || p.GetFunc() != fn {
		return nil
	}
	i := p.FormalParameterIndex
	if i < 0 || i >= len(call.Args) || i >= len(fn.Params) || fn.Params[i] != p.GetId() {
		return nil
	}
	frame := a.crossProcessStack.Peek()
	if frame.fromID != call.GetId() || frame.toID != fn.GetId() {
		return nil
	}
	raw, ok := a.getResolvedValue(call, call.Args[i])
	if !ok || raw == nil || raw.GetFunc() != call.GetFunc() {
		return nil
	}
	actual := site.NewValue(raw)
	if !a.scalarSearch(actual) || !a.needCrossProcess(formal, actual) || !a.linkTransfer(actual, expr, formal) {
		return nil
	}
	if call.Method != fn.GetId() {
		a.saveCapturedArgument(site, call, actual)
	}
	a.setRollBack()
	return actual
}

func (a *AnalyzeContext) literalConsumer(v, expr *Value) *Value {
	operand := a.literalOperand(expr)
	if expr.getValue().GetFunc() != v.getValue().GetFunc() || operand == nil || operand.GetId() != v.GetId() || operand.getValue().GetProgram() != v.getValue().GetProgram() {
		return nil
	}
	next := a.loneScalarUser(expr)
	if next == nil || !next.IsCall() || next.getValue().GetFunc() != v.getValue().GetFunc() || !a.linkTransfer(next, expr) {
		return nil
	}
	return next
}
