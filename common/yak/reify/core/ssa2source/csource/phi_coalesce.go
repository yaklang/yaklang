package csource

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A saved parameter can itself be the loop variable. Reuse its name only
// for a memory phi whose entry edge consumes the argument's last value.
// A register cursor may advance while the original pointer stays live.
func (e *ssaEmitter) planParameterPhis() {
	if len(e.fn.Blocks) == 0 {
		return
	}
	entry := e.blocks[e.fn.Blocks[0]]
	if entry == nil || len(entry.Preds) != 0 {
		return
	}
	for _, id := range e.fn.Params {
		local := e.paramLocal(e.paramNames[id])
		if local == nil {
			continue
		}
		target := entryPhiUse(entry.GetId(), e.live[id])
		if target == 0 {
			continue
		}
		v, _ := e.fn.GetValueById(target)
		phi, ok := ssa.ToPhi(v)
		if !ok || phi == nil || !strings.HasPrefix(phi.GetName(), "mem:") {
			continue
		}
		pointers := true
		for _, edge := range phi.Edge {
			if edge != target && !pointerCType(e.valueType(edge)) {
				pointers = false
				break
			}
		}
		if pointers {
			e.pointerAlias[target] = local
			e.valueNames[target] = local.Name
			e.valueTypes[target] = local.Local.Type
		}
	}
}

// An entry spill precedes the edge. Any other read can still need the
// original value, including an incoming copy on a loop back edge.
func entryPhiUse(entry int64, reads []liveUse) int64 {
	var target int64
	for _, read := range reads {
		if read.block != entry {
			return 0
		}
		if read.effect {
			continue
		}
		if !read.edge || target != 0 {
			return 0
		}
		target = read.at
	}
	return target
}

// A phi that selects the same value on every incoming edge is that value: the
// phi and every edge copy of it carry no information. A cast whose text is the
// phi's own name is the same value too, and a chain of such renames collapses
// onto the first named value.
//
// Both rewrites only remove a name; no other variable is substituted.

// planPhiCoalescing aliases degenerate phis and single-use rename casts.
func (e *ssaEmitter) planPhiCoalescing() {
	if e.aliasIDs == nil {
		e.aliasIDs = make(map[int64]int64)
	}
	// A degenerate phi may point at another degenerate phi, and the pair can
	// point at each other. Collect the candidates first and apply only the
	// aliases that do not close a cycle.
	type candidate struct{ from, to int64 }
	var candidates []candidate
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, phiID := range block.Phis {
			if e.deadPhis[phiID] || e.aliasIDs[phiID] != 0 {
				continue
			}
			value, ok := e.fn.GetValueById(phiID)
			if !ok || value == nil {
				continue
			}
			phi, ok := value.(*ssa.Phi)
			if !ok || len(phi.Edge) == 0 {
				continue
			}
			anchor, same := e.phiAnchor(phi, phiID)
			if same {
				candidates = append(candidates, candidate{from: phiID, to: anchor})
			}
		}
	}
	for _, cand := range candidates {
		if e.aliasIDs[cand.from] != 0 {
			continue
		}
		if e.aliasReaches(cand.to, cand.from) {
			// Applying this alias would close a cycle.
			continue
		}
		e.aliasIDs[cand.from] = cand.to
		e.named[cand.from] = false
		e.deadPhis[cand.from] = true
	}
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, phiID := range block.Phis {
			if e.deadPhis[phiID] || e.aliasIDs[phiID] != 0 {
				continue
			}
			value, ok := e.fn.GetValueById(phiID)
			if !ok || value == nil {
				continue
			}
			phi, ok := value.(*ssa.Phi)
			if !ok || len(phi.Edge) == 0 {
				continue
			}
			anchor, same := e.phiAnchor(phi, phiID)
			if !same {
				continue
			}
			anchor = e.resolveAlias(anchor)
			if anchor == phiID {
				continue
			}
			e.aliasIDs[phiID] = anchor
			e.named[phiID] = false
			e.deadPhis[phiID] = true
		}
	}
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, id := range block.Insts {
			cast, ok := ssa.ToTypeCast(e.instructionValue(id))
			if !ok || !e.named[id] || e.aliasIDs[id] != 0 {
				continue
			}
			value, ok := e.fn.GetValueById(id)
			if !ok || value == nil || len(value.GetUsers()) != 1 {
				continue
			}
			inner, ok := e.fn.GetValueById(cast.Value)
			if !ok || inner == nil {
				continue
			}
			if _, isPhi := inner.(*ssa.Phi); !isPhi {
				// The chain has to start at a phi; another cast is left to
				// single-use inlining.
				continue
			}
			// The cast has to render as the inner name alone, with the same C
			// type, or the rewrite would change the value's width.
			if !sameCType(e.valueType(id), e.exprCType(inner)) {
				continue
			}
			anchor := e.resolveAlias(inner.GetId())
			if anchor == id {
				continue
			}
			e.aliasIDs[id] = anchor
			e.named[id] = false
		}
	}
}

