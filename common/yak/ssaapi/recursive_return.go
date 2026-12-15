package ssaapi

import "github.com/yaklang/yaklang/common/yak/ssa"

// A self call can permute the arguments. Compute the least set of
// live argument positions by starting at the base returns, then adding
// the operands of each live position in the recursive call. A cycle
// with no terminal return, an unresolved call or a non-scalar operation
// keeps the ordinary walk.
func (a *AnalyzeContext) selfReturnInputs(call *ssa.Call) ([]ssa.Value, bool) {
	if call.IsEllipsis || len(call.ArgMember) != 0 || a.CurrentObjectStack() != nil {
		return nil, false
	}
	fn := call.GetFunc()
	if fn == nil || len(fn.Params) != len(call.Args) || len(fn.Return) == 0 || len(fn.Return) > dataflowValueLimit || len(fn.SideEffects) > 0 || fn.VariadicParameterIndex() >= 0 {
		return nil, false
	}
	if call.Method != fn.GetId() {
		v, _ := a.getResolvedValue(call, call.Method)
		p, ok := ssa.ToParameter(v)
		if !ok || !p.IsFreeValue || p.Masked() || p.GetFunc() == nil || p.GetFunc().GetId() != fn.GetId() {
			return nil, false
		}
		site := a.getLastCauseCall(TopDefAnalysis)
		if site == nil {
			return nil, false
		}
		outer, ok := ssa.ToCall(site.getValue())
		if !ok {
			return nil, false
		}
		// A wrapper can call through a free parameter too. Use only
		// bindings owned by the same resolved function.
		if a.lexicalCallee(outer) != fn {
			return nil, false
		}
		bound := p.GetDefault()
		if id := outer.Binding[p.GetName()]; id > 0 {
			bound, _ = a.getResolvedValue(outer, id)
		}
		if bound == nil || bound.GetProgram() != fn.GetProgram() || bound.GetId() != fn.GetId() {
			return nil, false
		}
	}
	if !call.IsNonVirtual && len(virtualImplementations(fn)) != 0 {
		return nil, false
	}
	seen := make(map[int64]bool)
	pending := append([]int64(nil), fn.Return...)
	var inputs []ssa.Value
	terminal, recur := false, false
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[id] {
			continue
		}
		if a.getContext().Err() != nil {
			a.interrupted(DataflowCancelled)
			return nil, true
		}
		if len(seen) >= dataflowValueLimit {
			return nil, false
		}
		if a.config != nil && a.config.workBudget != nil && a.config.workBudget.EnterWork() {
			a.interrupted(DataflowWorkLimit)
			a.reachedDepthLimited = true
			return nil, true
		}
		seen[id] = true
		if id == call.GetId() {
			recur = true
			continue
		}
		v, ok := a.getResolvedValue(fn, id)
		if !ok || v == nil || v.IsMember() || v.Masked() {
			return nil, false
		}
		switch x := v.Self().(type) {
		case *ssa.Return:
			if len(x.Results) != 1 {
				return nil, false
			}
			pending = append(pending, x.Results[0])
		case *ssa.Phi:
			if len(x.Edge) != 2 || x.SelectBranch <= 0 {
				return nil, false
			}
			pending = append(pending, x.Edge...)
		case *ssa.ConstInst:
			if x.Origin != 0 {
				return nil, false
			}
			terminal = true
		case *ssa.Parameter:
			i := x.FormalParameterIndex
			if x.IsFreeValue || i < 0 || i >= len(fn.Params) || fn.Params[i] != id {
				return nil, false
			}
			value, ok := a.getResolvedValue(call, call.Args[i])
			if !ok || value == nil {
				return nil, false
			}
			terminal = true
			inputs = append(inputs, value)
			pending = append(pending, call.Args[i])
		case *ssa.BinOp:
			pending = append(pending, x.X, x.Y)
		case *ssa.UnOp:
			if x.Message > 0 {
				return nil, false
			}
			pending = append(pending, x.X)
		default:
			return nil, false
		}
	}
	return inputs, terminal && recur
}
