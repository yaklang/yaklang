package lifetime

import (
	"context"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

type funcFrameOffset struct {
	funcID int64
	offset int64
}

type frameSpan struct {
	start int64
	end   int64
}

// FindUninitializedReads reports reachable uses of declarations that the
// frontend marks with the ExplicitUninit object flag, as well as LowIR
// uninitialized negative-offset stack-frame slot reads (MemOpFlagFrameSpill).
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

	initialized := make(map[int64]struct{})
	storedFrameSpans := make(map[int64][]frameSpan)
	for _, op := range prog.MemFacts().OpsByKinds(ssadb.MemOpStore) {
		if op == nil || op.TargetID <= 0 {
			continue
		}
		initialized[op.TargetID] = struct{}{}
		for _, place := range prog.ResolvePlaces(op.TargetID) {
			if place.ObjectID > 0 {
				initialized[place.ObjectID] = struct{}{}
			}
		}
		if off, ok := resolveNegativeFrameOffset(prog, op.TargetID); ok && op.FuncID > 0 {
			width := op.ByteWidth
			if width <= 0 {
				width = 1
			}
			storedFrameSpans[op.FuncID] = append(storedFrameSpans[op.FuncID], frameSpan{start: off, end: off + width})
		}
		for _, edge := range prog.MemFacts().AliasEdgesByDst(op.TargetID) {
			if edge == nil || ssadb.AliasEdgeKind(edge.EdgeKind) != ssadb.AliasEdgeFieldAddr || edge.FieldKey == "" {
				continue
			}
			base, _ := ssa.GetEx[ssa.Value](prog.Cache, ssa.ToValue, edge.SrcID)
			if base != nil {
				for _, member := range base.GetMembersByKeyString(edge.FieldKey) {
					if member != nil {
						initialized[member.GetId()] = struct{}{}
					}
				}
			}
		}
	}

	// Values marked ExplicitUninit (declaration placeholders, struct members)
	// carry the same intent without a zero-valued Undefined instruction.
	for _, obj := range prog.MemFacts().ObjectsByKind(ssadb.MemObjectStack) {
		if obj == nil || obj.ObjectID <= 0 {
			continue
		}
		if ssadb.MemObjectFlags(obj.Flags)&ssadb.MemObjFlagExplicitUninit == 0 {
			continue
		}
		if _, written := initialized[obj.ObjectID]; written {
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
				break
			}
		}
	}

	// LowIR uninitialized local stack-frame reads carry MemOpFlagFrameSpill on
	// MemOpLoad. Exclude stack argument slots (offset >= 0), slots initialized
	// by any overlapping store or callee call argument (e.g. memset/fgets/scanf),
	// and dead epilogue callee-saved restores whose loaded value has no users.
	frameLoads := prog.MemFacts().OpsByKinds(ssadb.MemOpLoad)
	hasFrameSpill := false
	for _, op := range frameLoads {
		if op != nil && ssadb.MemOpFlags(op.Flags)&ssadb.MemOpFlagFrameSpill != 0 {
			hasFrameSpill = true
			break
		}
	}
	if hasFrameSpill {
		callInitializedFuncs := collectCallInitializedFrameOffsets(prog)
		reachableByFunc := make(map[int64]map[int64]struct{})
		for _, op := range frameLoads {
			if op == nil || op.SiteID <= 0 || op.TargetID <= 0 {
				continue
			}
			if ssadb.MemOpFlags(op.Flags)&ssadb.MemOpFlagFrameSpill == 0 {
				continue
			}
			if _, written := initialized[op.TargetID]; written {
				continue
			}
			off, ok := resolveNegativeFrameOffset(prog, op.TargetID)
			if !ok {
				// Stack arguments, saved FP, return address (offset >= 0) or non-frame.
				continue
			}
			readVal := resolveInstructionValue(prog, op.SiteID)
			if readVal == nil || !readVal.HasUsers() {
				// Dead epilogue register restores have no in-function consumers.
				continue
			}
			fn := readVal.GetFunc()
			if fn == nil || fn.EnterBlock <= 0 {
				continue
			}
			funcID := fn.GetId()
			width := op.ByteWidth
			if width <= 0 {
				width = 1
			}
			if frameSpanOverlaps(storedFrameSpans[funcID], off, off+width) {
				continue
			}
			if frameOffsetCoveredByCall(callInitializedFuncs[funcID], off) {
				continue
			}
			if isStackCanaryCheck(readVal) {
				continue
			}
			reachable, ok := reachableByFunc[funcID]
			if !ok {
				reachable = reachableInstructions(fn)
				reachableByFunc[funcID] = reachable
			}
			if _, ok := reachable[readVal.GetId()]; !ok {
				continue
			}
			origin := resolveInstructionValue(prog, op.TargetID)
			if origin == nil {
				origin = readVal
			}
			addUse(origin, readVal)
		}
	}

	return findings
}

