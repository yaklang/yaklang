package csource

import (
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// The first reader of a call or load may itself be inlined. Check where the final plan
// evaluates each before phi coalescing assigns names to saved results.
func (e *ssaEmitter) preserveEffectOrder() {
	for _, blockID := range e.fn.Blocks {
		b := e.blocks[blockID]
		if b == nil {
			continue
		}
		for i, id := range b.Insts {
			for j, fx := range e.effects[id] {
				if fx.Result == nil {
					continue
				}
				load := fx.Result.GetId()
				if e.inlineLoads[load] && !e.evaluationStaysOrdered(b, i, j+1, load, e.inlineLoadMayCrossLoad(load)) {
					delete(e.inlineLoads, load)
					e.named[load] = true
					e.written[load] = e.valueName(load)
				}
			}
			if !e.inlineIDs[id] {
				continue
			}
			inst, _ := e.fn.GetInstructionById(id)
			if _, call := inst.(*ssa.Call); call && !e.evaluationStaysOrdered(b, i, 0, id, false) {
				delete(e.inlineIDs, id)
				e.named[id] = true
			}
		}
	}
}

// Follow a unique chain forward until its first materialized reader. Crossing
// a call, memory effect or trap would change the order of evaluation.
// inlineLoadMayCrossLoad reports whether a scalar load used directly as a
// call argument may commute across another read-only load. Stores, calls and
// pointer-valued loads still require the original materialized order.
func (e *ssaEmitter) inlineLoadMayCrossLoad(id int64) bool {
	if typ := e.valueType(id); typ != nil && typ.Kind == TypePointer {
		return false
	}
	reads := e.live[id]
	if len(reads) != 1 || reads[0].effect || reads[0].edge {
		return false
	}
	inst, ok := e.fn.GetInstructionById(reads[0].at)
	if !ok || inst == nil {
		return false
	}
	_, call := inst.(*ssa.Call)
	return call
}

func (e *ssaEmitter) evaluationStaysOrdered(b *ssa.BasicBlock, start, skip int, value int64, relaxLoads bool) bool {
	reads := e.live[value]
	for i := start; i < len(b.Insts); i++ {
		if len(reads) != 1 || reads[0].edge || reads[0].block != b.GetId() {
			return false
		}
		// The load has already run at its anchor. Inspect only the
		// remaining effects there and all effects at later instructions.
		// Plain reads commute with other reads: the only order that
		// matters is between memory updates, calls, and traps.
		effects := e.effects[b.Insts[i]]
		if skip > len(effects) {
			skip = len(effects)
		}
		n := 0
		for _, fx := range effects[skip:] {
			if !relaxLoads || fx.Kind != ssamachine.Load {
				n++
			}
		}
		skip = 0
		if n != 0 {
			return n == 1 && reads[0].effect && reads[0].at == b.Insts[i]
		}
		if i+1 == len(b.Insts) {
			break
		}
		id := b.Insts[i+1]
		inst, ok := e.fn.GetInstructionById(id)
		if !ok || inst == nil {
			return false
		}
		_, call := inst.(*ssa.Call)
		if reads[0].at == id && !reads[0].effect {
			// An argument runs before its caller. An inlined outer call
			// is checked separately at its own definition.
			if !e.inlineIDs[id] || call {
				return true
			}
			reads = e.live[id]
			continue
		}
		if _, panics := inst.(*ssa.Panic); call || panics {
			return false
		}
		if value, ok := inst.(ssa.Value); ok && expressionTraps(value) {
			return false
		}
	}
	return false
}
