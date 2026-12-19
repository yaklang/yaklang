package pass

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// CleanRuntimeCFG removes compiler runtime scaffolding that obscures real
// control flow in lifted binaries:
//  1. Truncates bogus fallthrough edges emitted after known noreturn calls
//     (such as Go's runtime.panicIndex / os.Exit or C's abort / __stack_chk_fail)
//     when linear block splitting leaves a jump into the next stub.
//  2. Removes Go's entry stack-overflow check (cmp rsp, [g+0x10]; jbe morestack
//     and the trailing call runtime.morestack* -> jump entry back-edge) so the
//     function body does not appear wrapped inside a spurious while loop.
func CleanRuntimeCFG(function *core.Function, facts core.ArchFacts) int {
	if function == nil || len(function.Blocks) == 0 {
		return 0
	}
	changed := terminateNoreturnCalls(function)
	removedMorestack := removeGoMorestack(function, facts)
	if removedMorestack > 0 {
		DropDeadFlags(function, facts)
		changed += removedMorestack
	}
	return changed
}

// IsGoMorestackSymbol reports whether symbol names one of Go's stack-split
// runtime helpers inserted at function entry.
func IsGoMorestackSymbol(symbol string) bool {
	norm := normalizeRuntimeSymbol(symbol)
	switch norm {
	case "runtime.morestack", "runtime.morestack_noctxt", "runtime.morestackc":
		return true
	default:
		return strings.HasPrefix(norm, "runtime.morestack_")
	}
}

// IsNoreturnSymbol reports whether symbol names a well-known non-returning
// panic/exit/abort runtime routine.
func IsNoreturnSymbol(symbol string) bool {
	norm := normalizeRuntimeSymbol(symbol)
	switch norm {
	case "os.Exit", "syscall.Exit",
		"runtime.gopanic", "runtime.throw", "runtime.fatalthrow",
		"runtime.badmorestackg0", "runtime.badmorestackgsignal",
		"exit", "_exit", "_Exit", "quick_exit", "abort", "_abort",
		"ExitProcess", "ExitThread", "FatalAppExitA", "FatalAppExitW",
		"_amsg_exit", "__fastfail", "__report_gsfailure",
		"__assert_fail", "__assert_rtn", "__assert_perror_fail", "_assert", "_wassert",
		"__stack_chk_fail", "__stack_chk_fail_local",
		"__chk_fail", "__fortify_fail", "__cxa_throw", "__cxa_rethrow",
		"_Unwind_Resume", "rust_begin_unwind", "std::process::exit",
		"thrd_exit", "pthread_exit":
		return true
	}
	if strings.HasPrefix(norm, "runtime.panic") ||
		strings.HasPrefix(norm, "runtime.fatal") ||
		strings.HasPrefix(norm, "core::panicking::panic") ||
		strings.HasPrefix(norm, "std::rt::begin_panic") {
		return true
	}
	return false
}

func normalizeRuntimeSymbol(symbol string) string {
	s := strings.TrimSpace(symbol)
	if s == "" {
		return ""
	}
	s = strings.TrimSuffix(s, "@plt")
	s = strings.TrimSuffix(s, ".abi0")
	s = strings.TrimSuffix(s, ".abiinternal")
	return s
}

func terminateNoreturnCalls(function *core.Function) int {
	trimmed := 0
	for blockIndex := range function.Blocks {
		block := &function.Blocks[blockIndex]
		for instIndex := range block.Instructions {
			inst := &block.Instructions[instIndex]
			if inst.Kind != core.OpCall || len(inst.Operands) == 0 || inst.Operands[0].Kind != core.OperandSymbol {
				continue
			}
			if !IsNoreturnSymbol(inst.Operands[0].Name) {
				continue
			}
			if instIndex+1 < len(block.Instructions) {
				trimmed += len(block.Instructions) - (instIndex + 1)
				block.Instructions = block.Instructions[:instIndex+1]
			}
			break
		}
	}
	return trimmed
}

func removeGoMorestack(function *core.Function, facts core.ArchFacts) int {
	if len(function.Blocks) < 2 || IsGoMorestackSymbol(function.Name) {
		return 0
	}
	entryID := function.Blocks[0].ID
	altEntryID := core.BlockID(0)
	if len(function.Blocks[0].Instructions) == 1 &&
		function.Blocks[0].Instructions[0].Kind == core.OpJump &&
		len(function.Blocks[0].Instructions[0].Targets) == 1 {
		altEntryID = function.Blocks[0].Instructions[0].Targets[0]
	}

	blockByID := make(map[core.BlockID]int, len(function.Blocks))
	for i, b := range function.Blocks {
		blockByID[b.ID] = i
	}

	morestackBlocks := make(map[core.BlockID]bool)
	for i := 1; i < len(function.Blocks); i++ {
		if isMorestackTailBlock(function.Blocks[i], entryID, altEntryID) {
			morestackBlocks[function.Blocks[i].ID] = true
		}
	}
	if len(morestackBlocks) == 0 {
		return 0
	}

	rewritten := 0
	for guardIdx := 0; guardIdx < 2 && guardIdx < len(function.Blocks); guardIdx++ {
		guard := &function.Blocks[guardIdx]
		if len(guard.Instructions) == 0 {
			continue
		}
		last := &guard.Instructions[len(guard.Instructions)-1]
		if last.Kind != core.OpBranch || last.HasNonLocalBranchSlot() || len(last.Targets) != 2 {
			continue
		}
		t0IsMorestack := reachesOnlyMorestack(last.Targets[0], blockByID, function.Blocks, morestackBlocks)
		t1IsMorestack := reachesOnlyMorestack(last.Targets[1], blockByID, function.Blocks, morestackBlocks)
		if t0IsMorestack == t1IsMorestack {
			continue
		}
		keepTarget := last.Targets[1]
		if t1IsMorestack {
			keepTarget = last.Targets[0]
		}
		last.Kind = core.OpJump
		last.Operands = nil
		last.Targets = []core.BlockID{keepTarget}
		last.BranchSlots = nil
		last.Effects &^= core.EffectUnknown
		rewritten++

		pruneDeadGuardInstructions(function, guardIdx, facts)
		break
	}

	if rewritten == 0 {
		return 0
	}
	DropUnreachable(function)
	return rewritten
}

