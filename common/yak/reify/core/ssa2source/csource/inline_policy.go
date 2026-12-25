package csource

import (
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/internal/dominance"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"sort"
)

// Bound the expression tree as well as its number of uses.
const (
	maxInlineNodes   = 32
	maxInlineNesting = 8
	maxInlineUses    = 3
)

func inlineCandidate(value ssa.Value) bool {
	switch v := value.(type) {
	case *ssa.TypeCast, *ssa.UnOp:
		return true
	case *ssa.BinOp:
		return v.Op != ssa.OpDiv && v.Op != ssa.OpMod
	}
	return false
}

// Decide once whether a definition is materialized. The same decisions drive
// RHS rendering and use-site rendering, including users outside SSA use lists.
func (e *ssaEmitter) planInlining() {
	e.inlineIDs = make(map[int64]bool)
	e.deadPhis = make(map[int64]bool)
	e.named = make(map[int64]bool)
	if e.fn.EnterBlock != 0 && e.blocks[e.fn.EnterBlock] != nil {
		e.dominators = dominance.Build(e.fn.EnterBlock, e.fn.Blocks, func(id int64) []int64 {
			if b := e.blocks[id]; b != nil {
				return b.Preds
			}
			return nil
		})
	}
	e.live = e.markLiveValues()
	for _, bid := range e.fn.Blocks {
		b := e.blocks[bid]
		if b == nil {
			continue
		}
		for _, id := range b.Phis {
			if len(e.live[id]) == 0 {
				e.deadPhis[id] = true
			} else {
				e.named[id] = true
			}
		}
		pos := make(map[int64]int, len(b.Insts))
		for i, id := range b.Insts {
			pos[id] = i
		}
		for i, id := range b.Insts {
			v, ok := e.fn.GetValueById(id)
			if !ok || v == nil {
				continue
			}
			uses := e.live[id]
			if len(uses) == 0 && !expressionTraps(v) {
				if _, call := v.(*ssa.Call); call {
					e.bareCalls[id] = true
				}
				continue
			}
			switch v.(type) {
			case *ssa.ConstInst, *ssa.Parameter, *ssa.Undefined:
				continue
			case *ssa.Call:
				// Exactly one store, immediately after this call, with no
				// intervening effect. Its address cannot also consume the result.
				if fx := e.effects[id]; len(uses) == 1 && len(fx) == 1 && fx[0].Kind == ssamachine.Store && fx[0].Value == v && fx[0].Address != v {
					e.inlineIDs[id] = true
					continue
				}
				// The only reader returns the result: the call is the return
				// value, so no temporary states it.
				if e.tailCallUse(v, uses) {
					e.inlineIDs[id] = true
					continue
				}
				// One reader that runs after the call in the same block reads
				// the result in place of a temporary.
				if e.singleUseCallFits(v, uses, i, pos) {
					e.inlineIDs[id] = true
					continue
				}
			}
			if inlineCandidate(v) && e.canInlineAtUses(v, i, pos, uses) {
				e.inlineIDs[id] = true
			} else {
				e.named[id] = true
			}
		}
	}
	for id := range e.valueNames {
		v, _ := e.fn.GetValueById(id)
		if _, param := v.(*ssa.Parameter); !param {
			continue
		}
		if _, bound := e.paramNames[id]; !bound && len(e.live[id]) != 0 {
			e.named[id] = true
			e.written[id] = e.valueName(id)
		}
	}
	for id := range e.loadResultIDs {
		if len(e.live[id]) == 0 {
			e.deadLoads[id] = true
			continue
		}
		e.named[id] = true
		e.written[id] = e.valueName(id)
	}
	e.planLoopCounts()
	e.planSimpleLoadInlining()
}

// singleUseCallFits reports that the call has one reader, in the same block,
// after the call, with no store between them. The call text then stands in the
// reader, and no temporary holds the result.
func (e *ssaEmitter) singleUseCallFits(call ssa.Value, uses []liveUse, index int, pos map[int64]int) bool {
	if len(uses) != 1 || uses[0].edge || uses[0].effect {
		return false
	}
	if block := call.GetBlock(); block == nil || block.GetId() != uses[0].block {
		return false
	}
	at, found := pos[uses[0].at]
	if !found || at <= index {
		return false
	}
	for _, id := range e.blockInstructions(uses[0].block) {
		position, ok := pos[id]
		if !ok || position <= index || position >= at {
			continue
		}
		if e.writesMemory(id) {
			return false
		}
		instruction, ok := e.fn.GetInstructionById(id)
		if !ok || instruction == nil {
			continue
		}
		switch instruction.(type) {
		case *ssa.Call, *ssa.Panic:
			// The call would move behind another observable action.
			return false
		}
	}
	return true
}

