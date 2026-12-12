package csource

import (
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A pure value with a single use renders at that use instead of through a named
// temporary. The statement and the declaration both disappear, which is what
// keeps a straight-line function from turning into one line per machine
// instruction. The limits keep a long chain from collapsing into one unreadable
// line: a deeper or wider expression keeps its temporary.
const (
	// The line wrapper bounds the rendered width, so the depth and node limits
	// only keep one expression from exploding into a page. A single-use pure
	// value is inlined even across blocks when no phi feeds it.
	maxInlineNodes   = 32
	maxInlineNesting = 8
	// A value with two readers is still cheaper as an expression than as a
	// declared local; more than that duplicates too much text.
	maxInlineUses = 3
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
	e.dominators = e.blockDominators()
	// A memory effect reads its value and its address directly; those values
	// are not SSA users of anything, so a phi that only feeds an effect still
	// has to exist.
	e.referencedIDs = make(map[int64]bool)
	if e.written == nil {
		e.written = make(map[int64]string)
	}
	// A self-comparison folds to a constant and never renders its operand.
	foldedRefs := make(map[int64]int)
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, id := range block.Insts {
			value, ok := e.fn.GetValueById(id)
			if !ok || value == nil {
				continue
			}
			binop, ok := ssa.ToBinOp(value)
			if !ok || binop.X != binop.Y {
				continue
			}
			switch binop.Op {
			case ssa.OpXor, ssa.OpSub, ssa.OpAndNot:
				foldedRefs[binop.X]++
			}
		}
	}
	effectRefs := e.referencedIDs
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
				incoming, ok := e.fn.GetValueById(edgeID)
				if !ok || incoming == nil {
					continue
				}
				if _, isUndefined := incoming.(*ssa.Undefined); isUndefined && !e.loadResultIDs[edgeID] {
					// The copy renders the literal 0. Naming the placeholder
					// would declare a variable no statement assigns.
					continue
				}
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
			if !e.phiHasEdgeCopy(blockID) {
				// No predecessor edge writes the phi, so a declaration would
				// be its only mention.
				if len(value.GetUsers()) == 0 {
					e.deadPhis[phiID] = true
					continue
				}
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
			e.named[id] = e.emitsStatement(value, len(value.GetUsers())-foldedRefs[id])
			if _, isParam := value.(*ssa.Parameter); isParam {
				// A parameter the signature dropped still names an argument
				// register the body reads, so it keeps a declaration.
				_, bound := e.paramNames[id]
				e.named[id] = !bound
			}
			if _, isCall := ssa.ToCall(value); isCall && e.callIsBare(id) {
				// The result is never read: keep the side effects, drop the
				// assignment and the name.
				e.bareCalls[id] = true
				e.named[id] = false
				continue
			}
			if call, isCall := ssa.ToCall(value); isCall && e.callFeedsOwnStore(id, call) {
				e.inlineIDs[id] = true
				e.named[id] = false
				continue
			}
			if !inlineCandidate(value) || e.loadResultIDs[id] {
				continue
			}
			users := value.GetUsers()
			if len(users) == 0 || len(users) > maxInlineUses {
				continue
			}
			inline := true
			crossBlock := false
			for _, user := range users {
				if user == nil {
					inline = false
					break
				}
				useIndex, ok := position[user.GetId()]
				if ok {
					if useIndex <= index {
						inline = false
						break
					}
					continue
				}
				userBlock := user.GetBlock()
				if userBlock == nil || !e.blockDominates(blockID, userBlock.GetId()) {
					inline = false
					break
				}
				crossBlock = true
			}
			if !inline {
				continue
			}
			if crossBlock && !e.phiFreeOperands(value, map[int64]bool{}) {
				// A phi variable is reassigned on the edges between the
				// definition and a later block.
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
		// A parameter the signature dropped still names an argument register,
		// but only a read or a memory use makes a declaration necessary.
		if _, bound := e.paramNames[id]; !bound {
			e.named[id] = len(value.GetUsers())-foldedRefs[id] > 0 || effectRefs[id]
			if e.named[id] {
				// Its producer is external: preserve the ABI live-in even when
				// it is absent from both the signature and the block's writes.
				e.written[id] = e.valueName(id)
			}
		}
	}
	// A load result is assigned by its memory effect. When that effect is
	// skipped (a saved frame pointer or an argument homed on the stack), the
	// result is only worth a declaration if something reads it.
	emittedLoads := make(map[int64]bool)
	if e.machine != nil {
		for _, effect := range e.machine.Effects[e.fn] {
			if effect.Kind != ssamachine.Load || effect.Result == nil || !isLoadMarker(effect.Result) {
				continue
			}
			info := e.analyze(effect.Address, 0)
			if info.failed {
				continue
			}
			if info.base == "frame" && e.frame.FPSet && info.disp == e.frame.FP && effect.Width == uint16(e.p.pointerSize*8) {
				continue
			}
			if _, isParam := e.paramNames[effect.Result.GetId()]; isParam {
				continue
			}
			if _, isParam := effect.Result.(*ssa.Parameter); isParam {
				continue
			}
			emittedLoads[effect.Result.GetId()] = true
		}
	}
	defer func() {
		for id := range effectRefs {
			e.referencedIDs[id] = true
		}
	}()
	for id := range e.loadResultIDs {
		if e.loadFeedsOwnStore(id) {
			e.named[id] = false
			e.inlineLoads[id] = true
			continue
		}
		value, _ := e.fn.GetValueById(id)
		users := 0
		if value != nil {
			users = len(value.GetUsers()) - foldedRefs[id]
		}
		e.named[id] = emittedLoads[id] || users > 0
		if e.named[id] {
			// A declared load result must have a declaration even when its
			// effect is skipped here: the reads still render its name.
			e.written[id] = e.valueName(id)
		}
	}
}

// loadFeedsOwnStore reports that nothing reads the load result except the store
// the compiler emits right after the load. The read then renders inside that
// store: both address expressions are pure, so evaluating them in either order
// gives the same bytes, and the result keeps no name.
func (e *ssaEmitter) loadFeedsOwnStore(id int64) bool {
	effect := e.loadResults[id]
	if effect == nil || effect.Address == nil || effect.Result == nil || effect.After == nil {
		return false
	}
	if _, isParam := e.paramNames[id]; isParam {
		return false
	}
	if _, isParam := effect.Result.(*ssa.Parameter); isParam {
		return false
	}
	info := e.analyze(effect.Address, 0)
	if info.failed {
		return false
	}
	if info.base == "frame" && e.frame.FPSet && info.disp == e.frame.FP && effect.Width == uint16(e.p.pointerSize*8) {
		return false
	}
	value, ok := e.fn.GetValueById(id)
	if !ok || value == nil {
		return false
	}
	anchor := effect.After.GetId()
	if users := value.GetUsers(); len(users) == 1 && users[0] != nil {
		// The read renders in the statement that follows the load. Both
		// address expressions are pure, and no other statement runs in
		// between, so the bytes read are the same.
		block := effect.Block
		if block == nil {
			block = users[0].GetBlock()
		}
		if block == nil {
			return false
		}
		position := -1
		for index, instructionID := range block.Insts {
			if instructionID == anchor {
				position = index
				break
			}
		}
		if position < 0 || position+1 >= len(block.Insts) || block.Insts[position+1] != users[0].GetId() {
			return false
		}
		if e.effectReferencesValue(id, anchor) != 1 {
			return false
		}
		return true
	}
	if len(value.GetUsers()) != 0 {
		return false
	}
	stores := 0
	for _, other := range e.effects[anchor] {
		if other.Kind != ssamachine.Store || other.Value == nil || other.Value.GetId() != id {
			continue
		}
		stores++
	}
	if stores != 1 {
		return false
	}
	for effectAnchor, effects := range e.effects {
		for _, other := range effects {
			if effectAnchor == anchor && other.Kind == ssamachine.Store && other.Value != nil && other.Value.GetId() == id {
				continue
			}
			if other.Value != nil && other.Value.GetId() == id {
				return false
			}
			if other.Address != nil && other.Address.GetId() == id {
				return false
			}
			if other.Result != nil && other.Result.GetId() == id && other.Kind != ssamachine.Load {
				return false
			}
		}
	}
	for _, other := range e.startEffect {
		if other.Value != nil && other.Value.GetId() == id {
			return false
		}
	}
	return true
}

// effectReferencesValue counts the effects anchored at anchor that take the
// value as their stored value.
func (e *ssaEmitter) effectReferencesValue(id, anchor int64) int {
	count := 0
	for _, effect := range e.effects[anchor] {
		if effect.Value != nil && effect.Value.GetId() == id && effect.Kind == ssamachine.Store {
			count++
		}
	}
	return count
}

// callIsBare reports that nothing reads the call result: no SSA user and no
// memory effect takes it as its value or address. Only the call itself is
// worth a statement.
func (e *ssaEmitter) callIsBare(id int64) bool {
	value, ok := e.fn.GetValueById(id)
	if !ok || value == nil || len(value.GetUsers()) != 0 {
		return false
	}
	for _, effects := range e.effects {
		for _, effect := range effects {
			if effect.Value != nil && effect.Value.GetId() == id {
				return false
			}
			if effect.Address != nil && effect.Address.GetId() == id {
				return false
			}
		}
	}
	for _, effect := range e.startEffect {
		if effect.Value != nil && effect.Value.GetId() == id {
			return false
		}
	}
	return true
}

// callFeedsOwnStore reports that the only use of the call result is the store
// the compiler emits right after the call. The call then renders inside that
// store: it still runs before the write, so the order of the two original
// statements is unchanged, and the result keeps no name.
func (e *ssaEmitter) callFeedsOwnStore(id int64, call *ssa.Call) bool {
	if call == nil {
		return false
	}
	value, ok := e.fn.GetValueById(id)
	if !ok || value == nil || len(value.GetUsers()) != 0 {
		return false
	}
	stores := 0
	for _, effect := range e.effects[id] {
		if effect.Kind != ssamachine.Store || effect.Value == nil || effect.Value.GetId() != id {
			continue
		}
		stores++
	}
	if stores != 1 {
		return false
	}
	// No other effect may read the result: a second store or a load address
	// would have to see the value before the write.
	for anchor, effects := range e.effects {
		for _, effect := range effects {
			if anchor == id && effect.Kind == ssamachine.Store && effect.Value != nil && effect.Value.GetId() == id {
				continue
			}
			if effect.Value != nil && effect.Value.GetId() == id {
				return false
			}
			if effect.Address != nil && effect.Address.GetId() == id {
				return false
			}
		}
	}
	for _, effect := range e.startEffect {
		if effect.Value != nil && effect.Value.GetId() == id {
			return false
		}
	}
	if e.call(call) == "" {
		return false
	}
	return true
}

// phiHasEdgeCopy reports that at least one predecessor edge writes the block's
// phis.
func (e *ssaEmitter) phiHasEdgeCopy(blockID int64) bool {
	block, ok := e.fn.GetBasicBlockByID(blockID)
	if !ok || block == nil || len(block.Preds) == 0 {
		return false
	}
	index, ok := e.predIndex[blockID]
	if !ok {
		return false
	}
	for _, pred := range block.Preds {
		if _, found := index[pred]; found {
			return true
		}
	}
	return false
}

// emitsStatement reports that emitValue writes an assignment for the value, so
// its name has to be declared. A pure value nobody reads folds into the places
// that address it, and a call keeps its side effects.
func (e *ssaEmitter) emitsStatement(value ssa.Value, users int) bool {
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
		return users > 0 || expressionTraps(value)
	}
	// Any other value is declared only when something reads it; a terminator
	// such as a Return or an If has no users and names no variable.
	return users > 0
}

// blockDominates reports that the first block dominates the second.
func (e *ssaEmitter) blockDominates(from, to int64) bool {
	if from == to {
		return true
	}
	set := e.dominators[to]
	return set != nil && set[from]
}

// phiFreeOperands reports that no transitive operand of value is a phi. A phi
// variable is reassigned on the edges into its block, so an expression moved
// across blocks could read a different value than the definition saw.
func (e *ssaEmitter) phiFreeOperands(value ssa.Value, visited map[int64]bool) bool {
	if value == nil {
		return true
	}
	id := value.GetId()
	if visited[id] {
		return true
	}
	visited[id] = true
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
		if !numberedValue(operand) && !inlineCandidate(operand) {
			continue
		}
		if !e.phiFreeOperands(operand, visited) {
			return false
		}
	}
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
