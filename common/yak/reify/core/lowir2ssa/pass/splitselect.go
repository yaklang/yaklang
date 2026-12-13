package pass

import "github.com/yaklang/yaklang/common/yak/reify/core"

// SplitSelect rewrites a conditional move into the control flow it stands for: the
// condition ends the block, each arm carries one candidate, and a merge block holds
// a Phi that names both. A conditional move is a data-flow choice, and the SSA
// conversion has no instruction for it, so the choice has to exist as control flow
// before the conversion runs.
func SplitSelect(function *core.Function) {
	if function == nil || len(function.Blocks) == 0 {
		return
	}
	hasSelect := false
	next := core.BlockID(0)
	for _, block := range function.Blocks {
		if block.ID > next {
			next = block.ID
		}
		if !hasSelect {
			for _, inst := range block.Instructions {
				if inst.Kind == core.OpSelect && len(inst.Operands) >= 3 && len(inst.Results) == 1 {
					hasSelect = true
					break
				}
			}
		}
	}
	if !hasSelect {
		return
	}
	blocks := make([]core.Block, 0, len(function.Blocks)+8)
	tailMap := make(map[core.BlockID]core.BlockID)
	for _, block := range function.Blocks {
		insts := block.Instructions
		curID := block.ID
		curAddr := block.Address
		start := 0
		var pendingPhi *core.Instruction
		split := false
		for i := 0; i < len(insts); i++ {
			inst := insts[i]
			if inst.Kind != core.OpSelect || len(inst.Operands) < 3 || len(inst.Results) != 1 {
				continue
			}
			split = true
			condition, whenTrue, whenFalse := inst.Operands[0], inst.Operands[1], inst.Operands[2]
			trueID, falseID, joinID := next+1, next+2, next+3
			next += 3

			headLen := (i - start) + 1
			if pendingPhi != nil {
				headLen++
			}
			headInsts := make([]core.Instruction, 0, headLen)
			if pendingPhi != nil {
				headInsts = append(headInsts, *pendingPhi)
				pendingPhi = nil
			}
			headInsts = append(headInsts, insts[start:i]...)
			headInsts = append(headInsts, core.Instruction{
				Kind:     core.OpBranch,
				Operands: []core.Operand{condition},
				Targets:  []core.BlockID{trueID, falseID},
				Address:  inst.Address,
			})
			blocks = append(blocks,
				core.Block{ID: curID, Address: curAddr, Instructions: headInsts},
				core.Block{ID: trueID, Address: inst.Address, Instructions: []core.Instruction{{
					Kind:    core.OpJump,
					Targets: []core.BlockID{joinID},
					Address: inst.Address,
				}}},
				core.Block{ID: falseID, Address: inst.Address, Instructions: []core.Instruction{{
					Kind:    core.OpJump,
					Targets: []core.BlockID{joinID},
					Address: inst.Address,
				}}},
			)
			phi := core.Instruction{
				Kind:     core.OpPhi,
				Operands: []core.Operand{whenTrue, whenFalse},
				Results:  inst.Results,
				Address:  inst.Address,
			}
			pendingPhi = &phi
			curID = joinID
			curAddr = inst.Address
			start = i + 1
		}
		if !split {
			blocks = append(blocks, block)
			continue
		}
		tailLen := len(insts) - start
		if pendingPhi != nil {
			tailLen++
		}
		tailInsts := make([]core.Instruction, 0, tailLen)
		if pendingPhi != nil {
			tailInsts = append(tailInsts, *pendingPhi)
		}
		tailInsts = append(tailInsts, insts[start:]...)
		blocks = append(blocks, core.Block{ID: curID, Address: curAddr, Instructions: tailInsts})
		if curID != block.ID {
			tailMap[block.ID] = curID
		}
	}
	if len(tailMap) > 0 {
		for bi := range blocks {
			for ii := range blocks[bi].Instructions {
				inst := &blocks[bi].Instructions[ii]
				if inst.Kind != core.OpPhi {
					continue
				}
				for ti, predID := range inst.Targets {
					if mapped, ok := tailMap[predID]; ok {
						inst.Targets[ti] = mapped
					}
				}
			}
		}
	}
	function.Blocks = blocks
}