// blockInstructions lists the instruction ids of a block in emission order.
func (e *ssaEmitter) blockInstructions(blockID int64) []int64 {
	block := e.fnBlock(blockID)
	if block == nil {
		return nil
	}
	return block.Insts
}

// tailCallUse reports that the single reader of the call is a return of its
// result. The call then renders as the return value itself.
func (e *ssaEmitter) tailCallUse(call ssa.Value, uses []liveUse) bool {
	if len(uses) != 1 || uses[0].edge || uses[0].effect {
		return false
	}
	instruction, ok := e.fn.GetInstructionById(uses[0].at)
	if !ok || instruction == nil {
		return false
	}
	ret, ok := instruction.(*ssa.Return)
	if !ok || len(ret.Results) != 1 || ret.Results[0] != call.GetId() {
		return false
	}
	return true
}

// planSimpleLoadInlining renders a short load inside the branch or return that
// reads it, so the deref takes the place of a temporary and its statement. The
// reader may be the branch itself or one pure operation that the branch then
// reads: the counter idiom loads, tests and branches.
func (e *ssaEmitter) planSimpleLoadInlining() {
	ids := make([]int64, 0, len(e.loadResults))
	for id, fx := range e.loadResults {
		if fx != nil && fx.Address != nil {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		fx := e.loadResults[id]
		if fx == nil || fx.Address == nil {
			continue
		}
		uses := e.live[id]
		if len(uses) != 1 || uses[0].effect || uses[0].edge {
			continue
		}
		block := e.fnBlock(uses[0].block)
		if block == nil {
			continue
		}
		if fx.After == nil {
			if !e.inlineBlockStartDistanceIsClear(block, fx, uses[0].at, uses[0].edge) {
				continue
			}
		} else if uses[0].edge {
			if !e.inlineDistanceIsClearEnd(block, fx.After.GetId()) {
				continue
			}
		} else if !e.inlineDistanceIsClear(block, fx.After.GetId(), uses[0].at) {
			continue
		}
		switch {
		case uses[0].edge:
			// The copy runs at the end of its block.
		case uses[0].effect:
			// A store reads the value in its own statement; the deref text
			// takes the place of the temporary there.
		default:
			reader, ok := e.fn.GetInstructionById(uses[0].at)
			if !ok || reader == nil {
				continue
			}
			switch reader.(type) {
			case *ssa.If, *ssa.Return:
			default:
				if !e.inlineLoadReaderSafe(id, reader) {
					continue
				}
			}
		}
		info := e.analyze(fx.Address, 0)
		if info.failed {
			continue
		}
		text, ok := e.loadText(info, e.effectType(fx), fx)
		if !ok || len(text) > 64 {
			continue
		}
		e.inlineLoads[id] = true
		e.named[id] = false
		delete(e.written, id)
	}
}

func (e *ssaEmitter) fnBlock(id int64) *ssa.BasicBlock {
	if block, ok := e.blocks[id]; ok {
		return block
	}
	return nil
}

// inlineDistanceIsClear reports that use comes after anchor with no memory
// effect between them. A store in that gap would change what the deref reads,
// so the load has to keep its own statement.
// inlineLoadReaderSafe admits pure expression readers (arithmetic and
// comparisons) and call arguments whose other arguments have no observable
// side effects. A narrow read whose SSA type was promoted to a pointer keeps a
// temporary so argument rendering preserves its original integer width.
func (e *ssaEmitter) inlineLoadReaderSafe(id int64, reader ssa.Instruction) bool {
	if fx := e.loadResults[id]; fx != nil {
		if typ := e.valueType(id); typ != nil && typ.Kind == TypePointer && fx.Width > 0 && int64(fx.Width) != e.p.pointerSize*8 {
			return false
		}
	}
	if call, ok := reader.(*ssa.Call); ok && call != nil {
		return e.callArgumentsPureExceptLoad(call, map[int64]bool{id: true})
	}
	if _, ok := reader.(ssa.Value); ok {
		return true
	}
	return false
}

func (e *ssaEmitter) expressionContainsAllowed(v ssa.Value, allowed map[int64]bool, depth int) bool {
	if v == nil || depth > 12 {
		return false
	}
	type node struct {
		value ssa.Value
		depth int
	}
	seen := make(map[int64]bool, 16)
	stack := []node{{value: v, depth: depth}}
	for len(stack) > 0 {
		item := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if item.value == nil || item.depth > 12 {
			continue
		}
		id := item.value.GetId()
		if allowed[id] {
			return true
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		for _, op := range item.value.GetValues() {
			if op != nil && !seen[op.GetId()] {
				stack = append(stack, node{value: op, depth: item.depth + 1})
			}
		}
	}
	return false
}

func (e *ssaEmitter) callArgumentsPureExceptLoad(call *ssa.Call, allowed map[int64]bool) bool {
	visited := make(map[int64]bool)
	var pure func(ssa.Value, int) bool
	pure = func(v ssa.Value, depth int) bool {
		if v == nil || depth > 12 {
			return false
		}
		if allowed[v.GetId()] {
			return true
		}
		if visited[v.GetId()] {
			return true
		}
		visited[v.GetId()] = true
		switch v.(type) {
		case *ssa.ConstInst, *ssa.Parameter, *ssa.Undefined, *ssa.Function:
			return true
		case *ssa.Call:
			return false
		}
		if e.loadResultIDs[v.GetId()] || len(e.effects[v.GetId()]) != 0 {
			return false
		}
		if expressionTraps(v) {
			return false
		}
		for _, op := range v.GetValues() {
			if op != nil && !pure(op, depth+1) {
				return false
			}
		}
		return true
	}
	sawLoad := false
	for _, arg := range e.renderedArgs(call) {
		v, ok := call.GetValueById(arg)
		if !ok || v == nil {
			return false
		}
		if e.expressionContainsAllowed(v, allowed, 0) {
			sawLoad = true
			continue
		}
		if !pure(v, 0) {
			return false
		}
	}
	return sawLoad
}

// inlineBlockStartDistanceIsClear checks a load anchored at block entry. The
// load runs on entry, so it can be inlined when no memory write, call, or trap
// precedes its use in the same block.
func (e *ssaEmitter) inlineBlockStartDistanceIsClear(block *ssa.BasicBlock, fx *ssamachine.Effect, use int64, edge bool) bool {
	if block == nil || fx == nil || fx.Result == nil {
		return false
	}
	if effects := e.blockStartEffects[block.GetId()]; len(effects) != 0 {
		return false
	}
	if effects := e.effects[block.GetId()]; len(effects) != 1 || effects[0] != fx {
		return false
	}
	if edge {
		use = 0
	}
	for _, id := range block.Insts {
		if use != 0 && id == use {
			return true
		}
		if id == fx.Result.GetId() {
			continue
		}
		if e.writesMemory(id) {
			return false
		}
		inst, ok := e.fn.GetInstructionById(id)
		if !ok || inst == nil {
			return false
		}
		switch inst.(type) {
		case *ssa.Call, *ssa.Panic:
			return false
		}
		if v, okV := inst.(ssa.Value); okV && expressionTraps(v) {
			return false
		}
	}
	return edge && use == 0
}

func (e *ssaEmitter) inlineDistanceIsClear(block *ssa.BasicBlock, anchor, use int64) bool {
	if use == 0 {
		return e.inlineDistanceIsClearEnd(block, anchor)
	}
	started := false
	for _, id := range block.Insts {
		if id == anchor {
			started = true
			continue
		}
		if id == use {
			return started
		}
		if started {
			if e.writesMemory(id) {
				return false
			}
			inst, ok := e.fn.GetInstructionById(id)
			if !ok || inst == nil {
				return false
			}
			switch inst.(type) {
			case *ssa.Call, *ssa.Panic:
				return false
			}
			if v, ok := inst.(ssa.Value); ok && expressionTraps(v) {
				return false
			}
		}
	}
	return false
}

// inlineDistanceIsClearEnd reports that no memory effect follows anchor in its
// block, which is what a phi edge copy needs: the copy runs at the end of the
// block, after every instruction.
func (e *ssaEmitter) inlineDistanceIsClearEnd(block *ssa.BasicBlock, anchor int64) bool {
	started := false
	for _, id := range block.Insts {
		if id == anchor {
			started = true
			continue
		}
		if started && e.writesMemory(id) {
			return false
		}
	}
	return started
}

// writesMemory reports a store anchored on the instruction. A load in the same
// window does not change what the inlined deref reads.
func (e *ssaEmitter) writesMemory(id int64) bool {
	for _, effect := range e.effects[id] {
		if effect != nil && effect.Kind == ssamachine.Store {
			return true
		}
	}
	return false
}

// readerChainBranches reports that a single-use chain of pure operations from
// value ends in an if or return: a refresh loop tests a loaded byte through a
// mask and a comparison, and each link runs exactly once.
func (e *ssaEmitter) readerChainBranches(value ssa.Value, depth int) bool {
	if value == nil || depth > 3 {
		return false
	}
	uses := e.live[value.GetId()]
	if len(uses) != 1 || uses[0].edge || uses[0].effect {
		return false
	}
	reader, ok := e.fn.GetInstructionById(uses[0].at)
	if !ok || reader == nil {
		return false
	}
	switch reader.(type) {
	case *ssa.If, *ssa.Return:
		return true
	}
	next, ok := reader.(ssa.Value)
	if !ok || !inlineCandidate(next) {
		return false
	}
	return e.readerChainBranches(next, depth+1)
}

func (e *ssaEmitter) blockDominates(from, to int64) bool {
	return from == to || e.dominators.Dominates(from, to)
}

// A phi changes at an edge; expanding an expression in another block can
// therefore read a different value from the original definition.
func (e *ssaEmitter) phiFreeOperands(value ssa.Value, visited map[int64]bool) bool {
	if value == nil || visited[value.GetId()] {
		return true
	}
	visited[value.GetId()] = true
	for _, operand := range value.GetValues() {
		if operand == nil {
			continue
		}
		if _, isPhi := operand.(*ssa.Phi); isPhi {
			return false
		}
		if anchor := e.resolveAlias(operand.GetId()); anchor != operand.GetId() {
			if aliased, ok := e.fn.GetValueById(anchor); ok {
				if _, isPhi := aliased.(*ssa.Phi); isPhi {
					return false
				}
			}
		}
		if (numberedValue(operand) || inlineCandidate(operand)) && !e.phiFreeOperands(operand, visited) {
			return false
		}
	}
	return true
}

func (e *ssaEmitter) inlineShape(value ssa.Value, nesting int) (nodes, deepest int) {
	nodes, deepest = 1, nesting
	if nesting > maxInlineNesting {
		return
	}
	var children []int64
	switch v := value.(type) {
	case *ssa.TypeCast:
		children = []int64{v.Value}
	case *ssa.UnOp:
		children = []int64{v.X}
	case *ssa.BinOp:
		// A mask reading a saved integer elides intervening register casts.
		// Keep the original budget for compound expressions and inlined loads.
		if v.Op == ssa.OpAnd && e.inlineIDs[v.X] {
			mask, _ := e.fn.GetValueById(v.Y)
			if width := maskWidth(mask); width > 0 {
				x, _ := e.fn.GetValueById(v.X)
				base := e.lowBitsSource(x, width)
				if e.readsComputedName(base) {
					return nodes, deepest
				}
			}
		}
		children = []int64{v.X, v.Y}
	}
	for _, id := range children {
		if !e.inlineIDs[id] {
			continue
		}
		child, ok := e.fn.GetValueById(id)
		if !ok || child == nil {
			continue
		}
		count, depth := e.inlineShape(child, nesting+1)
		nodes += count
		if depth > deepest {
			deepest = depth
		}
		if nodes > maxInlineNodes {
			break
		}
	}
	return
}

func (e *ssaEmitter) valueOrExprText(value ssa.Value) string {
	if value == nil {
		return ""
	}
	if alias, ok := e.aliasText(value); ok {
		return alias
	}
	if e.activeExpr[value.GetId()] > 0 {
		return ""
	}
	if e.named[value.GetId()] {
		return e.valueName(value.GetId())
	}
	return e.expressionAt(value, 0)
}