// resolveNegativeFrameOffset walks AliasEdgePtrOffset edges, TypeCast wrappers,
// and constant add/sub BinOps from targetID back to a frame/stack-pointer root
// and returns the signed byte offset when it is strictly negative (a local
// stack frame slot, excluding offset >= 0 stack args).
func resolveNegativeFrameOffset(prog *ssa.Program, targetID int64) (int64, bool) {
	if prog == nil || targetID <= 0 {
		return 0, false
	}
	cur := targetID
	total := int64(0)
	sawOffset := false
	visited := make(map[int64]bool, 8)
	for depth := 0; depth < 16 && cur > 0; depth++ {
		if visited[cur] {
			return 0, false
		}
		visited[cur] = true
		var nextEdge *ssadb.IrAliasEdge
		for _, edge := range prog.MemFacts().AliasEdgesByDst(cur) {
			if edge == nil || edge.SrcID <= 0 {
				continue
			}
			if ssadb.AliasEdgeKind(edge.EdgeKind) == ssadb.AliasEdgePtrOffset &&
				ssadb.AliasEdgeFlags(edge.Flags)&ssadb.AliasEdgeFlagOffsetKnown != 0 {
				nextEdge = edge
				break
			}
		}
		if nextEdge != nil {
			total += nextEdge.ConstOffset
			sawOffset = true
			cur = nextEdge.SrcID
			continue
		}
		val := resolveInstructionValue(prog, cur)
		if val == nil {
			break
		}
		if cast, ok := ssa.ToTypeCast(val); ok && cast != nil && cast.Value > 0 {
			cur = cast.Value
			continue
		}
		if bin, ok := ssa.ToBinOp(val); ok && bin != nil && (bin.Op == ssa.OpAdd || bin.Op == ssa.OpSub) {
			if rhs, ok := bin.GetValueById(bin.Y); ok && rhs != nil {
				if n, ok := ssa.EvalConstIntValue(rhs); ok {
					if bin.Op == ssa.OpSub {
						total -= n
					} else {
						total += n
					}
					sawOffset = true
					cur = bin.X
					continue
				}
			}
		}
		break
	}
	if !sawOffset || total >= 0 {
		return 0, false
	}
	// Confirm the root is the function's frame/stack register parameter.
	if root := resolveInstructionValue(prog, cur); root != nil {
		if p, ok := ssa.ToParameter(root); ok && p != nil {
			name := p.GetName()
			if name == "frame" || name == "entry_rsp" || name == "entry_rbp" ||
				name == "entry_esp" || name == "entry_ebp" || name == "entry_sp" ||
				name == "entry_fp" || name == "entry_x29" || name == "entry_r11" {
				return total, true
			}
		}
	}
	return 0, false
}

func frameSpanOverlaps(spans []frameSpan, start, end int64) bool {
	for _, s := range spans {
		if s.start < end && start < s.end {
			return true
		}
	}
	return false
}

// collectCallInitializedFrameOffsets finds negative frame offsets whose address
// is passed as an argument to a call (e.g. memset/fgets/recv/scanf(&x)), so
// callee-initialized stack buffers are not falsely flagged as uninitialized.
func collectCallInitializedFrameOffsets(prog *ssa.Program) map[int64][]int64 {
	out := make(map[int64][]int64)
	for _, inst := range ssa.MatchInstructionByOpcodes(context.Background(), prog, ssa.SSAOpcodeCall) {
		call, ok := ssa.ToCall(resolveInstruction(inst))
		if !ok || call == nil {
			continue
		}
		fn := call.GetFunc()
		if fn == nil || fn.GetId() <= 0 {
			continue
		}
		for _, aid := range call.Args {
			if off, ok := resolveNegativeFrameOffset(prog, aid); ok {
				out[fn.GetId()] = append(out[fn.GetId()], off)
			}
		}
	}
	return out
}

func frameOffsetCoveredByCall(offsets []int64, targetOff int64) bool {
	for _, baseOff := range offsets {
		if baseOff <= targetOff && targetOff < 0 {
			return true
		}
	}
	return false
}

// isStackCanaryCheck skips loads whose only consumer is a stack-protector
// check (__stack_chk_fail).
func isStackCanaryCheck(v ssa.Value) bool {
	if v == nil {
		return false
	}
	users := v.GetUsers()
	if len(users) == 0 {
		return false
	}
	for _, u := range users {
		if u == nil {
			continue
		}
		name := u.GetName()
		if name == "__stack_chk_fail" || name == "__security_check_cookie" {
			return true
		}
	}
	return false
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
