package pass

import "github.com/yaklang/yaklang/common/yak/reify/core"

// duplicateReturnBlocks copies a shared epilogue into its unconditional
// predecessors. Without Phi, a value written on one branch would otherwise be
// hidden by the last write in linear order at the join.
const (
	maxTailDupEpilogueInsts = 32
	maxTailDupPredecessors  = 64
)

func duplicateReturnBlocks(function *core.Function) {
	if function == nil || len(function.Blocks) < 3 {
		return
	}
	// Precompute incoming jump and total predecessor counts once so large
	// functions do not re-scan every block on every candidate epilogue.
	jumpPreds := make(map[core.BlockID][]int, len(function.Blocks))
	otherPreds := make(map[core.BlockID]int, len(function.Blocks))
	for idx := range function.Blocks {
		insts := function.Blocks[idx].Instructions
		if len(insts) == 0 {
			continue
		}
		last := insts[len(insts)-1]
		if last.Kind == core.OpJump && len(last.Targets) == 1 {
			jumpPreds[last.Targets[0]] = append(jumpPreds[last.Targets[0]], idx)
		} else {
			for _, succ := range last.Targets {
				otherPreds[succ]++
			}
		}
	}
	removed := make([]bool, len(function.Blocks))
	anyRemoved := false
	for returnIndex := range function.Blocks {
		block := &function.Blocks[returnIndex]
		if len(block.Instructions) == 0 || len(block.Instructions) > maxTailDupEpilogueInsts || !isReturnEpilogue(*block) {
			continue
		}
		predIndices := jumpPreds[block.ID]
		if len(predIndices) < 2 || len(predIndices) > maxTailDupPredecessors {
			continue
		}
		epilogue := append([]core.Instruction(nil), block.Instructions...)
		for _, pIdx := range predIndices {
			if pIdx == returnIndex || removed[pIdx] {
				continue
			}
			predecessor := &function.Blocks[pIdx]
			instructions := predecessor.Instructions
			if len(instructions) == 0 {
				continue
			}
			predecessor.Instructions = append(instructions[:len(instructions)-1], epilogue...)
		}
		if otherPreds[block.ID] == 0 {
			removed[returnIndex] = true
			anyRemoved = true
		}
	}
	if anyRemoved {
		kept := function.Blocks[:0]
		for idx, block := range function.Blocks {
			if !removed[idx] {
				kept = append(kept, block)
			}
		}
		function.Blocks = kept
	}
}

func isReturnEpilogue(block core.Block) bool {
	if len(block.Instructions) == 0 {
		return false
	}
	if block.Instructions[len(block.Instructions)-1].Kind != core.OpReturn {
		return false
	}
	for _, instruction := range block.Instructions {
		switch instruction.Kind {
		case core.OpCall, core.OpStore, core.OpBranch, core.OpJump, core.OpTrap:
			return false
		}
	}
	return true
}

// DuplicateReturnBlocks is the exported pass entry point.
func DuplicateReturnBlocks(function *core.Function) { duplicateReturnBlocks(function) }
