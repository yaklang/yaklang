package csource

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// The structured driver emits a function as nested brace regions instead of a
// flat block list. A branch whose two arms both end at the same block becomes
// if/else, the arms nest inside the braces, and the join continues the region:
// the jumps that the flat layout needed disappear, together with their labels.
// Every shape the driver cannot prove closed falls back to the flat emission
// with explicit gotos, so the output stays valid C.

// region is one brace body being emitted: its blocks in emission order, the
// block control leaves through when the body ends, and the position reached.
type region struct {
	seq   []int64
	exit  int64
	index int
}

// emitStructuredBody renders every block of the function, nesting the regions
// it can and leaving the rest as jumps.
func (e *ssaEmitter) emitStructuredBody() {
	e.emitted = make(map[int64]bool, len(e.fn.Blocks))
	e.regions = nil
	e.emitSequence(append([]int64(nil), e.fn.Blocks...), 0)
}

// emitSequence emits one brace body: the blocks of seq, in order, until the
// sequence ends. exit is the block the body falls out to, or 0 for the
// function body.
func (e *ssaEmitter) emitSequence(seq []int64, exit int64) {
	e.regions = append(e.regions, &region{seq: seq, exit: exit})
	defer func() { e.regions = e.regions[:len(e.regions)-1] }()
	e.indent = len(e.regions) - 1
	for index := 0; index < len(seq); index++ {
		if e.ctx.Err() != nil {
			return
		}
		id := seq[index]
		if e.emitted[id] || e.tailReturn[id] {
			continue
		}
		block, ok := e.blocks[id]
		if !ok || block == nil {
			continue
		}
		e.emitted[id] = true
		current := e.regions[len(e.regions)-1]
		current.index = index
		terminator := e.emitBlockContents(block)
		if terminator == nil {
			continue
		}
		if join, ok := e.emitStructuredIf(block, terminator, seq, index, exit); ok {
			// The arms were emitted inside the braces; the join continues the
			// sequence. The loop increment lands on it, so step back one.
			index = join - 1
			continue
		}
		start := e.body.Len()
		e.emitFlatTerminator(block, terminator)
		e.flushLineNotes()
		e.markSource(start, e.body.Len(), terminator.GetId())
	}
}

// emitFlatTerminator writes a block transfer the driver does not structure.
func (e *ssaEmitter) emitFlatTerminator(block *ssa.BasicBlock, terminator ssa.Instruction) {
	switch typed := terminator.(type) {
	case *ssa.If:
		e.branch(block, typed)
	case *ssa.Jump:
		target, _ := e.fn.GetBasicBlockByID(typed.To)
		e.edge(block, target)
	case *ssa.Return:
		e.returnValue(typed)
	}
}

// emitStructuredIf turns a branch into if/else when both arms are closed
// regions that end at the same join. It reports the join's position so the
// sequence continues there.
func (e *ssaEmitter) emitStructuredIf(block *ssa.BasicBlock, terminator ssa.Instruction, seq []int64, index int, exit int64) (int, bool) {
	ifInstruction, ok := terminator.(*ssa.If)
	if !ok {
		return 0, false
	}
	conditionValue, ok := e.fn.GetValueById(ifInstruction.Cond)
	if !ok || conditionValue == nil {
		return 0, false
	}
	inSeq := make(map[int64]bool, len(seq))
	for _, id := range seq {
		inSeq[id] = true
	}
	for _, join := range e.joinCandidates(block, ifInstruction.True, ifInstruction.False) {
		if join == block.GetId() {
			continue
		}
		if join != exit && e.emitted[join] {
			// The join already ran; falling into it again would re-run it.
			continue
		}
		position := len(seq)
		if join != exit {
			position = -1
			for i := index + 1; i < len(seq); i++ {
				if seq[i] == join {
					position = i
					break
				}
			}
			if position < 0 {
				continue
			}
		}
		trueSet, ok := e.armRegion(ifInstruction.True, block.GetId(), join)
		if !ok {
			continue
		}
		falseSet, ok := e.armRegion(ifInstruction.False, block.GetId(), join)
		if !ok {
			continue
		}
		if !e.armsFit(trueSet, falseSet, inSeq, seq, index, position) {
			continue
		}
		e.emitIfElse(block, ifInstruction, conditionValue, join, trueSet, falseSet)
		return position, true
	}
	return 0, false
}

