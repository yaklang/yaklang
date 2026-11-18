package lifetime

import "github.com/yaklang/yaklang/common/yak/ssa"

// FindUninitializedReads reports reachable uses of declarations that the
// frontend explicitly marks as UndefinedValueValid. It does not infer missing
// initialization for frontends that lower declarations to default constants.
func FindUninitializedReads(prog *ssa.Program) []*Finding {
	if prog == nil {
		return nil
	}

	var findings []*Finding
	type useOrigin struct {
		useID    int64
		originID int64
	}
	seenUses := make(map[useOrigin]struct{})
	prog.EachFunction(func(fn *ssa.Function) {
		if fn == nil || fn.EnterBlock <= 0 {
			return
		}

		reachableBlocks := make(map[int64]struct{})
		reachableInsts := make(map[int64]struct{})
		queue := []int64{fn.EnterBlock}
		for len(queue) > 0 {
			blockID := queue[0]
			queue = queue[1:]
			if blockID <= 0 {
				continue
			}
			if _, visited := reachableBlocks[blockID]; visited {
				continue
			}
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			reachableBlocks[blockID] = struct{}{}
			for _, instID := range append(append([]int64{}, block.Phis...), block.Insts...) {
				reachableInsts[instID] = struct{}{}
			}
			queue = append(queue, block.Succs...)
		}

		for blockID := range reachableBlocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instID := range append(append([]int64{}, block.Phis...), block.Insts...) {
				inst, ok := block.GetInstructionById(instID)
				if !ok || inst == nil {
					continue
				}
				decl, ok := ssa.ToUndefined(inst)
				if !ok || decl == nil || decl.Kind != ssa.UndefinedValueValid {
					continue
				}
				for _, user := range decl.GetUsers() {
					if user == nil || user.GetId() <= 0 {
						continue
					}
					if _, reachable := reachableInsts[user.GetId()]; !reachable {
						continue
					}
					pair := useOrigin{useID: user.GetId(), originID: decl.GetId()}
					if _, duplicate := seenUses[pair]; duplicate {
						continue
					}
					use, ok := ssa.ToValue(user)
					if !ok || use == nil {
						continue
					}
					seenUses[pair] = struct{}{}
					findings = append(findings, &Finding{
						Use:    use,
						Origin: decl,
						Kind:   KindUninitializedRead,
					})
				}
			}
		}
	})
	return findings
}

// FindUninitializedReadsRelated filters read findings to the selected
// declaration or use values.
func FindUninitializedReadsRelated(prog *ssa.Program, seeds []ssa.Value) []*Finding {
	if len(seeds) == 0 {
		return nil
	}
	seedIDs := make(map[int64]struct{}, len(seeds))
	for _, seed := range seeds {
		if seed != nil && seed.GetId() > 0 {
			seedIDs[seed.GetId()] = struct{}{}
		}
	}
	if len(seedIDs) == 0 {
		return nil
	}
	var findings []*Finding
	for _, finding := range FindUninitializedReads(prog) {
		if finding == nil || finding.Use == nil {
			continue
		}
		if finding.Origin != nil {
			if _, ok := seedIDs[finding.Origin.GetId()]; ok {
				findings = append(findings, finding)
				continue
			}
		}
		if _, ok := seedIDs[finding.Use.GetId()]; ok {
			findings = append(findings, finding)
		}
	}
	return findings
}
