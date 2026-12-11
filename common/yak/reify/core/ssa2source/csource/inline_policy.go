package csource

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A pure value with a single use renders at that use instead of through a named
// temporary. The statement and the declaration both disappear, which is what
// keeps a straight-line function from turning into one line per machine
// instruction. The limits keep a long chain from collapsing into one unreadable
// line: a deeper or wider expression keeps its temporary.
const (
	maxInlineNodes   = 6
	maxInlineNesting = 2
)

// inlineCandidate reports a value whose text is a pure expression that can be
// evaluated at a later use in the same block. A division and a modulo stay
// named: moving one past an effect changes which side effect happens first when
// the divisor is zero.
func inlineCandidate(value ssa.Value) bool {
	switch typed := value.(type) {
	case *ssa.TypeCast, *ssa.UnOp:
		return true
	case *ssa.BinOp:
		return typed.Op != ssa.OpDiv && typed.Op != ssa.OpMod
	}
	return false
}

// planInlining fills inlineIDs and deadPhis for one function. A value qualifies
// when it is pure, has exactly one user, that user is a later instruction of the
// same block, and the inlined body stays within the node and nesting limits. A
// phi nobody reads is dead: its edge copies and its declaration are dropped.
func (e *ssaEmitter) planInlining() {
	e.inlineIDs = make(map[int64]bool)
	e.deadPhis = make(map[int64]bool)
	e.named = make(map[int64]bool)
	// A memory effect reads its value and its address directly; those values
	// are not SSA users of anything, so a phi that only feeds an effect still
	// has to exist.
	effectRefs := make(map[int64]bool)
	if e.machine != nil {
		for _, effect := range e.machine.Effects[e.fn] {
			if effect.Value != nil {
				effectRefs[effect.Value.GetId()] = true
			}
			if effect.Address != nil {
				effectRefs[effect.Address.GetId()] = true
			}
		}
	}
	// A phi edge reads its incoming value without creating an SSA user.
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, phiID := range block.Phis {
			value, ok := e.fn.GetValueById(phiID)
			if !ok || value == nil {
				continue
			}
			phi, ok := value.(*ssa.Phi)
			if !ok {
				continue
			}
			for _, edgeID := range phi.Edge {
				effectRefs[edgeID] = true
			}
		}
	}
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, phiID := range block.Phis {
			value, ok := e.fn.GetValueById(phiID)
			if ok && value != nil && len(value.GetUsers()) == 0 && !effectRefs[phiID] {
				e.deadPhis[phiID] = true
				continue
			}
			e.named[phiID] = true
		}
		position := make(map[int64]int, len(block.Insts))
		for index, id := range block.Insts {
			position[id] = index
		}
		for index, id := range block.Insts {
			value, ok := e.fn.GetValueById(id)
			if !ok || value == nil {
				continue
			}
			e.named[id] = e.emitsStatement(value)
			if _, isParam := value.(*ssa.Parameter); isParam {
				// A parameter the signature dropped still names an argument
				// register the body reads, so it keeps a declaration.
				_, bound := e.paramNames[id]
				e.named[id] = !bound
			}
			if !inlineCandidate(value) || e.loadResultIDs[id] {
				continue
			}
			users := value.GetUsers()
			if len(users) != 1 || users[0] == nil {
				continue
			}
			useIndex, ok := position[users[0].GetId()]
			if !ok || useIndex <= index {
				continue
			}
			nodes, nesting := e.inlineShape(value, 1)
			if nodes > maxInlineNodes || nesting > maxInlineNesting {
				continue
			}
			e.inlineIDs[id] = true
			e.named[id] = false
		}
	}
	for id := range e.valueNames {
		value, ok := e.fn.GetValueById(id)
		if !ok || value == nil {
			continue
		}
		if _, isParam := value.(*ssa.Parameter); !isParam {
			continue
		}
		// A parameter the signature dropped still names an argument register
		// the body reads, so it keeps a declaration.
		if _, bound := e.paramNames[id]; !bound {
			e.named[id] = true
		}
	}
	for id := range e.loadResultIDs {
		e.named[id] = true
	}
}

// emitsStatement reports that emitValue writes an assignment for the value, so
// its name has to be declared. A pure value nobody reads folds into the places
// that address it, and a call keeps its side effects.
func (e *ssaEmitter) emitsStatement(value ssa.Value) bool {
	switch value.(type) {
	case *ssa.ConstInst, *ssa.Phi, *ssa.Parameter, *ssa.Undefined:
		return false
	}
	if e.loadResultIDs[value.GetId()] {
		return false
	}
	if _, isCall := value.(*ssa.Call); isCall {
		return true
	}
	switch value.(type) {
	case *ssa.TypeCast, *ssa.BinOp, *ssa.UnOp:
		return len(value.GetUsers()) > 0 || expressionTraps(value)
	}
	// A value this emitter renders by name at its uses keeps its declaration.
	return true
}

// inlineShape measures the expression a value would render as, counting only
// the operands that are themselves planned for inlining.
func (e *ssaEmitter) inlineShape(value ssa.Value, nesting int) (nodes, deepest int) {
	nodes, deepest = 1, nesting
	var children []int64
	switch typed := value.(type) {
	case *ssa.TypeCast:
		children = []int64{typed.Value}
	case *ssa.UnOp:
		children = []int64{typed.X}
	case *ssa.BinOp:
		children = []int64{typed.X, typed.Y}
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
	}
	return nodes, deepest
}

// valueOrExprText spells a value at an address site: its temporary name, or the
// expression text when the value is inlined. The empty string tells the caller
// that the text would recurse into itself.
func (e *ssaEmitter) valueOrExprText(value ssa.Value) string {
	if value == nil {
		return ""
	}
	if alias, ok := e.aliasText(value); ok {
		return alias
	}
	if e.named[value.GetId()] {
		return e.valueName(value.GetId())
	}
	if e.activeExpr[value.GetId()] > 0 {
		return ""
	}
	return e.valueExpression(value, 0)
}
