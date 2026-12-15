package ssa

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
)

// isStructuralCFGBlockName reports SSA CFG scaffolding blocks that do not map to
// a single source span. They are often created before the enclosing function has
// a file range (e.g. @main during early PHP compile); missing range here is normal.
func isStructuralCFGBlockName(name string) bool {
	if name == "" || name == "entry" || name == "defer" {
		return true
	}
	for _, prefix := range []string{
		LoopHeader, LoopCondition, LoopBody, LoopExit, LoopLatch,
		IfCondition, IfDone, IfTrue, IfFalse, IfElif,
		TryStart, TryCatch, TryFinally, TryDone,
		SwitchDone, SwitchDefault, SwitchHandler, SwitchBlock,
		LabelBlock, LabelDone,
	} {
		if name == prefix || strings.HasPrefix(name, prefix+"-") {
			return true
		}
	}
	return false
}

func (f *Function) GetDeferBlock() *BasicBlock {
	newDefer := func() *BasicBlock {
		block := f.NewBasicBlockNotAddBlocks("defer")
		f.DeferBlock = block.GetId()
		// TODO: this Scope should be child Scope of other scope in function
		block.SetScope(NewScope(f, f.GetProgram().GetProgramName()))
		return block
	}
	if f.DeferBlock <= 0 {
		return newDefer()
	}
	block, ok := f.GetBasicBlockByID(f.DeferBlock)
	if !ok || block == nil {
		return newDefer()
	}
	return block
}

func (f *Function) NewBasicBlock(name string) *BasicBlock {
	return f.newBasicBlockEx(name, true, false)
}
func (f *Function) NewBasicBlockUnSealed(name string) *BasicBlock {
	return f.newBasicBlockEx(name, false, false)
}

func (f *Function) NewBasicBlockNotAddBlocks(name string) *BasicBlock {
	return f.newBasicBlockEx(name, true, true)
}
func (f *Function) NewBasicBlockNotAddUnSealed(name string) *BasicBlock {
	return f.newBasicBlockEx(name, false, true)
}

func (f *Function) newBasicBlockEx(name string, isSealed bool, nodAddToBlocks bool) *BasicBlock {
	defer f.markPersistenceDirty()
	b := &BasicBlock{
		Preds:   make([]int64, 0),
		Succs:   make([]int64, 0),
		Insts:   make([]int64, 0),
		Phis:    make([]int64, 0),
		Handler: 0,
		finish:  false,
	}
	b.initValue()
	b.SetName(name)
	b.SetFunc(f)
	b.SetBlock(b)
	b.GetProgram().SetVirtualRegister(b)
	if !nodAddToBlocks {
		addToBlocks(b)
	}
	if functionRange := f.GetRange(); functionRange != nil {
		b.SetRange(functionRange)
	} else if isStructuralCFGBlockName(name) {
		log.Debugf("func$%v structural block %q has no function range yet", f.name, name)
	} else {
		log.Warnf("function$%v 's range is nil, missed block range (%v)", f.name, name)
	}
	return b
}

func addToBlocks(block *BasicBlock) {
	f := block.GetFunc()
	defer f.markPersistenceDirty()
	index := len(f.Blocks)

	name := block.GetName()
	if name != "" {
		name = fmt.Sprintf("%s-%d", name, index)
	} else {
		name = fmt.Sprintf("b-%d", index)
	}
	block.SetName(name)

	block.Index = index
	f.Blocks = append(f.Blocks, block.GetId())
}

