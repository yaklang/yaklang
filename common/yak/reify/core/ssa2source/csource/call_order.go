package csource

import "github.com/yaklang/yaklang/common/yak/ssa"

// A call's first reader may itself be inlined. Check where the final plan
// evaluates the call before phi coalescing assigns names to saved results.
func (e *ssaEmitter) preserveCallOrder() {
	for _, blockID := range e.fn.Blocks {
		b := e.blocks[blockID]
		if b == nil {
			continue
		}
		for i, id := range b.Insts {
			if !e.inlineIDs[id] {
				continue
			}
			inst, _ := e.fn.GetInstructionById(id)
			if _, call := inst.(*ssa.Call); call && !e.callStaysOrdered(b, i) {
				delete(e.inlineIDs, id)
				e.named[id] = true
			}
		}
	}
}

// Follow a unique chain forward until its first materialized reader. Crossing
// a call, memory effect or trap would change the order of evaluation.
func (e *ssaEmitter) callStaysOrdered(b *ssa.BasicBlock, start int) bool {
	reads := e.live[b.Insts[start]]
	for i := start; i < len(b.Insts); i++ {
		if len(reads) != 1 || reads[0].edge || reads[0].block != b.GetId() {
			return false
		}
		if n := len(e.effects[b.Insts[i]]); n != 0 {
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
