package pass

import "github.com/yaklang/yaklang/common/yak/reify/core"

// DropUnreachable removes the blocks the entry cannot reach. An unconditional
// branch leaves the instruction that follows it without a predecessor, and that
// block still holds lifted code: keeping it renders statements no execution
// reaches, and the registers it reads come from a path that never ran.
func DropUnreachable(function *core.Function) {
	if function == nil || len(function.Blocks) == 0 {
		return
	}
	byID := make(map[core.BlockID]*core.Block, len(function.Blocks))
	for i := range function.Blocks {
		byID[function.Blocks[i].ID] = &function.Blocks[i]
	}
	reachable := make(map[core.BlockID]bool, len(function.Blocks))
	queue := []core.BlockID{function.Blocks[0].ID}
	reachable[queue[0]] = true
	for head := 0; head < len(queue); head++ {
		id := queue[head]
		block, ok := byID[id]
		if !ok {
			continue
		}
		for _, target := range blockTargets(*block) {
			if reachable[target] || byID[target] == nil {
				continue
			}
			reachable[target] = true
			queue = append(queue, target)
		}
	}
	kept := function.Blocks[:0]
	for _, block := range function.Blocks {
		if !reachable[block.ID] {
			continue
		}
		kept = append(kept, block)
	}
	function.Blocks = kept
	for index := range function.Blocks {
		block := &function.Blocks[index]
		if len(block.Instructions) == 0 {
			continue
		}
		last := &block.Instructions[len(block.Instructions)-1]
		if len(last.Targets) == 0 {
			continue
		}
		if last.Kind == core.OpSwitch {
			if len(last.Targets) > 0 {
				newTargets := make([]core.BlockID, 0, len(last.Targets))
				newOps := make([]core.Operand, 0, len(last.Operands))
				if len(last.Operands) > 0 {
					newOps = append(newOps, last.Operands[0])
				}
				defaultTarget := last.Targets[0]
				if !reachable[defaultTarget] {
					defaultTarget = 0
				}
				newTargets = append(newTargets, defaultTarget)
				for i := 1; i < len(last.Targets) && i < len(last.Operands); i++ {
					if reachable[last.Targets[i]] {
						newTargets = append(newTargets, last.Targets[i])
						newOps = append(newOps, last.Operands[i])
					}
				}
				last.Targets = newTargets
				last.Operands = newOps
			}
			continue
		}
		targets := last.Targets[:0]
		for _, target := range last.Targets {
			if reachable[target] {
				targets = append(targets, target)
			}
		}
		last.Targets = targets
		if last.Kind == core.OpBranch && len(last.Targets) == 1 {
			last.Kind = core.OpJump
			last.Operands = nil
		}
	}
}

func blockTargets(block core.Block) []core.BlockID {
	if len(block.Instructions) == 0 {
		return nil
	}
	return block.Instructions[len(block.Instructions)-1].Targets
}
