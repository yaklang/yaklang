package csource

import (
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// LowIR gives every intermediate a fresh id even when the operation repeats the
// same operands, so one computation can appear as several identical
// assignments. Function-level value numbering folds those repeats onto one
// value.
//
// A repeat may only reference the first value when that value is computed on
// every path that reaches the repeat. Inside one block the first instruction
// comes first; across blocks the first block has to dominate. A group whose
// occurrences sit in sibling branches is computed once in the nearest common
// dominator instead: the operands dominate that block by construction, so the
// value can move up and every branch reads the same variable.

// numberedValue reports a pure value whose text is a function of its operands
// only. Loads, calls and phis keep their identity: memory and side effects can
// change between two otherwise equal evaluations.
func numberedValue(value ssa.Value) bool {
	switch typed := value.(type) {
	case *ssa.TypeCast, *ssa.UnOp:
		return true
	case *ssa.BinOp:
		return typed.Op != ssa.OpDiv && typed.Op != ssa.OpMod
	}
	return false
}

// numberKey identifies one computed value by its structure: the operation, the
// canonical key of each operand and the type it is rendered with. Two values
// whose intermediate SSA ids differ still hash equal when they compute the
// same expression, which is the repeat this pass exists to fold.
func (e *ssaEmitter) numberKey(value ssa.Value) string {
	if value == nil {
		return ""
	}
	if key, ok := e.keyCache[value.GetId()]; ok {
		return key
	}
	key := ""
	switch typed := value.(type) {
	case *ssa.TypeCast:
		inner, ok := e.fn.GetValueById(typed.Value)
		if !ok || inner == nil {
			return ""
		}
		key = "C(" + e.numberKey(inner) + "):" + e.numberType(value)
	case *ssa.BinOp:
		left, ok := e.fn.GetValueById(typed.X)
		if !ok || left == nil {
			return ""
		}
		right, ok := e.fn.GetValueById(typed.Y)
		if !ok || right == nil {
			return ""
		}
		key = "B(" + string(typed.Op) + "," + e.numberKey(left) + "," + e.numberKey(right) + "):" + e.numberType(value)
	case *ssa.UnOp:
		inner, ok := e.fn.GetValueById(typed.X)
		if !ok || inner == nil {
			return ""
		}
		key = "U(" + string(typed.Op) + "," + e.numberKey(inner) + "):" + e.numberType(value)
	default:
		// A leaf keeps its identity: a parameter, a load result, a phi, a
		// call or a constant is not interchangeable with another one.
		key = "L" + strconv.FormatInt(value.GetId(), 10)
	}
	e.keyCache[value.GetId()] = key
	return key
}

// numberType is the target type part of a value-numbering key.
func (e *ssaEmitter) numberType(value ssa.Value) string {
	var builder strings.Builder
	builder.WriteString(CTypeName(e.valueType(value.GetId())))
	if typ := value.GetType(); typ != nil {
		builder.WriteByte('|')
		builder.WriteString(typ.String())
	}
	return builder.String()
}

// valueOccurrence is one named computation of a key, in block order.
type valueOccurrence struct {
	id    int64
	block int64
	pos   int
}

// planValueNumbering groups the named pure values by key and aliases every
// repeat onto the first one. A group in one block keeps the first statement in
// place. A group in several blocks is computed once in the nearest common
// dominator, which must not itself contain an occurrence.
func (e *ssaEmitter) planValueNumbering() {
	if e.aliasIDs == nil {
		e.aliasIDs = make(map[int64]int64)
	}
	e.hoistedIDs = make(map[int64]bool)
	e.hoisted = make(map[int64][]*ssa.Value)
	e.dedupPairs = 0
	e.keyCache = make(map[int64]string)
	dominators := e.blockDominators()
	e.dominators = dominators
	if dominators == nil {
		return
	}
	groups := make(map[string][]valueOccurrence)
	for _, blockID := range e.fn.Blocks {
		block, ok := e.fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for pos, id := range block.Insts {
			value, ok := e.fn.GetValueById(id)
			if !ok || value == nil || !numberedValue(value) {
				continue
			}
			if e.loadResultIDs[id] || !e.named[id] || e.aliasIDs[id] != 0 {
				continue
			}
			key := e.numberKey(value)
			if key == "" {
				continue
			}
			groups[key] = append(groups[key], valueOccurrence{id: id, block: blockID, pos: pos})
		}
	}
	for _, occurrences := range groups {
		if len(occurrences) < 2 {
			continue
		}
		e.mergeOccurrences(occurrences, dominators)
	}
}

// mergeOccurrences folds one group onto a single variable name.
func (e *ssaEmitter) mergeOccurrences(occurrences []valueOccurrence, dominators map[int64]map[int64]bool) {
	sort.Slice(occurrences, func(i, j int) bool { return occurrences[i].id < occurrences[j].id })
	first := occurrences[0]
	sameBlock := true
	for _, occurrence := range occurrences[1:] {
		if occurrence.block != first.block {
			sameBlock = false
			break
		}
	}
	if sameBlock {
		// The first instruction in the block runs before every repeat, so the
		// statement stays where it is.
		for _, occurrence := range occurrences[1:] {
			e.alias(occurrence.id, first.id)
		}
		return
	}
	common := lcaBlocks(occurrences, dominators)
	if common == 0 {
		return
	}
	for _, occurrence := range occurrences {
		if occurrence.block == common {
			// The value is used in the dominator block itself, possibly
			// before a statement could be placed at its end. Leave the
			// group alone rather than reorder a read before its write.
			return
		}
	}
	value, ok := e.fn.GetValueById(first.id)
	if !ok || value == nil || !e.operandsDominate(value, common, dominators) {
		return
	}
	e.hoistedIDs[first.id] = true
	e.hoisted[common] = append(e.hoisted[common], &value)
	for _, occurrence := range occurrences[1:] {
		e.alias(occurrence.id, first.id)
	}
}

// alias makes a repeat share the canonical value's variable.
func (e *ssaEmitter) alias(id, canonical int64) {
	if id == canonical || e.aliasIDs[id] != 0 {
		return
	}
	e.aliasIDs[id] = canonical
	e.named[id] = false
	e.valueNames[id] = e.valueName(canonical)
	e.dedupPairs++
}

// lcaBlocks returns the deepest block that dominates every occurrence, or 0
// when the group has no reachable common dominator.
func lcaBlocks(occurrences []valueOccurrence, dominators map[int64]map[int64]bool) int64 {
	sets := make([]map[int64]bool, 0, len(occurrences))
	for _, occurrence := range occurrences {
		set := dominators[occurrence.block]
		if set == nil {
			return 0
		}
		sets = append(sets, set)
	}
	var best int64
	bestDepth := -1
	for candidate := range sets[0] {
		present := true
		for _, set := range sets[1:] {
			if !set[candidate] {
				present = false
				break
			}
		}
		if !present {
			continue
		}
		depth := len(dominators[candidate])
		if depth > bestDepth {
			best, bestDepth = candidate, depth
		}
	}
	return best
}

// operandsDominate reports that every operand of the value is available in the
// block the value is hoisted to.
func (e *ssaEmitter) operandsDominate(value ssa.Value, block int64, dominators map[int64]map[int64]bool) bool {
	set := dominators[block]
	if set == nil {
		return false
	}
	for _, operand := range value.GetValues() {
		if operand == nil {
			continue
		}
		if operand.GetId() == 0 {
			continue
		}
		def := operand.GetBlock()
		if def == nil {
			// A constant or a parameter has no block and is always available.
			continue
		}
		if def.GetId() == block {
			continue
		}
		if !set[def.GetId()] {
			return false
		}
	}
	return true
}

// blockDominators computes the dominator set of every reachable block. The
// answer is nil when the graph has no entry, so value numbering stays off
// rather than risking a read of a value that was never written.
func (e *ssaEmitter) blockDominators() map[int64]map[int64]bool {
	entry := e.fn.EnterBlock
	if entry == 0 {
		return nil
	}
	ids := make([]int64, 0, len(e.fn.Blocks))
	present := make(map[int64]bool, len(e.fn.Blocks))
	for _, id := range e.fn.Blocks {
		ids = append(ids, id)
		present[id] = true
	}
	if !present[entry] {
		return nil
	}
	dominators := make(map[int64]map[int64]bool, len(ids))
	all := make(map[int64]bool, len(ids))
	for _, id := range ids {
		all[id] = true
		if id == entry {
			dominators[id] = map[int64]bool{entry: true}
		} else {
			dominators[id] = cloneSet(all)
		}
	}
	changed := true
	for round := 0; changed && round < len(ids)+2; round++ {
		changed = false
		for _, id := range ids {
			if id == entry {
				continue
			}
			block, ok := e.fn.GetBasicBlockByID(id)
			if !ok || block == nil {
				continue
			}
			var next map[int64]bool
			for _, predID := range block.Preds {
				predSet, ok := dominators[predID]
				if !ok {
					continue
				}
				if next == nil {
					next = cloneSet(predSet)
				} else {
					next = intersectSet(next, predSet)
				}
			}
			if next == nil {
				// Unreachable block: it only dominates itself.
				next = map[int64]bool{}
			}
			next[id] = true
			if !sameSet(next, dominators[id]) {
				dominators[id] = next
				changed = true
			}
		}
	}
	return dominators
}

func cloneSet(source map[int64]bool) map[int64]bool {
	out := make(map[int64]bool, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}

func intersectSet(left, right map[int64]bool) map[int64]bool {
	out := make(map[int64]bool, len(left))
	for key := range left {
		if right[key] {
			out[key] = true
		}
	}
	return out
}

func sameSet(left, right map[int64]bool) bool {
	if len(left) != len(right) {
		return false
	}
	for key := range left {
		if !right[key] {
			return false
		}
	}
	return true
}

// aliasText reports the variable a merged value shares.
func (e *ssaEmitter) aliasText(value ssa.Value) (string, bool) {
	if value == nil {
		return "", false
	}
	id := value.GetId()
	if _, ok := e.aliasIDs[id]; !ok {
		return "", false
	}
	if e.resolving[id] {
		return "", false
	}
	e.resolving[id] = true
	defer delete(e.resolving, id)
	anchor := e.resolveAlias(id)
	if anchor == id {
		return "", false
	}
	if e.named[anchor] {
		return e.valueName(anchor), true
	}
	if _, bound := e.paramNames[anchor]; bound {
		return e.valueName(anchor), true
	}
	if e.valueName(anchor) == "frame" {
		return "frame", true
	}
	anchorValue, ok := e.fn.GetValueById(anchor)
	if !ok || anchorValue == nil {
		return "", false
	}
	text := e.valueExpression(anchorValue, 0)
	if text == "" {
		return "", false
	}
	return text, true
}

// cseEntry is one emitted expression a later statement can reuse.
type cseEntry struct {
	name  string
	block int64
	typ   *CType
}

// cachedExpression returns the variable that already holds text when that
// variable is available at the current block. Reusing it evaluates the
// expression once and drops every cast inside it.
func (e *ssaEmitter) cachedExpression(text string, target *CType) (string, bool) {
	if text == "" {
		return "", false
	}
	entry, ok := e.cseValues[text]
	if !ok {
		return "", false
	}
	if entry.block != e.curBlock {
		set := e.dominators[e.curBlock]
		if set == nil || !set[entry.block] {
			return "", false
		}
	}
	e.dedupPairs++
	return assignText(target, entry.typ, entry.name), true
}

// rememberExpression records a named pure value as the holder of its text.
func (e *ssaEmitter) rememberExpression(text string, value ssa.Value) {
	if text == "" || value == nil || e.cseValues == nil {
		return
	}
	if isSimpleText(text) {
		// A bare name or a literal needs no second variable.
		return
	}
	id := value.GetId()
	if !e.named[id] || e.aliasIDs[id] != 0 {
		return
	}
	if _, exists := e.cseValues[text]; exists {
		return
	}
	e.cseValues[text] = cseEntry{name: e.valueName(id), block: e.curBlock, typ: e.valueType(id)}
}

// isSimpleText reports a rendered expression that is not worth a cache entry.
func isSimpleText(text string) bool {
	for index := 0; index < len(text); index++ {
		switch text[index] {
		case '(', ' ', '+', '-', '&', '|', '^', '~', '*', '/', '%', '<', '>', '=', '!':
			return false
		}
	}
	return true
}
