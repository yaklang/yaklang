package csource

import "github.com/yaklang/yaklang/common/yak/ssa"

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
			}
		case *ssa.Phi:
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
