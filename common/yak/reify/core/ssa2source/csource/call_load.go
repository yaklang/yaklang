package csource

import "github.com/yaklang/yaklang/common/yak/ssa"

// A direct call with one nonconstant argument has no other argument or function
// expression that can run before the load. Keep the load separate if it
// would cross another memory access, a call or a possible trap.
func (e *ssaEmitter) planCallLoads() {
	for id, fx := range e.loadResults {
		reads := e.live[id]
		if len(reads) != 1 || reads[0].effect || reads[0].edge {
			continue
		}
		reader, _ := e.fn.GetInstructionById(reads[0].at)
		call, ok := reader.(*ssa.Call)
		if !ok {
			continue
		}
		target, _ := call.GetValueById(call.Method)
		_, direct := target.(*ssa.Function)
		args := e.renderedArgs(call)
		if direct && loadAndConstants(call, args, id) && fx.After != nil && fx.Address != nil &&
			e.loadBeforeCall(e.blocks[reads[0].block], fx.After.GetId(), reads[0].at) {
			info := e.analyze(fx.Address, 0)
			if !info.failed {
				if text, ok := e.loadText(info, e.effectType(fx), fx); ok && len(text) <= 80 {
					e.inlineLoads[id] = true
					e.named[id] = false
					delete(e.written, id)
					continue
				}
			}
		}
		// The branch/return planner may already have selected the load
		// through a call whose result is itself returned.
		if e.inlineLoads[id] {
			delete(e.inlineLoads, id)
			e.named[id] = true
			e.written[id] = e.valueName(id)
		}
	}
}

// A full-width pointer load already reads through the result type.
// Keep the explicit conversion for a recovered field with a different
// type, a local slot or a resolved import.
func (e *ssaEmitter) inlinePointerArgument(id int64, typ *CType) bool {
	fx := e.loadResults[id]
	if typ == nil || typ.Kind != TypePointer || typ.Alias != "" || typ.Size != e.p.pointerSize ||
		fx == nil || int64(fx.Width) != 8*typ.Size {
		return false
	}
	info := e.analyze(fx.Address, 0)
	if info.failed || info.local != nil {
		return false
	}
	if info.isAbsolute {
		if _, ok := e.importSlotValue(info.absolute); ok {
			return false
		}
	}
	from := e.lvalueType(info, typ)
	return from != nil && from.Kind == TypePointer && CTypeName(from) == CTypeName(typ)
}

func (e *ssaEmitter) loadBeforeCall(block *ssa.BasicBlock, anchor, call int64) bool {
	if block == nil || len(e.effects[anchor]) != 1 {
		return false
	}
	active := false
	for _, id := range block.Insts {
		if id == call {
			return active
		}
		if id == anchor {
			active = true
			continue
		}
		if !active {
			continue
		}
		if len(e.effects[id]) != 0 {
			return false
		}
		v, ok := e.fn.GetValueById(id)
		if _, constant := v.(*ssa.ConstInst); constant {
			continue
		}
		if !ok || v == nil || !inlineCandidate(v) {
			return false
		}
	}
	return false
}

func loadAndConstants(call *ssa.Call, args []int64, id int64) bool {
	seen := false
	for _, arg := range args {
		if arg == id {
			if seen {
				return false
			}
			seen = true
			continue
		}
		v, _ := call.GetValueById(arg)
		if _, ok := v.(*ssa.ConstInst); !ok {
			return false
		}
	}
	return seen
}
