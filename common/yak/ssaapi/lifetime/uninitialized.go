package lifetime

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// FindUninitializedReads reports reachable uses of declarations that the
// frontend explicitly marks as UndefinedValueValid or with the ExplicitUninit
// object flag. It does not infer missing initialization for frontends that
// lower declarations to default constants.
func FindUninitializedReads(prog *ssa.Program) []*Finding {
	if prog == nil {
		return nil
	}

	type useOrigin struct {
		useID    int64
		originID int64
	}
	seenUses := make(map[useOrigin]struct{})
	var findings []*Finding

	addUse := func(decl ssa.Value, user ssa.Value) {
		if decl == nil || user == nil || user.GetId() <= 0 {
			return
		}
		pair := useOrigin{useID: user.GetId(), originID: decl.GetId()}
		if _, duplicate := seenUses[pair]; duplicate {
			return
		}
		seenUses[pair] = struct{}{}
		findings = append(findings, &Finding{
			Use:    user,
			Origin: decl,
			Kind:   KindUninitializedRead,
		})
	}

	prog.EachFunction(func(fn *ssa.Function) {
		if fn == nil || fn.EnterBlock <= 0 {
			return
		}
		reachable := reachableInstructions(fn)
		for instID := range reachable {
			inst, ok := prog.GetInstructionById(instID)
			if !ok || inst == nil {
				continue
			}
			decl, ok := ssa.ToUndefined(inst)
			if !ok || decl == nil || decl.Kind != ssa.UndefinedValueValid {
				continue
			}
			for _, user := range decl.GetUsers() {
				if user == nil {
					continue
				}
				if _, ok := reachable[user.GetId()]; !ok {
					continue
				}
				if use, ok := ssa.ToValue(user); ok && use != nil {
					addUse(decl, use)
				}
			}
		}
	})

	// Values marked ExplicitUninit (declaration placeholders, struct members)
	// carry the same intent without a zero-valued Undefined instruction.
	for _, obj := range prog.MemFacts().ObjectsByKind(ssadb.MemObjectStack) {
		if obj == nil || obj.ObjectID <= 0 {
			continue
		}
		if ssadb.MemObjectFlags(obj.Flags)&ssadb.MemObjFlagExplicitUninit == 0 {
			continue
		}
		decl := resolveInstructionValue(prog, obj.ObjectID)
		if decl == nil {
			continue
		}
		fn := decl.GetFunc()
		if fn == nil || fn.EnterBlock <= 0 {
			continue
		}
		reachable := reachableInstructions(fn)
		for _, user := range decl.GetUsers() {
			if user == nil {
				continue
			}
			if _, ok := reachable[user.GetId()]; !ok {
				continue
			}
			if use, ok := ssa.ToValue(user); ok && use != nil {
				addUse(decl, use)
			}
		}
	}

	// A load from a place whose root object is explicitly uninitialized is a
	// read of uninitialized storage even when the declaration has no SSA user.
	for _, op := range prog.MemFacts().OpsByKinds(ssadb.MemOpLoad, ssadb.MemOpDeref) {
		if op == nil || op.SiteID <= 0 || op.TargetID <= 0 {
			continue
		}
		for _, place := range prog.ResolvePlaces(op.TargetID) {
			obj, ok := prog.MemFacts().GetObject(place.ObjectID)
			if !ok || obj == nil {
				continue
			}
			if ssadb.MemObjectFlags(obj.Flags)&ssadb.MemObjFlagExplicitUninit == 0 {
				continue
			}
			use := resolveInstructionValue(prog, op.SiteID)
			if use == nil {
				continue
			}
			addUse(resolveInstructionValue(prog, place.ObjectID), use)
		}
	}
	return findings
}

// reachableInstructions returns the instruction ids reachable from the
// function entry block.
func reachableInstructions(fn *ssa.Function) map[int64]struct{} {
	out := make(map[int64]struct{})
	if fn == nil || fn.EnterBlock <= 0 {
		return out
	}
	visited := make(map[int64]struct{})
	queue := []int64{fn.EnterBlock}
	for len(queue) > 0 {
		blockID := queue[0]
		queue = queue[1:]
		if blockID <= 0 {
			continue
		}
		if _, ok := visited[blockID]; ok {
			continue
		}
		block, ok := fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		visited[blockID] = struct{}{}
		for _, instID := range append(append([]int64{}, block.Phis...), block.Insts...) {
			out[instID] = struct{}{}
		}
		queue = append(queue, block.Succs...)
	}
	return out
}

func resolveInstructionValue(prog *ssa.Program, id int64) ssa.Value {
	if prog == nil || id <= 0 {
		return nil
	}
	inst, ok := prog.GetInstructionById(id)
	if !ok || inst == nil {
		return nil
	}
	inst = resolveInstruction(inst)
	v, _ := inst.(ssa.Value)
	return v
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