func (b *BasicBlock) SetScope(s ScopeIF) {
	defer b.markPersistenceDirty()
	// If block already has a scope, check if we need to create a new sub scope
	if b.ScopeTable != nil && !b.scopeRestored {
		// If the scope is already associated with another block, create a new sub scope
		if existingBlock := GetBlockByScope(s); existingBlock != nil && existingBlock != b {
			log.Warnf("block %v already has scope %v, but trying to set scope %v which is associated with block %v, creating new sub scope",
				b.GetName(), b.ScopeTable.GetScopeName(), s.GetScopeName(), existingBlock.GetName())
			// Create a new sub scope to avoid conflict
			s = s.CreateSubScope()
			// Update the block's scope
			b.ScopeTable = s
			s.SetExternInfo("block", b)
			{
				if block := GetBlockByScope(s.GetParent()); block != nil {
					b.Parent = block.GetId()
					block.Child = append(block.Child, b.GetId())
					block.markPersistenceDirty()
				}
			}
			return
		}
		// If the scope is the same or already associated with this block, just return
		if existingBlock := GetBlockByScope(s); existingBlock == b {
			return
		}
		// Otherwise, log error and return
		log.Errorf("block %v already has a scope %v, cannot set scope %v", b.GetName(), b.ScopeTable.GetScopeName(), s.GetScopeName())
		return
	}
	b.scopeRestored = false

	// If the scope is already associated with another block, create a new sub scope
	if existingBlock := GetBlockByScope(s); existingBlock != nil && existingBlock != b {
		log.Warnf("block %v set scope %v, but this scope already has block %v, creating new sub scope", b.GetName(), s.GetScopeName(), existingBlock.GetName())
		// Create a new sub scope to avoid conflict
		s = s.CreateSubScope()
	}

	b.ScopeTable = s
	s.SetExternInfo("block", b)

	{
		if block := GetBlockByScope(s.GetParent()); block != nil {
			b.Parent = block.GetId()
			block.Child = append(block.Child, b.GetId())
			block.markPersistenceDirty()
		}
	}
}

// advanceScope moves the block onto a child shadow scope (used when freezing a
// mid-block snapshot at a throw site) without modifying parent-block topology.
func (b *BasicBlock) advanceScope(s ScopeIF) {
	if b == nil || utils.IsNil(s) {
		return
	}
	b.scopeRestored = false
	b.ScopeTable = s
	s.SetExternInfo("block", b)
}

// restoreScopeIfMissing reconstructs a function-level placeholder scope when a
// BasicBlock has none (e.g. reloaded from DB, or a CFG path reached the block
// before SetScope). The placeholder is marked scopeRestored so SetScope can
// replace it with the real CFG scope later.
func (b *BasicBlock) restoreScopeIfMissing() {
	if b == nil || !utils.IsNil(b.ScopeTable) {
		return
	}
	function := b.GetFunc()
	if function == nil {
		return
	}
	b.ScopeTable = NewScope(function, b.GetProgram().GetProgramName())
	b.scopeRestored = true
}

// HaveSubBlock reports whether sub is b itself or one of its nested blocks by
// walking the Parent chain upward from sub.
//
// Every hop resolves the parent block through the program instruction cache,
// which on a DB-backed scan may not have the block resident. Three guards keep
// the walk well behaved:
//
//   - a parent id equal to b is answered without resolving that block, so a
//     direct child is recognized even when the parent block cannot be loaded,
//   - a repeated block id means the parent chain is cyclic; stop walking
//     instead of spinning forever on a malformed chain,
//   - an unresolvable parent stops the walk with a distinct debug log instead
//     of reusing the "sub is not a basic block" warning, which left callers
//     unable to tell a bad argument apart from an unavailable parent block.
func (b *BasicBlock) HaveSubBlock(sub Value) bool {
	if b == nil || utils.IsNil(sub) {
		return false
	}

	bID := b.GetId()
	visited := make(map[int64]struct{})
	for !utils.IsNil(sub) {
		subBlock, ok := ToBasicBlock(sub)
		if !ok || subBlock == nil {
			// The caller passed something that is not a block at all.
			log.Warnf("BasicBlock.HaveSubBlock: sub %v is not a basic block", sub)
			return false
		}

		id := subBlock.GetId()
		if id == bID {
			return true
		}
		if _, seen := visited[id]; seen {
			// A cycle in the parent chain would otherwise loop forever.
			log.Warnf("BasicBlock.HaveSubBlock: parent cycle at block %d, stop walk", id)
			return false
		}
		visited[id] = struct{}{}

		parent := subBlock.Parent
		if parent <= 0 {
			// Reached a root block: b is not an ancestor of sub.
			return false
		}
		if parent == bID {
			// Direct parent; no need to resolve the block from the cache.
			return true
		}
		next, ok := subBlock.GetBasicBlockByID(parent)
		if !ok || next == nil {
			// The parent link exists but its block is not resolvable from the
			// program cache. Report it distinctly so a cache miss is not
			// mistaken for "this is not a sub block".
			log.Debugf("BasicBlock.HaveSubBlock: parent %d of block %d is not resolvable, stop walk", parent, id)
			return false
		}
		sub = next
	}
	return false
}

