package ssaapi

import (
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A region is local to one invocation and starts at an expression or join.
// Adjacent branches may select different arms of the same join. In a
// reverse search the selected definition is part of its identity. In a
// forward search it is the incoming value that affects the next branch.
type scalarState struct{ id, arm int64 }

func (a *AnalyzeContext) scalarKey(v, prev *Value) (scalarState, ssa.Value) {
	key := scalarState{id: v.GetId()}
	if p, ok := ssa.ToPhi(v.getValue()); ok {
		if a.direct == BottomUseAnalysis {
			if prev != nil {
				key.arm = prev.GetId()
			}
		} else if input := a.phiInputFrom(p, prev); input != nil {
			key.arm = input.GetId()
			return key, input
		}
	}
	return key, nil
}

func (a *AnalyzeContext) scalarEdges(v *Value, selected ssa.Value) Values {
	if a.direct == BottomUseAnalysis {
		users := v.bottomUseUsers()
		a.traceUserFanout(len(users))
		return users
	}
	if selected != nil {
		return Values{v.NewValue(selected)}
	}
	raw := v.getValue()
	var edges Values
	add := func(def ssa.Value) {
		if utils.IsNil(def) {
			return
		}
		next := v.NewValue(def)
		if !ssa.IsConstInst(def) || !a.unmatchedLiteral(next) {
			edges = append(edges, next)
		}
	}
	for _, def := range raw.GetValues() {
		add(def)
	}
	if phi, join := ssa.ToPhi(raw); join {
		literals := phiHasLiteralInputs(phi)
		for _, cond := range phi.GetControlFlowConditions() {
			if !utils.IsNil(cond) && (!literals || ssa.IsConstInst(cond) && !cond.IsMember()) {
				add(cond)
			}
		}
	}
	return edges
}

// A folded scalar still depends on the operands of the original
// expression. Walk shared folds once without discarding their inputs.
// Member and alias reads must use the full definition walk.
func (a *AnalyzeContext) foldedScalar(v *Value) bool {
	if a.direct != TopDefAnalysis || v == nil || !v.IsConstInst() {
		return false
	}
	c, ok := ssa.ToConstInst(v.getValue())
	if !ok || !c.HasValues() || c.IsMember() || len(c.GetPointer()) != 0 {
		return false
	}
	op, ok := c.GetValueById(c.Origin)
	return ok && !utils.IsNil(op) && (op.GetOpcode() == ssa.SSAOpcodeBinOp || op.GetOpcode() == ssa.SSAOpcodeUnOp)
}

// Walk the scalar part of an expression as a graph, rather than
// re-expanding every shared subexpression at every join. No state
// survives a call, projection, alias lookup or a different query.
// Non-scalar edges re-enter the normal context-sensitive traversal.
func (a *AnalyzeContext) walkScalarRegion(root *Value, opt ...OperationOption) bool {
	if !(root.IsPhi() || root.IsBinOp() || a.foldedScalar(root)) || a.transfer != nil || !a.scalarSearch(root) {
		return false
	}
	fn := root.getValue().GetFunc()
	if fn == nil {
		return false
	}
	type frame struct {
		v       *Value
		pending Values
		leave   func()
	}
	key, selected := a.scalarKey(root, a.getLastRecursiveNode())
	visited := map[scalarState]bool{key: true}
	stack := []frame{{root, a.scalarEdges(root, selected), nil}}
	defer func() {
		for i := len(stack) - 1; i > 0; i-- {
			stack[i].leave()
		}
	}()
	for len(stack) > 0 && !a.foundAllSymbols() && !a.reachedDepthLimited && a.interruption == "" {
		top := &stack[len(stack)-1]
		if len(top.pending) == 0 {
			if top.leave != nil {
				top.leave()
			}
			stack = stack[:len(stack)-1]
			continue
		}
		child := top.pending[0]
		top.pending = top.pending[1:]
		if child == nil {
			continue
		}
		if a.direct == BottomUseAnalysis {
			if a.skipPhiUse(top.v, child) || child.IsSideEffect() && top.v.skipSiblingWrite(child, a) {
				continue
			}
			if child.IsParameter() {
				if _, done := top.v.defaultArgumentUses(child, a, opt...); done {
					continue
				}
			}
		}
		if !(child.IsPhi() || child.IsBinOp() || child.IsUnOp() || a.foldedScalar(child)) || !a.scalarSearch(child) || child.getValue().GetFunc() != fn {
			if a.direct == TopDefAnalysis {
				// A scalar formal has one binding in this invocation.
				if child.IsParameter() && a.scalarSearch(child) && child.getValue().GetFunc() == fn {
					if p, ok := ssa.ToParameter(child.getValue()); ok && !p.IsFreeValue && p.GetDefault() == nil {
						key := scalarState{id: child.GetId()}
						if visited[key] {
							continue
						}
						visited[key] = true
					}
				}
				child.getTopDefs(a, opt...)
			} else {
				child.getBottomUses(a, opt...)
			}
			continue
		}
		key, selected := a.scalarKey(child, top.v)
		if visited[key] {
			continue
		}
		a.traceNodeVisit()
		stop, leave := a.check(child)
		if stop {
			leave()
			continue
		}
		if a.isUntilNode(child) {
			a.SavePath(Values{child})
			leave()
			continue
		}
		visited[key] = true
		stack = append(stack, frame{child, a.scalarEdges(child, selected), leave})
	}
	return true
}