func isMorestackTailBlock(block core.Block, entryID, altEntryID core.BlockID) bool {
	if len(block.Instructions) == 0 {
		return false
	}
	last := block.Instructions[len(block.Instructions)-1]
	if last.Kind != core.OpJump || len(last.Targets) != 1 {
		return false
	}
	target := last.Targets[0]
	if target != entryID && (altEntryID == 0 || target != altEntryID) {
		return false
	}
	seenMorestack := false
	for i := 0; i < len(block.Instructions)-1; i++ {
		inst := block.Instructions[i]
		switch inst.Kind {
		case core.OpCall:
			if len(inst.Operands) == 0 || inst.Operands[0].Kind != core.OperandSymbol || !IsGoMorestackSymbol(inst.Operands[0].Name) {
				return false
			}
			seenMorestack = true
		case core.OpBranch, core.OpSwitch, core.OpReturn, core.OpTrap, core.OpJump:
			return false
		}
	}
	return seenMorestack
}

func reachesOnlyMorestack(start core.BlockID, blockByID map[core.BlockID]int, blocks []core.Block, morestackBlocks map[core.BlockID]bool) bool {
	cur := start
	for hop := 0; hop < 3; hop++ {
		if morestackBlocks[cur] {
			return true
		}
		idx, ok := blockByID[cur]
		if !ok {
			return false
		}
		b := blocks[idx]
		if len(b.Instructions) == 1 && b.Instructions[0].Kind == core.OpJump && len(b.Instructions[0].Targets) == 1 {
			cur = b.Instructions[0].Targets[0]
			continue
		}
		return false
	}
	return false
}

// pruneDeadGuardInstructions sweeps dead value-producing instructions (and the
// unused flag/stack-guard Load) backward inside guardBlock after removing the
// morestack branch.
func pruneDeadGuardInstructions(function *core.Function, guardIdx int, facts core.ArchFacts) {
	guard := &function.Blocks[guardIdx]
	maxVal := core.ValueID(0)
	totalInsts := 0
	for bi := range function.Blocks {
		totalInsts += len(function.Blocks[bi].Instructions)
		for _, inst := range function.Blocks[bi].Instructions {
			for _, res := range inst.Results {
				if res.ID > maxVal {
					maxVal = res.ID
				}
			}
			for _, op := range inst.Operands {
				if op.Kind == core.OperandValue && op.Value > maxVal {
					maxVal = op.Value
				}
			}
		}
	}
	uses := newValueUseCounter(maxVal, totalInsts)
	for bi := range function.Blocks {
		for _, inst := range function.Blocks[bi].Instructions {
			for _, op := range inst.Operands {
				if op.Kind == core.OperandValue && op.Value > 0 && op.Value <= maxVal {
					uses.inc(op.Value)
				}
			}
		}
	}

	flagsName := strings.ToLower(strings.TrimSpace(facts.Registers.Flags))
	isFlags := func(name string) bool {
		lower := strings.ToLower(strings.TrimSpace(name))
		if lower == "" {
			return false
		}
		if flagsName != "" && lower == flagsName {
			return true
		}
		if facts.Registers.Naming == core.RegisterNamingX86 {
			return lower == "rflags" || lower == "eflags" || lower == "flags"
		}
		return false
	}

	removed := make([]bool, len(guard.Instructions))
	for j := len(guard.Instructions) - 1; j >= 0; j-- {
		inst := guard.Instructions[j]
		drop := false
		if inst.Kind == core.OpWriteRegister && len(inst.Operands) >= 2 && inst.Operands[0].Kind == core.OperandRegister && isFlags(inst.Operands[0].Name) {
			drop = true
		} else if len(inst.Results) == 1 && isPrunableGuardDef(inst.Kind) {
			id := inst.Results[0].ID
			if id == 0 || (id <= maxVal && uses.get(id) == 0) {
				drop = true
			}
		}
		if !drop {
			continue
		}
		removed[j] = true
		for _, op := range inst.Operands {
			if op.Kind == core.OperandValue && op.Value > 0 && op.Value <= maxVal {
				uses.dec(op.Value)
			}
		}
	}
	kept := guard.Instructions[:0]
	for j, inst := range guard.Instructions {
		if !removed[j] {
			kept = append(kept, inst)
		}
	}
	guard.Instructions = kept
}

func isPrunableGuardDef(kind core.Opcode) bool {
	switch kind {
	case core.OpReadRegister, core.OpCopy, core.OpConstant,
		core.OpAdd, core.OpSub, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate,
		core.OpLoad, core.OpIntrinsic, core.OpEqual, core.OpULess, core.OpSLess:
		return true
	default:
		return false
	}
}