// armsFit checks that both arms are part of this sequence, do not overlap, and
// cover every block the sequence would otherwise skip over before the join.
func (e *ssaEmitter) armsFit(trueSet, falseSet map[int64]bool, inSeq map[int64]bool, seq []int64, index, position int) bool {
	for id := range trueSet {
		if !inSeq[id] || e.emitted[id] || falseSet[id] {
			return false
		}
	}
	for id := range falseSet {
		if !inSeq[id] || e.emitted[id] || trueSet[id] {
			return false
		}
	}
	for i := index + 1; i < position; i++ {
		id := seq[i]
		if !trueSet[id] && !falseSet[id] {
			return false
		}
	}
	return true
}

// emitIfElse writes the structured branch and both arms at the current depth.
func (e *ssaEmitter) emitIfElse(block *ssa.BasicBlock, ifInstruction *ssa.If, conditionValue ssa.Value, join int64, trueSet, falseSet map[int64]bool) {
	condition := e.expression(conditionValue)
	header := e.body.Len()
	e.writeStatement(e.pad() + "if (" + condition + ") {")
	e.flushLineNotes()
	e.markSource(header, e.body.Len(), ifInstruction.GetId())
	e.emitArm(block, ifInstruction.True, join, trueSet)
	e.writeStatement(e.pad() + "} else {")
	e.emitArm(block, ifInstruction.False, join, falseSet)
	e.writeStatement(e.pad() + "}")
}

// emitArm writes one arm of a structured branch: the copies the arm's block
// needs, then its blocks, then the copies that hand control to the join.
func (e *ssaEmitter) emitArm(from *ssa.BasicBlock, arm, join int64, set map[int64]bool) {
	e.indent++
	defer func() { e.indent-- }()
	if arm == join {
		// The arm jumps straight to the join; only its copies run.
		for _, line := range e.edgeCopyLines(from.GetId(), join) {
			e.writeStatement(line)
		}
		return
	}
	for _, line := range e.edgeCopyLines(from.GetId(), arm) {
		e.writeStatement(line)
	}
	seq := make([]int64, 0, len(set))
	for _, id := range e.regions[len(e.regions)-1].seq {
		if set[id] {
			seq = append(seq, id)
		}
	}
	e.emitSequence(seq, join)
}

// armRegion collects the blocks an arm runs before reaching the join. It fails
// when the arm is not a closed region: an entry from outside, an exit that is
// not the join, or a block already emitted elsewhere.
func (e *ssaEmitter) armRegion(start, branch, join int64) (map[int64]bool, bool) {
	set := make(map[int64]bool)
	if start == join {
		return set, true
	}
	queue := []int64{start}
	for len(queue) > 0 {
		id := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if id == join || set[id] {
			continue
		}
		if e.emitted[id] || e.tailReturn[id] {
			return nil, false
		}
		block, ok := e.blocks[id]
		if !ok || block == nil {
			return nil, false
		}
		set[id] = true
		for _, succ := range e.successorsInEmission(block) {
			if succ == join || set[succ] {
				continue
			}
			queue = append(queue, succ)
		}
	}
	for id := range set {
		block, ok := e.blocks[id]
		if !ok || block == nil {
			return nil, false
		}
		for _, succ := range e.successorsInEmission(block) {
			if succ == join || set[succ] {
				continue
			}
			return nil, false
		}
		if id == start {
			for _, pred := range e.predecessorsOf(id) {
				if pred == branch || set[pred] {
					continue
				}
				return nil, false
			}
			continue
		}
		for _, pred := range e.predecessorsOf(id) {
			if !set[pred] {
				return nil, false
			}
		}
	}
	return set, true
}

// edgeCopyLines renders the phi copies a block transfer needs, without the
// jump itself.
func (e *ssaEmitter) edgeCopyLines(from, to int64) []string {
	lines := e.edgeLinesFor(from, to)
	kept := lines[:0]
	for _, line := range lines {
		if stringsHasPrefixGoto(line) {
			continue
		}
		kept = append(kept, line)
	}
	return kept
}

func stringsHasPrefixGoto(line string) bool {
	trimmed := line
	for len(trimmed) > 0 && (trimmed[0] == ' ' || trimmed[0] == '\t') {
		trimmed = trimmed[1:]
	}
	return len(trimmed) >= 5 && trimmed[:5] == "goto "
}
