package ssaapi

import (
	"context"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// cfgGuardLimits lets one CFG guard scan honor the rule deadline and the
// per-rule work budget. Before this, guard analysis ran to completion
// regardless of either: one large function could outlive the rule timeout and
// exhaust the process memory before the scan could react.
type cfgGuardLimits struct {
	ctx    context.Context
	budget *sfvm.RuleWorkBudget
}

func newCfgGuardLimits(ctx context.Context, budget *sfvm.RuleWorkBudget) *cfgGuardLimits {
	if ctx == nil && budget == nil {
		return nil
	}
	return &cfgGuardLimits{ctx: ctx, budget: budget}
}

func frameCfgGuardLimits(frame *sfvm.SFFrame) *cfgGuardLimits {
	if frame == nil {
		return nil
	}
	return newCfgGuardLimits(frame.GetContext(), frame.GetConfig().GetWorkBudget())
}

// bail reports whether the caller must stop scanning. When the budget is
// exceeded RuleWorkBudget cancels the rule context itself, so returning a
// partial guard list is enough: the VM's next budget check bails the rule.
func (l *cfgGuardLimits) bail() bool {
	if l == nil {
		return false
	}
	if l.ctx != nil {
		select {
		case <-l.ctx.Done():
			return true
		default:
		}
	}
	if l.budget != nil && l.budget.EnterWork() {
		return true
	}
	return false
}

// bailFunc returns a nil-safe callback for helpers that cannot depend on
// cfgGuardLimits directly.
func (l *cfgGuardLimits) bailFunc() func() bool {
	if l == nil {
		return nil
	}
	return l.bail
}

func getFunctionByID(p *Program, funcID int64) (*ssa.Function, error) {
	if p == nil || p.Program == nil || funcID <= 0 {
		return nil, utils.Error("invalid program/function")
	}
	ins, ok := p.Program.GetInstructionById(funcID)
	if !ok || ins == nil {
		return nil, utils.Errorf("function id %d not found", funcID)
	}
	fn, ok := ssa.ToFunction(ins)
	if !ok || fn == nil {
		return nil, utils.Errorf("instruction %d is not a function", funcID)
	}
	return fn, nil
}

func getBlockByID(fn *ssa.Function, blockID int64) (*ssa.BasicBlock, error) {
	if fn == nil || blockID <= 0 {
		return nil, utils.Error("invalid function/block")
	}
	b, ok := fn.GetBasicBlockByID(blockID)
	if !ok || b == nil {
		return nil, utils.Errorf("block id %d not found", blockID)
	}
	return b, nil
}

// isExitLikeBlock reports whether a basic block should be treated as a function-exit terminator
// for stage-1/2 CFG queries. This is intentionally conservative.
func isExitLikeBlock(fn *ssa.Function, blockID int64) bool {
	if fn == nil || blockID <= 0 {
		return false
	}
	blk, ok := fn.GetBasicBlockByID(blockID)
	if !ok || blk == nil {
		return false
	}
	if fn.ExitBlock > 0 && blockID == fn.ExitBlock {
		return true
	}
	// No successors usually means return-like termination in Yak SSA CFG.
	if len(blk.Succs) == 0 {
		return true
	}
	// Explicit return (Yak lowering may not place Return as the sole LastInst).
	if last := blk.LastInst(); last != nil {
		if _, ok := ssa.ToReturn(last); ok {
			return true
		}
	}
	for _, iid := range blk.Insts {
		ins, ok := blk.GetInstructionById(iid)
		if !ok || ins == nil {
			continue
		}
		if _, ok := ssa.ToReturn(ins); ok {
			return true
		}
	}
	// Straight-line lowering: jump / fall-through to the unique exit block.
	if fn.ExitBlock > 0 && len(blk.Succs) == 1 && blk.Succs[0] == fn.ExitBlock {
		return true
	}
	if last := blk.LastInst(); last != nil {
		if j, ok := ssa.ToJump(last); ok && j != nil && fn.ExitBlock > 0 && j.To == fn.ExitBlock {
			return true
		}
	}
	return false
}

// cfgGuardsLoopLatchFromLoop returns the latch block id for a for-loop (body fall-through target),
// used to recognize continue (jump-to-latch) vs break (jump-to-loop.Exit).
func cfgGuardsLoopLatchFromLoop(fn *ssa.Function, l *ssa.Loop) int64 {
	if fn == nil || l == nil {
		return 0
	}
	body, ok := fn.GetBasicBlockByID(l.Body)
	if !ok || body == nil {
		return 0
	}
	for _, s := range body.Succs {
		if s > 0 && s != l.Exit {
			return s
		}
	}
	return 0
}

// cfgGuardsLoopBreakContinueTargets collects Loop.Exit (break) and latch (continue) block ids.
func cfgGuardsLoopBreakContinueTargets(fn *ssa.Function) (loopExits, loopLatches map[int64]struct{}) {
	loopExits, loopLatches, _ = cfgGuardsLoopBreakContinueTargetsChecked(fn, nil)
	return loopExits, loopLatches
}

// cfgGuardsLoopBreakContinueTargetsChecked is the scan behind
// cfgGuardsLoopBreakContinueTargets. The boolean is false when limits stopped
// the scan before every block was inspected, so a cached caller must not
// publish the partial result.
func cfgGuardsLoopBreakContinueTargetsChecked(fn *ssa.Function, limits *cfgGuardLimits) (loopExits, loopLatches map[int64]struct{}, complete bool) {
	loopExits = make(map[int64]struct{})
	loopLatches = make(map[int64]struct{})
	if fn == nil {
		return loopExits, loopLatches, true
	}
	for i, bid := range fn.Blocks {
		if limits != nil && i%64 == 0 && limits.bail() {
			return loopExits, loopLatches, false
		}
		b, ok := fn.GetBasicBlockByID(bid)
		if !ok || b == nil {
			continue
		}
		// Name-based (Yak for: addToBlocks renames to "loop.exit-N" / "loop.latch-N").
		if n := b.GetName(); n != "" {
			if strings.Contains(n, ssa.LoopExit) {
				loopExits[bid] = struct{}{}
			}
			if strings.Contains(n, ssa.LoopLatch) {
				loopLatches[bid] = struct{}{}
			}
		}
		for _, iid := range b.Insts {
			ins, ok := b.GetInstructionById(iid)
			if !ok || ins == nil {
				continue
			}
			if lz, ok := ssa.ToLazyInstruction(ins); ok && lz != nil {
				ins = lz.Self()
			}
			loop, ok := ins.(*ssa.Loop)
			if !ok || loop == nil {
				continue
			}
			if loop.Exit > 0 {
				loopExits[loop.Exit] = struct{}{}
			}
			if lid := cfgGuardsLoopLatchFromLoop(fn, loop); lid > 0 {
				loopLatches[lid] = struct{}{}
			}
		}
	}
	return loopExits, loopLatches, true
}

// cfgLoopTargetsCacheKey is the per-function cache identity of the loop
// break/continue classification. The CFG (including Loop instructions) is
// immutable after compilation, so every rule and worker may share one result.
type cfgLoopTargetsCacheKey struct{ funcID int64 }

type cfgLoopTargets struct {
	mu          sync.Mutex
	ready       bool
	loopExits   map[int64]struct{}
	loopLatches map[int64]struct{}
}

// cfgGuardsLoopBreakContinueTargetsCached memoizes the classification on the
// owning SSA program. The scan walks every instruction of the function, and
// cfgGuards ran it again for every guarded value; on a large function that
// repeated IR materialization was a significant part of the per-include cost.
func cfgGuardsLoopBreakContinueTargetsCached(p *Program, fn *ssa.Function, limits *cfgGuardLimits) (loopExits, loopLatches map[int64]struct{}) {
	if fn == nil {
		return map[int64]struct{}{}, map[int64]struct{}{}
	}
	if p == nil || p.Program == nil {
		loopExits, loopLatches, _ = cfgGuardsLoopBreakContinueTargetsChecked(fn, limits)
		return loopExits, loopLatches
	}
	actual, _ := p.Program.AnalysisCache.LoadOrStore(cfgLoopTargetsCacheKey{funcID: fn.GetId()}, &cfgLoopTargets{})
	targets, ok := actual.(*cfgLoopTargets)
	if !ok || targets == nil {
		loopExits, loopLatches, _ = cfgGuardsLoopBreakContinueTargetsChecked(fn, limits)
		return loopExits, loopLatches
	}
	targets.mu.Lock()
	defer targets.mu.Unlock()
	if targets.ready {
		return targets.loopExits, targets.loopLatches
	}
	exits, latches, complete := cfgGuardsLoopBreakContinueTargetsChecked(fn, limits)
	if !complete {
		// A cancelled or over-budget scan must not poison the shared cache for
		// the next rule, which may run with a fresh deadline.
		return exits, latches
	}
	targets.loopExits, targets.loopLatches, targets.ready = exits, latches, true
	return exits, latches
}

// cfgGuardsAbortBranchKindFromRegion classifies abort on a branch that may span several basic blocks
// (e.g. call + return). It BFS-follows same-function successors from branchEntry.
// Priority: Panic → earlyPanic; Return → earlyReturn; break/continue targets → earlyBreak / earlyContinue;
// if nothing explicit is found, falls back to earlyReturn (branch still does not reach sink).
func cfgGuardsAbortBranchKindFromRegion(fn *ssa.Function, branchEntry int64, loopExits, loopLatches map[int64]struct{}, limits *cfgGuardLimits) string {
	if fn == nil || branchEntry <= 0 {
		return GuardKindEarlyReturn
	}
	seen := make(map[int64]struct{})
	q := []int64{branchEntry}
	panicK, retK, breakK, contK := false, false, false, false
	for qi := 0; qi < len(q); qi++ {
		// The branch region is normally a short exit path, but a malformed or
		// very large region must still honor the rule deadline/work budget.
		if limits != nil && qi%64 == 0 && limits.bail() {
			break
		}
		bid := q[qi]
		if _, ok := seen[bid]; ok {
			continue
		}
		seen[bid] = struct{}{}
		blk, ok := fn.GetBasicBlockByID(bid)
		if !ok || blk == nil {
			continue
		}
		for _, iid := range blk.Insts {
			ins, ok := blk.GetInstructionById(iid)
			if !ok || ins == nil {
				continue
			}
			if lz, ok := ssa.ToLazyInstruction(ins); ok && lz != nil {
				ins = lz.Self()
			}
			if ins == nil {
				continue
			}
			if _, ok := ins.(*ssa.Panic); ok {
				panicK = true
			}
			if _, ok := ssa.ToReturn(ins); ok {
				retK = true
			}
		}
		var last ssa.Instruction
		if len(blk.Insts) > 0 {
			last = blk.LastInst()
		}
		stopExpand := false
		if last != nil {
			if lz, ok := ssa.ToLazyInstruction(last); ok && lz != nil {
				last = lz.Self()
			}
			if j, ok := ssa.ToJump(last); ok && j != nil && j.To > 0 {
				if _, ok := loopExits[j.To]; ok {
					breakK = true
					stopExpand = true
				}
				if _, ok := loopLatches[j.To]; ok {
					contK = true
					stopExpand = true
				}
			}
			if _, ok := ssa.ToReturn(last); ok {
				stopExpand = true
			}
		}
		if stopExpand {
			continue
		}
		for _, s := range blk.Succs {
			if s > 0 {
				q = append(q, s)
			}
		}
	}
	if panicK {
		return GuardKindEarlyPanic
	}
	if retK {
		return GuardKindEarlyReturn
	}
	if breakK {
		return GuardKindEarlyBreak
	}
	if contK {
		return GuardKindEarlyContinue
	}
	return GuardKindEarlyReturn
}

// cfgGuardsAbortBranchKind classifies the exiting side of an if/two-way guard for <cfgGuards>.
// Priority: Panic → GuardKindEarlyPanic; Return → GuardKindEarlyReturn; Jump to loop exit/latch
// → GuardKindEarlyBreak / GuardKindEarlyContinue; else GuardKindEarlyReturn.
func cfgGuardsAbortBranchKind(fn *ssa.Function, branchBlockID int64, loopExits, loopLatches map[int64]struct{}) string {
	if fn == nil || branchBlockID <= 0 {
		return GuardKindEarlyReturn
	}
	blk, ok := fn.GetBasicBlockByID(branchBlockID)
	if !ok || blk == nil {
		return GuardKindEarlyReturn
	}
	for _, iid := range blk.Insts {
		ins, ok := blk.GetInstructionById(iid)
		if !ok || ins == nil {
			continue
		}
		if lz, ok := ssa.ToLazyInstruction(ins); ok && lz != nil {
			ins = lz.Self()
		}
		if ins == nil {
			continue
		}
		if _, ok := ins.(*ssa.Panic); ok {
			return GuardKindEarlyPanic
		}
		if _, ok := ssa.ToReturn(ins); ok {
			return GuardKindEarlyReturn
		}
	}
	var last ssa.Instruction
	if len(blk.Insts) > 0 {
		last = blk.LastInst()
	}
	if last != nil {
		if lz, ok := ssa.ToLazyInstruction(last); ok && lz != nil {
			last = lz.Self()
		}
		if j, ok := ssa.ToJump(last); ok && j != nil && j.To > 0 {
			if _, ok := loopExits[j.To]; ok {
				return GuardKindEarlyBreak
			}
			if _, ok := loopLatches[j.To]; ok {
				return GuardKindEarlyContinue
			}
		}
	}
	return GuardKindEarlyReturn
}
