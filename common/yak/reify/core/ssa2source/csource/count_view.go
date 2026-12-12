package csource

import (
	"slices"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A dead register merge can propagate a pointer type to a count.
// Require a full-width unsigned parameter and independent evidence of
// integer arithmetic: a carry check or a quotient entering a merge.
func (e *ssaEmitter) planNumericTemporaries() {
	if e.p.pointerSize != 8 {
		return
	}
	for id, named := range e.named {
		if !named || e.aliasIDs[id] != 0 || e.paramNames[id] != "" {
			continue
		}
		if _, ok := parseValueName(e.valueName(id)); !ok || !isVoidPointerCType(e.valueType(id)) {
			continue
		}
		v, _ := e.fn.GetValueById(id)
		switch item := v.(type) {
		case *ssa.BinOp:
			if item.Op == ssa.OpAdd && integerSum(item, false, false) && e.unsignedArgument(id) {
				e.integerViews[id] = true
				// A private addend feeds the same carry-checked arithmetic.
				// A dead pointer merge must not change its numeric view.
				for _, arg := range []int64{item.X, item.Y} {
					if e.inlineIDs[arg] && len(e.live[arg]) == 1 {
						input, _ := e.fn.GetValueById(arg)
						if op, ok := ssa.ToBinOp(input); ok && op.Op == ssa.OpAdd && isVoidPointerCType(e.valueType(arg)) {
							e.integerViews[arg] = true
						}
					}
				}
			}
		case *ssa.Phi:
			if e.planNarrowMerge(item) {
				continue
			}
			if !e.unsignedArgument(id) {
				continue
			}
			for _, edge := range item.Edge {
				input, _ := e.fn.GetValueById(edge)
				if op, ok := ssa.ToBinOp(input); ok && (op.Op == ssa.OpDiv || op.Op == ssa.OpMod) &&
					len(e.live[edge]) == 1 && isVoidPointerCType(e.valueType(edge)) {
					e.integerViews[id], e.integerViews[edge] = true, true
					// A pointer-typed destination may otherwise reverse the
					// declaration solely because it stores the count.
					e.integerNames[e.valueName(id)] = true
				}
			}
		}
	}
}

// Narrow loads can inherit a pointer type from a register merge.
// Only bypass their pointer copies if every reader drops the high bits.
func (e *ssaEmitter) planNarrowMerge(phi *ssa.Phi) bool {
	id := phi.GetId()
	if e.model.HasDWARF || len(phi.Edge) < 2 || !e.onlyLowBitsRead(id, 32) {
		return false
	}
	var loads []int64
	for _, edge := range phi.Edge {
		v, _ := e.fn.GetValueById(edge)
		copy, ok := ssa.ToTypeCast(v)
		if !ok || !e.inlineIDs[edge] || e.aliasIDs[edge] != 0 || !isVoidPointerCType(e.cType(v.GetType())) {
			return false
		}
		uses := e.live[edge]
		if len(uses) != 1 || !uses[0].edge || uses[0].at != id {
			return false
		}
		src := copy.Value
		fx := e.loadResults[src]
		if fx == nil || fx.Width != 32 || e.inlineLoads[src] || e.aliasIDs[src] != 0 || !isVoidPointerCType(e.valueType(src)) {
			return false
		}
		if reads := e.live[src]; len(reads) != 1 || reads[0].at != edge || reads[0].effect {
			return false
		}
		loads = append(loads, src)
	}
	// A recycled spelling has one declaration for all of its writers.
	names := map[string]bool{e.valueName(id): true}
	for _, src := range loads {
		names[e.valueName(src)] = true
	}
	for other, named := range e.named {
		if named && e.aliasIDs[other] == 0 && names[e.valueNames[other]] && other != id && !slices.Contains(loads, other) {
			return false
		}
	}
	e.integerViews[id] = true
	for i, src := range loads {
		e.integerViews[src] = true
		e.aliasIDs[phi.Edge[i]] = src
	}
	return true
}

func (e *ssaEmitter) unsignedArgument(id int64) bool {
	found := false
	for _, use := range e.live[id] {
		if use.effect {
			// A store of the count is allowed. An access through it is not.
			for _, fx := range e.effects[use.at] {
				if fx.Address != nil && fx.Address.GetId() == id {
					return false
				}
			}
			continue
		}
		if use.edge {
			continue
		}
		inst, _ := e.fn.GetInstructionById(use.at)
		call, ok := inst.(*ssa.Call)
		if !ok {
			continue
		}
		method, _ := e.fn.GetValueById(call.Method)
		callee, ok := method.(*ssa.Function)
		if !ok {
			return false
		}
		params, known, _, _, _ := e.directCallSignature(callee)
		if !known {
			return false
		}
		for i, arg := range call.Args {
			if arg != id {
				continue
			}
			if i >= len(params) || params[i] == nil || params[i].Type == nil || params[i].Type.Kind != TypeUInt || params[i].Type.Bits != 64 {
				return false
			}
			found = true
		}
	}
	return found
}
