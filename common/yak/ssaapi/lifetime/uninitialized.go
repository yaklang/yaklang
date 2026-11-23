package lifetime

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/memory"
)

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
	for _, access := range prog.Memory().Accesses() {
		if access.Kind != memory.AccessLoad || !access.Known || len(access.Place.Path) == 0 {
			continue
		}
		key := ""
		for index := len(access.Place.Path) - 1; index >= 0; index-- {
			if access.Place.Path[index].Key != "" {
				key = access.Place.Path[index].Key
				break
			}
		}
		if key == "" {
			continue
		}
		member, ok := prog.Memory().GetMember(access.Place.Object, key)
		if !ok || member.Initialized {
			continue
		}
		inst, ok := prog.GetInstructionById(access.Site)
		if !ok || inst == nil {
			continue
		}
		use, ok := ssa.ToValue(inst)
		if !ok || use == nil {
			continue
		}
		pair := useOrigin{useID: use.GetId()}
		if _, duplicate := seenUses[pair]; duplicate {
			continue
		}
		seenUses[pair] = struct{}{}
		findings = append(findings, &Finding{
			Use:  use,
			Kind: KindUninitializedRead,
		})
	}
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
