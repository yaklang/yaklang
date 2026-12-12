package csource

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A structured branch needs the block both arms reach: their join. The join is
// the first block, in emission order, that is reachable from both arms. The
// region checks that follow decide whether the arms really are closed regions
// ending there; a wrong guess only means the branch keeps its jumps.

// joinCandidates lists the blocks both arms reach, in emission order. The
// driver tries them in turn: the nearest join often cannot be structured
// because an arm also leaves somewhere else, and a later one can.
func (e *ssaEmitter) joinCandidates(block *ssa.BasicBlock, trueArm, falseArm int64) []int64 {
	if trueArm == 0 || falseArm == 0 {
		return nil
	}
	reachTrue := e.reachableFrom(trueArm)
	reachFalse := e.reachableFrom(falseArm)
	var joins []int64
	for _, id := range e.fn.Blocks {
		if id == block.GetId() {
			continue
		}
		if reachTrue[id] && reachFalse[id] {
			joins = append(joins, id)
		}
	}
	return joins
}

// reachableFrom lists the blocks reachable from id, including id.
func (e *ssaEmitter) reachableFrom(id int64) map[int64]bool {
	reach := make(map[int64]bool, len(e.fn.Blocks))
	stack := []int64{id}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if current == 0 || reach[current] {
			continue
		}
		block, ok := e.blocks[current]
		if !ok || block == nil {
			continue
		}
		reach[current] = true
		for _, succ := range e.successorsInEmission(block) {
			if !reach[succ] {
				stack = append(stack, succ)
			}
		}
	}
	return reach
}

// terminator returns the instruction that ends the block.
func (e *ssaEmitter) terminator(block *ssa.BasicBlock) (ssa.Instruction, bool) {
	if block == nil || len(block.Insts) == 0 {
		return nil, false
	}
	instruction, ok := e.fn.GetInstructionById(block.Insts[len(block.Insts)-1])
	if !ok || instruction == nil {
		return nil, false
	}
	if !isTerminator(instruction) {
		return nil, false
	}
	return instruction, true
}

// predecessorsOf lists the blocks that transfer control to id. The full map is
// built once: a structured branch asks for every block of its arms.
func (e *ssaEmitter) predecessorsOf(id int64) []int64 {
	if e.preds == nil {
		e.preds = make(map[int64][]int64, len(e.fn.Blocks))
		for _, blockID := range e.fn.Blocks {
			block, ok := e.blocks[blockID]
			if !ok || block == nil {
				continue
			}
			for _, succ := range e.successorsInEmission(block) {
				e.preds[succ] = append(e.preds[succ], blockID)
			}
		}
	}
	return e.preds[id]
}