func (b *BasicBlock) Reachable() BasicBlockReachableKind {
	if b.canBeReached != BasicBlockUnknown {
		return b.canBeReached
	}

	if b.Condition > 0 {
		return BasicBlockUnknown
	}

	inst, ok := b.GetInstructionById(b.Condition)
	if !ok {
		return BasicBlockUnknown
	}
	if c, ok := ToConstInst(inst); ok {
		if c.IsBoolean() {
			if c.Boolean() {
				return BasicBlockReachable
			} else {
				return BasicBlockUnReachable
			}
		}
	}
	return BasicBlockUnknown
}

func (b *BasicBlock) SetConditionFromValue(v Value, source string) {
	if b == nil || utils.IsNil(v) {
		return
	}
	defer b.markPersistenceDirty()
	b.conditionMu.Lock()
	defer b.conditionMu.Unlock()
	// Do not assign b.Condition here: that field is owned by ssa4analyze.BlockCondition
	// (merged reachability formula). Early ids break getCondition(), which ANDs edgeCond
	// with GetValueById(from.Condition) and can call NewBinOp with a nil operand when the
	// id is not yet a resolvable Value. Use ConditionValues / ConditionInst / ConditionMeta
	// for CFG and block condition summaries instead.
	b.ConditionValues = []int64{v.GetId()}
	if b.ConditionMeta == nil {
		b.ConditionMeta = map[string]any{}
	}
	if source != "" {
		b.ConditionMeta["source"] = source
	}
	if _, ok := b.ConditionMeta["schema_version"]; !ok {
		b.ConditionMeta["schema_version"] = 1
	}
}

func (b *BasicBlock) SetConditionInstID(instID int64) {
	if b == nil || instID <= 0 {
		return
	}
	defer b.markPersistenceDirty()
	b.conditionMu.Lock()
	defer b.conditionMu.Unlock()
	b.ConditionInst = instID
}

// Keep the build-time condition summary aligned with its terminator.
// Condition is a separate reachability expression computed by block analysis.
func (b *BasicBlock) replaceConditionOperand(inst, from, to int64) {
	if b == nil {
		return
	}
	b.conditionMu.Lock()
	changed := b.ConditionInst == inst && replaceOperandIDs(b.ConditionValues, from, to)
	b.conditionMu.Unlock()
	if changed {
		b.markPersistenceDirty()
	}
}

func (b *BasicBlock) GetConditionValues() []int64 {
	if b == nil {
		return nil
	}
	b.conditionMu.Lock()
	defer b.conditionMu.Unlock()
	if len(b.ConditionValues) > 0 {
		out := make([]int64, 0, len(b.ConditionValues))
		for _, id := range b.ConditionValues {
			if id > 0 {
				out = append(out, id)
			}
		}
		return out
	}
	if b.Condition > 0 {
		return []int64{b.Condition}
	}
	return nil
}

func (b *BasicBlock) BlockConditionSummary() BlockConditionSummary {
	if b == nil {
		return BlockConditionSummary{}
	}
	b.conditionMu.Lock()
	meta := make(map[string]any, len(b.ConditionMeta))
	for k, v := range b.ConditionMeta {
		meta[k] = v
	}
	vals := make([]int64, 0, len(b.ConditionValues))
	for _, id := range b.ConditionValues {
		if id > 0 {
			vals = append(vals, id)
		}
	}
	instID := b.ConditionInst
	b.conditionMu.Unlock()
	if instID <= 0 && len(vals) > 0 {
		instID = vals[0]
	}
	summary := BlockConditionSummary{
		BlockID:     b.GetId(),
		CondInstID:  instID,
		CondValueID: vals,
		Meta:        meta,
	}
	if fn := b.GetFunc(); fn != nil {
		summary.FuncID = fn.GetId()
	}
	return summary
}

func (b *BasicBlock) AddSucc(succ *BasicBlock) {
	defer b.markPersistenceDirty()
	defer succ.markPersistenceDirty()
	b.Succs = append(b.Succs, succ.GetId())
	succ.Preds = append(succ.Preds, b.GetId())
}

func (b *BasicBlock) LastInst() Instruction {
	if inst, ok := b.GetInstructionById(b.Insts[len(b.Insts)-1]); ok {
		return inst
	}
	return nil
}
