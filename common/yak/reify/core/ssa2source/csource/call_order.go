package csource

import "github.com/yaklang/yaklang/common/yak/ssa"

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
				if e.inlineLoads[load] && !e.evaluationStaysOrdered(b, i, j+1, load) {
					delete(e.inlineLoads, load)
					e.named[load] = true
					e.written[load] = e.valueName(load)
				}
			}
			if !e.inlineIDs[id] {
				continue
			}
			inst, _ := e.fn.GetInstructionById(id)
			if _, call := inst.(*ssa.Call); call && !e.evaluationStaysOrdered(b, i, 0, id) {
				delete(e.inlineIDs, id)
				e.named[id] = true
			}
		}
	}
}

// Follow a unique chain forward until its first materialized reader. Crossing
// a call, memory effect or trap would change the order of evaluation.
func (e *ssaEmitter) evaluationStaysOrdered(b *ssa.BasicBlock, start, skip int, value int64) bool {
	reads := e.live[value]
	for i := start; i < len(b.Insts); i++ {
		if len(reads) != 1 || reads[0].edge || reads[0].block != b.GetId() {
			return false
		}
		// The load has already run at its anchor. Inspect only the
		// remaining effects there and all effects at later instructions.
		n := len(e.effects[b.Insts[i]]) - skip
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