// phiAnchor reports the incoming value every edge selects, when every path
// selects the same rendered value: one C variable of the phi's type, or one
// literal. The phi then names nothing of its own, so its declaration and its
// edge copies disappear. A value that only renders as an expression is left
// alone; inlining it at several use sites would repeat the computation.
func (e *ssaEmitter) phiAnchor(phi *ssa.Phi, phiID int64) (int64, bool) {
	if phi == nil || len(phi.Edge) == 0 {
		return 0, false
	}
	first := e.resolveAlias(phi.Edge[0])
	if first == 0 || first == phiID {
		return 0, false
	}
	sameID := true
	for _, edge := range phi.Edge {
		if e.resolveAlias(edge) != first {
			sameID = false
			break
		}
	}
	if sameID {
		// Every edge already names one SSA value: the copies carry nothing.
		return first, true
	}
	anchor, ok := e.fn.GetValueById(first)
	if !ok || anchor == nil {
		return 0, false
	}
	if !e.stableEdgeValue(phiID, anchor) {
		return 0, false
	}
	text := e.edgeCopyText(phiID, anchor)
	if text == "" {
		return 0, false
	}
	for _, edge := range phi.Edge[1:] {
		id := e.resolveAlias(edge)
		if id == phiID || id == first {
			continue
		}
		value, ok := e.fn.GetValueById(id)
		if !ok || value == nil || !e.stableEdgeValue(phiID, value) {
			return 0, false
		}
		if e.edgeCopyText(phiID, value) != text {
			return 0, false
		}
	}
	return first, true
}

// stableEdgeValue reports that the value's edge copy renders as one name or
// one literal, so aliasing the phi to it cannot duplicate an expression.
func (e *ssaEmitter) stableEdgeValue(phiID int64, value ssa.Value) bool {
	if value == nil {
		return false
	}
	switch value.(type) {
	case *ssa.ConstInst, *ssa.Undefined:
		return true
	}
	if !e.textNamesValue(value) {
		return false
	}
	// The xref copies the value with assignmentText, which drops the cast
	// when the types agree. Only then does the use site see the same value.
	return sameCType(e.valueType(phiID), e.exprCType(value))
}

// containsBlockID reports that the block identifier appears in the list.
func containsBlockID(ids []int64, target int64) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

// planPhiEdgeNames lets an incoming value define the phi's variable directly
// when the phi is that value's only reader. The value keeps its statement, its
// name becomes the phi's name, and the edge copy at the branch turns into a
// self-assignment that emitEdgeCopies drops: one C name disappears and the copy
// with it, without substituting a read anywhere else.
//
// The rewrite is safe only when the defining block has one successor (the phi's
// block): no other path can then observe the renamed variable between the
// definition and the merge. Nothing may read the phi after the definition in
// that block, and no other phi in the target block may take the phi as an
// incoming edge, or it would read the new value instead of the previous one.
func (e *ssaEmitter) planPhiEdgeNames() {
	e.phiCallOrigins = nil
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil || len(block.Phis) == 0 {
			continue
		}
		blocked := e.phiRenameBlockedSet(block)
		for _, phiID := range block.Phis {
			if e.deadPhis[phiID] || e.aliasIDs[phiID] != 0 || !e.named[phiID] {
				continue
			}
			value, ok := e.fn.GetValueById(phiID)
			if !ok || value == nil {
				continue
			}
			phi, ok := value.(*ssa.Phi)
			if !ok || len(phi.Edge) == 0 || len(block.Preds) != len(phi.Edge) {
				continue
			}
			for index, edge := range phi.Edge {
				incoming := e.resolveAlias(edge)
				if incoming == 0 || incoming == phiID {
					continue
				}
				if _, taken := e.phiEdgeNames[incoming]; taken {
					continue
				}
				dst := e.valueType(phiID)
				callEdge := !sameCType(e.valueType(incoming), dst)
				if charPointerType(dst) {
					input, _ := e.fn.GetValueById(incoming)
					_, call := ssa.ToCall(input)
					callEdge = callEdge || call
				}
				if !e.edgeNameIsFree(block, phiID, index, incoming, callEdge, blocked) {
					continue
				}
				if callEdge {
					if !charPointerType(dst) {
						e.integerViews[incoming] = true
					}
					if e.phiCallOrigins == nil {
						e.phiCallOrigins = make(map[int64]int64)
					}
					pred := e.blocks[block.Preds[index]]
					e.phiCallOrigins[incoming] = pred.Insts[len(pred.Insts)-1]
				}
				e.valueNames[incoming] = e.valueName(phiID)
				e.phiEdgeNames[incoming] = phiID
			}
		}
	}
	if len(e.phiEdgeNames) > 0 {
		e.resetAddrCache()
	}
}

