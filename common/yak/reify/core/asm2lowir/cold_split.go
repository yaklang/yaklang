package asm2lowir

import (
	"context"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

const maxMergedColdFragments = 16

// artifactNoReturnTargets returns a set of code addresses corresponding to
// well-known noreturn runtime functions (longjmp, abort, exit, __cxa_throw,
// _Unwind_Resume, etc.). Architecture parsers use this to avoid emitting bogus
// fallthrough edges from noreturn call sites into trailing data or cold blocks.
func artifactNoReturnTargets(artifact *core.Artifact) map[uint64]bool {
	if artifact == nil || artifact.Image == nil || len(artifact.Image.Symbols) == 0 {
		return nil
	}
	var result map[uint64]bool
	for _, s := range artifact.Image.Symbols {
		if s.Address == 0 || !isKnownNoReturnName(s.Name) {
			continue
		}
		if result == nil {
			result = make(map[uint64]bool, 16)
		}
		result[s.Address] = true
	}
	return result
}

func isKnownNoReturnName(name string) bool {
	if name == "" {
		return false
	}
	if at := strings.IndexByte(name, '@'); at >= 0 {
		name = name[:at]
	}
	name = strings.TrimSuffix(name, ".plt")
	name = strings.TrimPrefix(name, "__imp_")
	if strings.HasPrefix(name, "imp.") {
		name = strings.TrimPrefix(name, "imp.")
	}
	switch name {
	case "abort", "_abort",
		"exit", "_exit", "_Exit", "quick_exit",
		"ExitProcess", "ExitThread", "FatalAppExitA", "FatalAppExitW",
		"_amsg_exit", "__fastfail", "__report_gsfailure",
		"longjmp", "_longjmp", "siglongjmp", "__longjmp_chk", "__siglongjmp",
		"__stack_chk_fail", "__stack_chk_fail_local",
		"__assert_fail", "__assert_rtn", "__assert_perror_fail", "_assert", "_wassert",
		"__chk_fail", "__fortify_fail",
		"__cxa_throw", "__cxa_rethrow", "__cxa_call_unexpected",
		"_Unwind_Resume", "_Unwind_Resume_or_Rethrow",
		"_ZSt9terminatev", "__cxa_pure_virtual",
		"err", "errx", "verr", "verrx",
		"thrd_exit", "pthread_exit":
		return true
	}
	return false
}

func isStubSectionName(secName string) bool {
	lower := strings.ToLower(secName)
	if strings.HasPrefix(lower, ".plt") || lower == ".iplt" || strings.HasSuffix(lower, ".stubs") {
		return true
	}
	base := lower
	if comma := strings.LastIndexByte(lower, ','); comma >= 0 {
		base = lower[comma+1:]
	}
	return base == "__stubs" ||
		base == "__auth_stubs" ||
		base == "__objc_stubs" ||
		strings.HasPrefix(base, "__symbol_stub") ||
		strings.HasPrefix(base, "__picsymbolstub")
}

func isPLTTarget(artifact *core.Artifact, address uint64) bool {
	if artifact == nil || artifact.Hints == nil || len(artifact.Hints.PLTTargets) == 0 {
		return false
	}
	for _, entry := range artifact.Hints.PLTTargets {
		if entry.Address == address {
			return true
		}
	}
	return false
}

// mergeColdFragments resolves cross-section or split cold branches (such as GCC
// `-freorder-blocks-and-partition` `.text.unlikely` / `foo.cold` fragments) by
// decoding the cold target blocks and merging them directly into the parent
// function's LowIR CFG. It also handles back-edges from cold fragments into the
// hot function region.
func mergeColdFragments(
	ctx context.Context,
	artifact *core.Artifact,
	config Config,
	boundaries []core.FunctionBoundary,
	boundary core.FunctionBoundary,
	hotRegion core.Region,
	parsed *core.ParseResult,
	noReturnTargets map[uint64]bool,
	extraHotEntries []uint64,
	extraColdTargets []uint64,
	ehIdx *artifactEHIndex,
	ehRegions []core.ExceptionRegion,
) (*core.ParseResult, []uint64, []core.ExceptionRegion, bool) {
	if artifact == nil || artifact.Parser == nil || parsed == nil || parsed.IR == nil || len(parsed.IR.Functions) == 0 {
		return parsed, extraHotEntries, ehRegions, false
	}
	fn := &parsed.IR.Functions[0]
	if len(fn.Blocks) == 0 {
		return parsed, extraHotEntries, ehRegions, false
	}

	hotStart := hotRegion.Address
	hotEnd := hotRegion.Address + hotRegion.Size
	hotSectionName := ""
	if artifact.Image != nil {
		if sec, ok := artifact.Image.SectionAt(hotStart); ok {
			hotSectionName = sec.Name
		}
	}

	blockByAddr := make(map[uint64]core.BlockID, len(fn.Blocks)+8)
	var maxBlockID core.BlockID
	var maxValueID core.ValueID
	for _, blk := range fn.Blocks {
		if blk.ID > maxBlockID {
			maxBlockID = blk.ID
		}
		if blk.Address != 0 {
			blockByAddr[blk.Address] = blk.ID
		}
		for _, ins := range blk.Instructions {
			for _, res := range ins.Results {
				if res.ID > maxValueID {
					maxValueID = res.ID
				}
			}
		}
	}

	readTargetConst := func(op core.Operand) (uint64, bool) {
		if op.Kind != core.OperandConstant || len(op.Literal) == 0 {
			return 0, false
		}
		v, err := core.ReadLiteral(op.Literal, op.Type.Bits)
		if err != nil {
			return 0, false
		}
		return v, true
	}

	collectOutward := func(blocks []core.Block) []outwardEdge {
		var edges []outwardEdge
		for _, blk := range blocks {
			for _, ins := range blk.Instructions {
				switch ins.Kind {
				case core.OpBranch:
					slots := ins.ResolveBranchSlots()
					for _, slot := range slots {
						if slot.Kind == core.BranchSlotExternal && slot.Address != 0 {
							edges = append(edges, outwardEdge{target: slot.Address, conditional: true})
						}
					}
				case core.OpJump:
					if len(ins.Targets) == 0 && len(ins.Operands) == 1 {
						if addr, ok := readTargetConst(ins.Operands[0]); ok && addr != 0 {
							edges = append(edges, outwardEdge{target: addr, conditional: false})
						}
					}
				}
			}
		}
		return edges
	}

	isColdFragmentTarget := func(edge outwardEdge) bool {
		target := edge.target
		if target == 0 || blockByAddr[target] != 0 {
			return false
		}
		if target >= hotStart && target < hotEnd {
			return false
		}
		if _, err := artifact.ExecutableRegionAt(target, 1); err != nil {
			return false
		}
		// Never inline PLT thunks or external stubs (ELF .plt*, Mach-O __stubs/__auth_stubs) as cold fragments.
		if isPLTTarget(artifact, target) {
			return false
		}
		targetSecName := ""
		if artifact.Image != nil {
			if sec, ok := artifact.Image.SectionAt(target); ok {
				targetSecName = strings.ToLower(sec.Name)
				if isStubSectionName(targetSecName) {
					return false
				}
			}
		}
		// Conditional branches (Jcc) in ELF/PE are intra-function cold/split branches.
		if edge.conditional {
			return true
		}
		// Unconditional jumps into `.text.unlikely` / `.text.cold` or `fn.cold*` symbols.
		if isColdSectionName(targetSecName) {
			return true
		}
		if isColdSplitSymbol(artifact, boundary.Name, target) {
			return true
		}
		// Unconditional jump to a non-section-same executable target that is NOT
		// another independent trusted function start.
		if targetSecName != "" && !strings.EqualFold(targetSecName, hotSectionName) && !isTrustedBoundaryStart(artifact, boundaries, target) {
			return true
		}
		return false
	}

	type ehKey struct{ start, end, lp uint64 }
	seenEH := make(map[ehKey]bool, len(ehRegions))
	for _, er := range ehRegions {
		seenEH[ehKey{er.Start, er.End, er.LandingPad}] = true
	}
	mergedTargets := make(map[uint64]bool)
	extraHotSet := make(map[uint64]bool, len(extraHotEntries))
	for _, e := range extraHotEntries {
		extraHotSet[e] = true
	}
	var newHotEntries []uint64

	queue := collectOutward(fn.Blocks)
	for _, ct := range extraColdTargets {
		if ct != 0 {
			queue = append(queue, outwardEdge{target: ct, conditional: true})
		}
	}
	mergedCount := 0
	for head := 0; head < len(queue) && mergedCount < maxMergedColdFragments; head++ {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		edge := queue[head]
		target := edge.target
		if mergedTargets[target] || !isColdFragmentTarget(edge) {
			continue
		}
		coldRegion, ok := coldFragmentRegion(artifact, boundaries, boundary.Name, target)
		if !ok || coldRegion.Size == 0 {
			continue
		}
		coldEH, _ := resolveFunctionExceptions(artifact, ehIdx, coldRegion.Address)
		var coldExtraEntries []uint64
		if len(coldEH) > 0 {
			seenColdEntry := make(map[uint64]bool, len(coldEH))
			for _, er := range coldEH {
				k := ehKey{er.Start, er.End, er.LandingPad}
				if !seenEH[k] {
					seenEH[k] = true
					ehRegions = append(ehRegions, er)
				}
				if er.LandingPad == 0 {
					continue
				}
				if er.LandingPad >= coldRegion.Address && er.LandingPad < coldRegion.Address+coldRegion.Size {
					if !seenColdEntry[er.LandingPad] {
						seenColdEntry[er.LandingPad] = true
						coldExtraEntries = append(coldExtraEntries, er.LandingPad)
					}
				} else if er.LandingPad >= hotStart && er.LandingPad < hotEnd {
					if blockByAddr[er.LandingPad] == 0 && !extraHotSet[er.LandingPad] {
						extraHotSet[er.LandingPad] = true
						newHotEntries = append(newHotEntries, er.LandingPad)
					}
				} else {
					queue = append(queue, outwardEdge{target: er.LandingPad, conditional: true})
				}
			}
		}
		coldReader, err := artifact.RegionReader(coldRegion)
		if err != nil {
			continue
		}
		coldParsed, err := parseFunctionSafely(ctx, artifact.Parser, core.ParseRequest{
			Target:            targetForBoundary(artifact.Target, boundary),
			Address:           coldRegion.Address,
			Reader:            coldReader,
			Syntax:            config.Syntax,
			WithAssembly:      config.WithAssembly,
			Relocations:       regionRelocations(artifact, coldRegion),
			LookupRelocations: artifactRelocationLookup(artifact),
			ReadMemory:        artifactMemoryReader(artifact),
			RawIndirectJumps:  config.RawIndirectJumps,
			ExtraEntries:      coldExtraEntries,
			NoReturnTargets:   noReturnTargets,
		})
		if err != nil || coldParsed == nil || coldParsed.IR == nil || len(coldParsed.IR.Functions) == 0 {
			continue
		}
		coldFn := &coldParsed.IR.Functions[0]
		if len(coldFn.Blocks) == 0 {
			continue
		}
		mergedTargets[target] = true
		mergedCount++

		// Annotate source bytes of cold blocks against their own section reader.
		annotateInstructionSource(coldFn, coldReader, coldRegion, config.SkipInstructionBytes)

		// Remap BlockIDs and ValueIDs so they don't collide with fn.
		// If a cold block's address is already present in blockByAddr, alias
		// its local BlockID directly to the existing block so edges inside the
		// cold fragment never dangle at a skipped ID.
		valueOffset := maxValueID
		localBlockMap := make(map[core.BlockID]core.BlockID, len(coldFn.Blocks))
		for i := range coldFn.Blocks {
			blk := coldFn.Blocks[i]
			if blk.Address != 0 {
				if existing := blockByAddr[blk.Address]; existing != 0 {
					localBlockMap[blk.ID] = existing
					continue
				}
			}
			maxBlockID++
			localBlockMap[blk.ID] = maxBlockID
		}
		remapped := make([]core.Block, 0, len(coldFn.Blocks))
		for _, blk := range coldFn.Blocks {
			if blk.Address != 0 && blockByAddr[blk.Address] != 0 {
				continue
			}
			newBlk := core.Block{
				ID:           localBlockMap[blk.ID],
				Address:      blk.Address,
				Instructions: make([]core.Instruction, len(blk.Instructions)),
			}
			for j, ins := range blk.Instructions {
				newIns := ins
				if len(ins.Results) > 0 {
					newIns.Results = make([]core.Value, len(ins.Results))
					for k, res := range ins.Results {
						res.ID += valueOffset
						if res.ID > maxValueID {
							maxValueID = res.ID
						}
						newIns.Results[k] = res
					}
				}
				if len(ins.Operands) > 0 {
					newIns.Operands = make([]core.Operand, len(ins.Operands))
					for k, op := range ins.Operands {
						if op.Kind == core.OperandValue && op.Value != 0 {
							op.Value += valueOffset
						}
						newIns.Operands[k] = op
					}
				}
				if len(ins.Targets) > 0 {
					newIns.Targets = make([]core.BlockID, len(ins.Targets))
					for k, tid := range ins.Targets {
						if mapped, okMap := localBlockMap[tid]; okMap {
							newIns.Targets[k] = mapped
						} else {
							newIns.Targets[k] = tid
						}
					}
				}
				if len(ins.BranchSlots) > 0 {
					newIns.BranchSlots = make([]core.BranchSlot, len(ins.BranchSlots))
					for k, slot := range ins.BranchSlots {
						if slot.Kind == core.BranchSlotLocal {
							if mapped, okMap := localBlockMap[slot.Block]; okMap {
								slot.Block = mapped
							}
						}
						newIns.BranchSlots[k] = slot
					}
					if newIns.Kind == core.OpBranch && len(newIns.BranchSlots) >= 2 {
						newIns.SetBranchSlots(newIns.BranchSlots[0], newIns.BranchSlots[1])
					}
				}
				newBlk.Instructions[j] = newIns
			}
			if newBlk.Address != 0 {
				blockByAddr[newBlk.Address] = newBlk.ID
			}
			remapped = append(remapped, newBlk)
		}
		fn.Blocks = append(fn.Blocks, remapped...)
		fn.MachineInstructions += coldFn.MachineInstructions

		// Check newly merged cold blocks for further cold fragments OR back-edges
		// into the middle of the hot region that are not yet block leaders.
		for _, edge2 := range collectOutward(remapped) {
			if edge2.target >= hotStart && edge2.target < hotEnd {
				if blockByAddr[edge2.target] == 0 && !extraHotSet[edge2.target] {
					extraHotSet[edge2.target] = true
					newHotEntries = append(newHotEntries, edge2.target)
				}
				continue
			}
			queue = append(queue, edge2)
		}
	}

	if len(newHotEntries) > 0 {
		// Caller should re-parse hot region with these extra block leaders and re-merge.
		return parsed, append(extraHotEntries, newHotEntries...), ehRegions, true
	}

	if mergedCount == 0 {
		return parsed, extraHotEntries, ehRegions, false
	}

	// Rewrite outward OpBranch and OpJump instructions whose targets are now in blockByAddr.
	for bi := range fn.Blocks {
		insts := fn.Blocks[bi].Instructions
		for ii := range insts {
			ins := &insts[ii]
			switch ins.Kind {
			case core.OpBranch:
				slots := ins.ResolveBranchSlots()
				changed := false
				for si := range slots {
					if slots[si].Kind == core.BranchSlotExternal && slots[si].Address != 0 {
						if bid, okBlock := blockByAddr[slots[si].Address]; okBlock {
							slots[si] = core.LocalBranchSlot(bid)
							changed = true
						}
					}
				}
				if changed {
					if len(ins.Operands) > 1 {
						ins.Operands = ins.Operands[:1]
					}
					ins.SetBranchSlots(slots[0], slots[1])
				}
			case core.OpJump:
				if len(ins.Targets) == 0 && len(ins.Operands) == 1 {
					if target, ok := readTargetConst(ins.Operands[0]); ok {
						if bid, okBlock := blockByAddr[target]; okBlock {
							ins.Operands = nil
							ins.Targets = []core.BlockID{bid}
							ins.Effects = core.EffectNone
						}
					}
				}
			}
		}
	}
	return parsed, extraHotEntries, ehRegions, false
}

type outwardEdge struct {
	target      uint64
	conditional bool
}

func containsBlockID(list []core.BlockID, id core.BlockID) bool {
	for _, item := range list {
		if item == id {
			return true
		}
	}
	return false
}

func isColdSectionName(lower string) bool {
	return strings.Contains(lower, ".unlikely") ||
		strings.Contains(lower, ".cold") ||
		strings.Contains(lower, ".text.exit")
}

func isColdSplitSymbol(artifact *core.Artifact, parentName string, address uint64) bool {
	if artifact == nil || artifact.Image == nil || parentName == "" {
		return false
	}
	for _, s := range artifact.Image.SymbolsAt(address) {
		if s.Kind != sym.SymbolFunction || s.Imported {
			continue
		}
		if strings.HasPrefix(s.Name, parentName+".cold") || strings.HasPrefix(s.Name, parentName+".part") {
			return true
		}
	}
	return false
}

func coldFragmentRegion(artifact *core.Artifact, boundaries []core.FunctionBoundary, parentName string, target uint64) (core.Region, bool) {
	if artifact == nil || artifact.Hints == nil {
		return core.Region{}, false
	}
	var execSec *core.Region
	for i := range artifact.Hints.ExecSections {
		sec := &artifact.Hints.ExecSections[i]
		if target >= sec.Address && target < sec.Address+sec.Size {
			execSec = sec
			break
		}
	}
	if execSec == nil {
		return core.Region{}, false
	}
	secEnd := execSec.Address + execSec.Size
	end := secEnd
	// If there is an exact symbol/boundary at target with a non-zero size, honor
	// it as a lower bound (but cap by next trusted boundary or section end).
	if artifact.Image != nil {
		for _, s := range artifact.Image.SymbolsAt(target) {
			if s.Kind == sym.SymbolFunction && !s.Imported && s.Size > 0 && target+s.Size <= secEnd {
				end = target + s.Size
				break
			}
		}
	}
	if end == secEnd {
		for _, b := range boundaries {
			if b.Address > target && b.Address < end && b.Confidence == core.BoundaryTrusted {
				if !isColdSplitSymbol(artifact, parentName, b.Address) {
					end = b.Address
					break
				}
			}
		}
	}
	if end <= target {
		return core.Region{}, false
	}
	size := end - target
	if size > maxSelectedFunctionBytes {
		size = maxSelectedFunctionBytes
	}
	return core.Region{
		Address: target,
		Offset:  execSec.Offset + (target - execSec.Address),
		Size:    size,
	}, true
}
