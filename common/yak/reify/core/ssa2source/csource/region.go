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
	// loopHeader is the header of the loop this region is the body of; a jump
	// to it continues the loop and one to breakTarget leaves it.
	loopHeader  int64
	breakTarget int64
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
	e.emitSequenceWith(seq, exit, 0, 0)
}

// emitSequenceWith is emitSequence for a loop body: a jump to loopHeader keeps
// the loop running and one to breakTarget leaves it.
func (e *ssaEmitter) emitSequenceWith(seq []int64, exit, loopHeader, breakTarget int64) {
	e.regions = append(e.regions, &region{seq: seq, exit: exit, loopHeader: loopHeader, breakTarget: breakTarget})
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
		if e.isLoopHeader(id) {
			if next, ok := e.emitStructuredLoop(block, seq, index, exit); ok {
				index = next
				continue
			}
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
	if e.emitRunningArm(block, ifInstruction, conditionValue, seq, index, inSeq) {
		return index, true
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

// emitIfElse writes the structured branch and its arms at the current depth.
// An arm that has no block of its own only jumps to the join, so the branch
// keeps the other arm alone: the condition flips instead of the braces
// growing an empty half.
func (e *ssaEmitter) emitIfElse(block *ssa.BasicBlock, ifInstruction *ssa.If, conditionValue ssa.Value, join int64, trueSet, falseSet map[int64]bool) {
	condition := e.expression(conditionValue)
	header := e.body.Len()
	// An arm that is the join itself has nothing to run: only its copies stay.
	// A folded return also has an empty set, but it states a return, so the
	// empty arm still belongs in the braces.
	trueJoins := ifInstruction.True == join
	falseJoins := ifInstruction.False == join
	if trueJoins && falseJoins {
		for _, line := range e.edgeCopyLines(block.GetId(), join) {
			e.writeStatement(line)
		}
		return
	}
	if trueJoins {
		e.writeStatement(e.pad() + "if (!(" + condition + ")) {")
		e.flushLineNotes()
		e.markSource(header, e.body.Len(), ifInstruction.GetId())
		e.emitArm(block, ifInstruction.False, join, falseSet)
		e.writeStatement(e.pad() + "}")
		return
	}
	e.writeStatement(e.pad() + "if (" + condition + ") {")
	e.flushLineNotes()
	e.markSource(header, e.body.Len(), ifInstruction.GetId())
	e.emitArm(block, ifInstruction.True, join, trueSet)
	if falseJoins {
		e.writeStatement(e.pad() + "}")
		return
	}
	e.writeStatement(e.pad() + "} else {")
	e.emitArm(block, ifInstruction.False, join, falseSet)
	e.writeStatement(e.pad() + "}")
}

// emitRunningArm writes the branch whose taken arm leaves and whose other arm
// runs on in place. The leaving arm becomes the body of a negated if and the
// running arm follows the braces, so the jump the leaving arm used to carry
// disappears. The arm owns its blocks: every entry comes from the branch, so
// hoisting them in front of the running arm cannot reorder anything the other
// path observes.
func (e *ssaEmitter) emitRunningArm(block *ssa.BasicBlock, ifInstruction *ssa.If, conditionValue ssa.Value, seq []int64, index int, inSeq map[int64]bool) bool {
	if index+1 >= len(seq) {
		return false
	}
	if ifInstruction.True != seq[index+1] {
		return false
	}
	region, ok := e.ownedRegion(ifInstruction.False, block.GetId(), ifInstruction.True, inSeq)
	if !ok || len(region) == 0 {
		return false
	}
	seqCopy := make([]int64, 0, len(region))
	for _, id := range seq {
		if region[id] {
			seqCopy = append(seqCopy, id)
		}
	}
	if len(seqCopy) != len(region) {
		// A block of the arm lives outside this sequence; the flat form is the
		// only one that keeps it.
		return false
	}
	header := e.body.Len()
	e.writeStatement(e.pad() + "if (!(" + e.expression(conditionValue) + ")) {")
	e.flushLineNotes()
	e.markSource(header, e.body.Len(), ifInstruction.GetId())
	e.indent++
	e.emitSequenceWith(seqCopy, ifInstruction.True, 0, 0)
	e.indent--
	e.writeStatement(e.pad() + "}")
	return true
}

// ownedRegion collects the blocks one arm owns: those reachable from start
// whose every entry is the branch or another block of the arm. A block the
// other arm can also reach is not owned, and the arm keeps its jump. The entry
// check runs after the arm is complete: a predecessor that the arm reaches
// later is still an entry from inside.
func (e *ssaEmitter) ownedRegion(start, branch, other int64, inSeq map[int64]bool) (map[int64]bool, bool) {
	region := make(map[int64]bool)
	queue := []int64{start}
	for len(queue) > 0 {
		id := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if id == 0 || id == other || region[id] {
			continue
		}
		block, ok := e.blocks[id]
		if !ok || block == nil || e.emitted[id] || e.tailReturn[id] || !inSeq[id] {
			return nil, false
		}
		region[id] = true
		for _, succ := range e.successorsInEmission(block) {
			if succ == other || region[succ] {
				continue
			}
			queue = append(queue, succ)
		}
	}
	for id := range region {
		for _, pred := range e.predecessorsOf(id) {
			if pred != branch && !region[pred] && pred != other {
				return nil, false
			}
		}
	}
	return region, true
}

// isLoopHeader reports a block with a back edge that it dominates.
func (e *ssaEmitter) isLoopHeader(id int64) bool {
	return len(e.latchesOf(id)) != 0
}

// latchesOf lists the blocks with a back edge to header.
func (e *ssaEmitter) latchesOf(header int64) []int64 {
	var latches []int64
	for _, id := range e.fn.Blocks {
		block, ok := e.blocks[id]
		if !ok || block == nil || id == header {
			continue
		}
		for _, succ := range e.successorsInEmission(block) {
			if succ == header && e.blockDominates(header, id) {
				latches = append(latches, id)
				break
			}
		}
	}
	return latches
}

// naturalLoop is the set of blocks that repeat with the latch: the header plus
// every block that reaches the latch without passing the header.
func (e *ssaEmitter) naturalLoop(header, latch int64) map[int64]bool {
	body := map[int64]bool{header: true}
	stack := []int64{latch}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if id == header || body[id] {
			continue
		}
		body[id] = true
		for _, pred := range e.predecessorsOf(id) {
			if !body[pred] {
				stack = append(stack, pred)
			}
		}
	}
	return body
}

// emitStructuredLoop turns a single-exit natural loop into while (1): the back
// edge becomes the end of the brace body and the exit becomes break. A loop
// with more than one exit target keeps its jumps, because a break cannot name
// an arbitrary target and the extra gotos would cost more than the loop saves.
func (e *ssaEmitter) emitStructuredLoop(block *ssa.BasicBlock, seq []int64, index int, exit int64) (int, bool) {
	header := block.GetId()
	latches := e.latchesOf(header)
	if len(latches) != 1 {
		return 0, false
	}
	body := e.naturalLoop(header, latches[0])
	if len(body) < 2 {
		return 0, false
	}
	positions := make(map[int64]int, len(seq))
	for position, id := range seq {
		positions[id] = position
	}
	end := index
	for id := range body {
		position, ok := positions[id]
		if !ok || e.emitted[id] || e.tailReturn[id] {
			return 0, false
		}
		if position > end {
			end = position
		}
	}
	for position := index; position <= end; position++ {
		if !body[seq[position]] {
			return 0, false
		}
	}
	breakTarget := exit
	if end+1 < len(seq) {
		breakTarget = seq[end+1]
	}
	if breakTarget == 0 {
		return 0, false
	}
	// Single exit: every edge out of the body reaches the block after it, so
	// each one is a break and no new goto appears.
	for id := range body {
		bodyBlock, ok := e.blocks[id]
		if !ok || bodyBlock == nil {
			return 0, false
		}
		for _, succ := range e.successorsInEmission(bodyBlock) {
			if body[succ] || succ == breakTarget {
				continue
			}
			return 0, false
		}
	}
	loopSeq := make([]int64, 0, len(body))
	for position := index; position <= end; position++ {
		loopSeq = append(loopSeq, seq[position])
	}
	e.writeStatement(e.pad() + "while (1) {")
	e.emitSequenceWith(loopSeq, 0, header, breakTarget)
	e.writeStatement(e.pad() + "}")
	return end, true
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
		if e.tailReturn[id] {
			// A fixed return needs no block: the edge that reaches it states
			// the return, so the arm closes there.
			continue
		}
		if e.emitted[id] {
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
			if succ == join || set[succ] || e.tailReturn[succ] {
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