// edgeNameIsFree reports whether incoming may write the phi's variable on the
// edge block.Preds[index].
func (e *ssaEmitter) edgeNameIsFree(block *ssa.BasicBlock, phiID int64, index int, incoming int64, callEdge bool, blocked map[int64]bool) bool {
	if index < 0 || index >= len(block.Preds) {
		return false
	}
	pred, ok := e.fn.GetBasicBlockByID(block.Preds[index])
	if !ok || pred == nil || !containsBlockID(pred.Succs, block.GetId()) {
		return false
	}
	// The phi's block dominates every read of the phi, and the phi is written
	// again on each edge before those reads, so another successor of pred
	// cannot observe the renamed variable. A memory effect in pred is the one
	// reader that runs before the edge, and it would.
	for _, instructionID := range pred.Insts {
		for _, effect := range e.effects[instructionID] {
			if e.expressionReads(effect.Value, phiID, 0) || e.expressionReads(effect.Address, phiID, 0) {
				return false
			}
		}
	}
	if blocked[phiID] {
		return false
	}
	value, ok := e.fn.GetValueById(incoming)
	if !ok || value == nil {
		return false
	}
	switch typed := value.(type) {
	case *ssa.Phi:
		// Another phi may write this phi's variable when the merge above
		// cannot read it first: the other phi's block dominates the edge and
		// this phi's block does not dominate that block. Its edge copies then
		// fill this variable, and this phi's copy of it becomes a no-op.
		other := typed
		otherBlock := other.GetBlock()
		if otherBlock == nil || otherBlock.GetId() == block.GetId() {
			return false
		}
		if !e.blockDominates(otherBlock.GetId(), pred.GetId()) || e.blockDominates(block.GetId(), otherBlock.GetId()) {
			return false
		}
		// A different incoming edge can overwrite the earlier phi.
		// Only reads in its defining block and this edge copy are
		// known to precede the merge.
		for _, read := range e.live[incoming] {
			if read.block == otherBlock.GetId() || (read.edge && read.block == pred.GetId() && read.at == phiID) {
				continue
			}
			return false
		}
		// Both phis are defined together before reaching the branch.
		// Their copies must not write the same variable on entry.
		for _, id := range otherBlock.Phis {
			if id != incoming && e.phiEdgeNames[id] == phiID {
				return false
			}
		}
		if e.deadPhis[other.GetId()] || e.aliasIDs[other.GetId()] != 0 {
			return false
		}
		for _, otherEdge := range other.Edge {
			if e.resolveAlias(otherEdge) == phiID {
				return false
			}
		}
		if !sameCType(e.valueType(phiID), e.valueType(other.GetId())) {
			return false
		}
		return true
	case *ssa.ConstInst, *ssa.Parameter, *ssa.Undefined, *ssa.Function, *ssa.ExternLib:
		return false
	default:
		_ = typed
	}
	if e.loadResultIDs[incoming] {
		return false
	}
	if e.inlineIDs[incoming] || !e.named[incoming] {
		return false
	}
	if e.aliasIDs[incoming] != 0 || e.deadPhis[incoming] {
		return false
	}
	definition := value.GetBlock()
	if definition == nil {
		return false
	}
	if definition.GetId() != pred.GetId() {
		// A definition above the merge may write the phi's variable, but only
		// when no read of the phi can happen on the way to the edge: the
		// definition has to dominate the edge, and the phi's block must not
		// dominate the definition, or the definition would sit inside the
		// loop that reads the phi.
		if !e.blockDominates(definition.GetId(), pred.GetId()) || e.blockDominates(block.GetId(), definition.GetId()) {
			return false
		}
	}
	if callEdge {
		// A direct call with a single edge reader can write its
		// declared result directly to the destination.
		call, ok := value.(*ssa.Call)
		if !ok || definition.GetId() != pred.GetId() || e.p == nil || e.p.pointerSize != 8 ||
			len(pred.Succs) != 1 || len(pred.Insts) == 0 {
			return false
		}
		last, _ := e.fn.GetInstructionById(pred.Insts[len(pred.Insts)-1])
		if _, ok := last.(*ssa.Jump); !ok {
			return false
		}
		dst, src := e.valueType(phiID), e.valueType(incoming)
		result := e.callReturnCType(call)
		word := dst != nil && dst.Kind == TypeUInt && dst.Bits == 64 && dst.Alias == "" && sameCType(dst, result)
		text := charPointerType(dst) && charPointerType(src) && charPointerType(result)
		if !(word || text) || src == nil || src.Kind != TypePointer || src.SizeBytes() != 8 || src.Alias != "" {
			return false
		}
		uses := e.live[incoming]
		if len(uses) != 1 || !uses[0].edge || uses[0].at != phiID || uses[0].block != pred.GetId() {
			return false
		}
		for _, userID := range ssa.UserIDs(value) {
			if userID != phiID && !e.deadPhis[userID] {
				return false
			}
		}
		return !e.blockReadsAfter(pred, incoming, phiID)
	}
	// Every other reader has to run after the definition in the same block:
	// it then reads the renamed variable at a point where it still holds this
	// value. A reader in a later block could see a phi redefinition instead.
	position := -1
	if definition.GetId() == pred.GetId() {
		for index, id := range pred.Insts {
			if id == incoming {
				position = index
				break
			}
		}
		if position < 0 {
			return false
		}
	}
	users := ssa.UserIDs(value)
	var afterIDs map[int64]bool
	if len(users) > 1 {
		afterIDs = make(map[int64]bool, len(pred.Insts)-position)
		for _, id := range pred.Insts[position+1:] {
			afterIDs[id] = true
		}
	}
	for _, userID := range users {
		if userID == phiID {
			continue
		}
		if position < 0 {
			return false
		}
		if afterIDs != nil {
			if !afterIDs[userID] {
				return false
			}
			continue
		}
		if len(pred.Insts) == 0 || pred.Insts[len(pred.Insts)-1] != userID {
			return false
		}
	}
	if e.blockReadsAfter(pred, incoming, phiID) {
		return false
	}
	return true
}

// blockReadsAfter reports a read of phiID in block after the instruction that
// defines incoming.
func (e *ssaEmitter) blockReadsAfter(block *ssa.BasicBlock, incoming, phiID int64) bool {
	position := -1
	for index, id := range block.Insts {
		if id == incoming {
			position = index
			break
		}
	}
	if position < 0 {
		return true
	}
	for _, id := range block.Insts[position+1:] {
		for _, operand := range e.instructionReads(id) {
			if e.expressionReads(operand, phiID, 0) {
				return true
			}
		}
	}
	if block.Condition != 0 {
		if condition, ok := e.fn.GetValueById(block.Condition); ok && condition != nil {
			if e.expressionReads(condition, phiID, 0) {
				return true
			}
		}
	}
	return false
}

// phiRenameBlocked reports a phi that cannot take another value's name: a self
// edge keeps its previous value, and a sibling phi that copies this one on the
// same edge would read the new value instead of the old one.
func (e *ssaEmitter) phiRenameBlockedSet(block *ssa.BasicBlock) map[int64]bool {
	blocked := make(map[int64]bool)
	phiIDs := make(map[int64]bool, len(block.Phis))
	for _, id := range block.Phis {
		phiIDs[id] = true
	}
	for _, otherID := range block.Phis {
		other, ok := e.fn.GetValueById(otherID)
		if !ok || other == nil {
			continue
		}
		otherPhi, ok := other.(*ssa.Phi)
		if !ok {
			continue
		}
		for _, edge := range otherPhi.Edge {
			if target := e.resolveAlias(edge); phiIDs[target] {
				blocked[target] = true
			}
		}
	}
	return blocked
}

// expressionReads reports that rendering value spells target. A value that
// renders as its own name hides its operands; an inlined value does not, so a
// statement that inlines an increment reads the variable that increment writes.
func (e *ssaEmitter) expressionReads(value ssa.Value, target int64, depth int) bool {
	if value == nil || target == 0 {
		return false
	}
	id := value.GetId()
	if id == target || e.phiEdgeNames[id] == target {
		return true
	}
	if depth > maxInlineNesting+2 {
		// Too deep to prove otherwise: a read is the safe answer.
		return true
	}
	if e.loadResultIDs[id] {
		return false
	}
	switch value.(type) {
	case *ssa.ConstInst, *ssa.Parameter, *ssa.Undefined, *ssa.Phi, *ssa.Function, *ssa.ExternLib:
		return false
	}
	if e.named[id] && !e.inlineIDs[id] {
		// The statement renders the name and nothing else.
		return false
	}
	for _, operand := range value.GetValues() {
		if e.expressionReads(operand, target, depth+1) {
			return true
		}
	}
	return false
}

// instructionReads returns the values an instruction reads. A branch keeps its
// condition outside the value interface, and a later branch is exactly where a
// renamed increment shows up.
func (e *ssaEmitter) instructionReads(id int64) []ssa.Value {
	instruction, ok := e.fn.GetInstructionById(id)
	if !ok || instruction == nil {
		return nil
	}
	switch typed := instruction.(type) {
	case *ssa.If:
		if condition, ok := e.fn.GetValueById(typed.Cond); ok && condition != nil {
			return []ssa.Value{condition}
		}
		return nil
	case *ssa.Switch:
		if condition, ok := e.fn.GetValueById(typed.Cond); ok && condition != nil {
			return []ssa.Value{condition}
		}
		return nil
	}
	value, ok := instruction.(ssa.Value)
	if !ok || value == nil {
		return nil
	}
	return value.GetValues()
}

// instructionValue returns the SSA value of an instruction id, or nil.
func (e *ssaEmitter) instructionValue(id int64) ssa.Value {
	instruction, ok := e.fn.GetInstructionById(id)
	if !ok || instruction == nil {
		return nil
	}
	value, _ := instruction.(ssa.Value)
	return value
}

// aliasReaches reports that following aliases from id arrives at target.
func (e *ssaEmitter) aliasReaches(id, target int64) bool {
	seen := make(map[int64]bool)
	for depth := 0; depth < 32; depth++ {
		if id == target {
			return true
		}
		if seen[id] {
			return false
		}
		seen[id] = true
		next, ok := e.aliasIDs[id]
		if !ok {
			return false
		}
		id = next
	}
	return false
}

// resolveAlias follows coalesced names to the value that defines the text.
func (e *ssaEmitter) resolveAlias(id int64) int64 {
	for depth := 0; depth < 16; depth++ {
		next, ok := e.aliasIDs[id]
		if !ok || next == id {
			return id
		}
		id = next
	}
	return id
}

// planPureCopies aliases a value whose assignment is exactly another value's
// name. Such a cast carries no conversion: the declared type already equals the
// source type, so every use can read the source directly and the copy's
// statement and declaration disappear.
func (e *ssaEmitter) planPureCopies() {
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, id := range block.Insts {
			if !e.named[id] || e.aliasIDs[id] != 0 || e.deadPhis[id] || e.loadResultIDs[id] {
				// A load result is written by its memory effect; aliasing the
				// name would leave the effect assigning an undeclared variable.
				continue
			}
			cast, ok := ssa.ToTypeCast(e.instructionValue(id))
			if !ok {
				continue
			}
			inner, ok := e.fn.GetValueById(cast.Value)
			if !ok || inner == nil {
				continue
			}
			if _, isConstant := inner.(*ssa.ConstInst); isConstant {
				// vX = 0 is not a copy of a value.
				continue
			}
			// The rendered right side must be just the inner name, and the C
			// types must match exactly; a width or signedness conversion would
			// change every use if the name were substituted.
			if !sameCType(e.valueType(id), e.exprCType(inner)) {
				continue
			}
			if !sameCType(e.cType(e.instructionValue(id).GetType()), e.cType(inner.GetType())) {
				continue
			}
			if !e.textNamesValue(inner) {
				continue
			}
			anchor := e.resolveAlias(inner.GetId())
			if anchor == id {
				continue
			}
			e.aliasIDs[id] = anchor
			e.named[id] = false
		}
	}
}

// textNamesValue reports that expression renders inner as a bare name.
func (e *ssaEmitter) textNamesValue(inner ssa.Value) bool {
	if inner == nil {
		return false
	}
	id := inner.GetId()
	if _, aliased := e.aliasIDs[id]; aliased {
		return true
	}
	if e.named[id] {
		return true
	}
	if _, bound := e.paramNames[id]; bound {
		return true
	}
	return e.valueName(id) == "frame"
}

// planTemporaryReuse gives a value the name of an earlier value in the same
// block when their live ranges do not touch. A name that is dead before the
// next definition starts is free: C scope is the whole function, so reusing it
// removes one declaration without moving any statement. Only values read
// exclusively from this block qualify, so a branch or an edge never observes a
// name after it has been overwritten.
// nameSlot is a reusable C name and the last position that still reads it.
type nameSlot struct {
	end  int
	name string
}

// pickFreeName returns a name that is dead at position and moves its end to the
// new live end, so a later value cannot take a name that is still live.
func pickFreeName(slots []*nameSlot, position, end int) (string, bool) {
	for _, slot := range slots {
		if slot.end < position {
			slot.end = end
			return slot.name, true
		}
	}
	return "", false
}

// A reader that is inlined consumes its operands at its last use. Work
// backwards so an entire expression keeps those operands live until the
// statement that evaluates it. A use outside the block, on an edge, or
// in a movable load has no fixed local instruction at which to free a name.
func (e *ssaEmitter) temporaryUseEnds(block *ssa.BasicBlock, position map[int64]int) []int {
	ends := make([]int, len(block.Insts))
	for i := len(block.Insts) - 1; i >= 0; i-- {
		id := block.Insts[i]
		end := i
		for _, use := range e.live[id] {
			at, ok := position[use.at]
			if !ok || use.block != block.GetId() || use.edge || use.effect || at <= i || e.hoistedIDs[use.at] {
				end = len(block.Insts)
				break
			}
			if e.inlineIDs[use.at] || e.inlineLoads[use.at] {
				at = ends[at]
			}
			if at > end {
				end = at
			}
		}
		ends[i] = end
	}
	return ends
}

func (e *ssaEmitter) planTemporaryReuse() {
	e.reusedNames = 0
	// The original use list omits readers redirected by value numbering.
	anchors := make(map[int64]bool, len(e.aliasIDs))
	for _, id := range e.aliasIDs {
		anchors[id] = true
	}
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		position := make(map[int64]int, len(block.Insts))
		for index, id := range block.Insts {
			position[id] = index
		}
		ends := e.temporaryUseEnds(block, position)
		free := make(map[string][]*nameSlot)
		for index, id := range block.Insts {
			if !e.named[id] || e.aliasIDs[id] != 0 || e.deadPhis[id] || e.inlineIDs[id] {
				continue
			}
			if _, isPhi := e.instructionValue(id).(*ssa.Phi); isPhi {
				continue
			}
			value, ok := e.fn.GetValueById(id)
			if !ok || value == nil {
				continue
			}
			if _, isParam := value.(*ssa.Parameter); isParam {
				continue
			}
			// A parameter's name and type belong to the signature. Even when
			// a phi uses it, it is never a free temporary slot.
			if e.phiEdgeNames[id] != 0 || e.isParamName(e.valueName(id)) {
				continue
			}
			end := ends[index]
			if end >= len(block.Insts) || anchors[id] || e.hoistedIDs[id] {
				continue
			}
			key := CTypeName(e.valueType(id))
			if name, ok := pickFreeName(free[key], index, end); ok {
				e.valueNames[id] = name
				e.reusedNames++
				continue
			}
			free[key] = append(free[key], &nameSlot{end: end, name: e.valueName(id)})
		}
	}
	if e.reusedNames > 0 {
		e.resetAddrCache()
	}
}
