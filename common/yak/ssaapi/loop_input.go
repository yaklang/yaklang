package ssaapi

import (
	"slices"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A loop header contains the entry value and the value brought back by the
// latch. Only restrict source searches when the CFG proves an input cannot
// contribute. Keep the IR intact for unfiltered use/definition queries.
type loopInputs struct {
	analysis      *AnalyzeContext
	header        *ssa.BasicBlock
	loop          *ssa.Loop
	counter, next int64
	first, limit  int64
}

// The condition instruction is serialized separately from its SSA operands.
func branchInstruction(block *ssa.BasicBlock) ssa.Instruction {
	if block == nil || block.ConditionInst <= 0 {
		return nil
	}
	instr, ok := block.GetInstructionById(block.ConditionInst)
	if !ok {
		return nil
	}
	if lazy, ok := ssa.ToLazyInstruction(instr); ok {
		return lazy.Self()
	}
	return instr
}

func (a *AnalyzeContext) loopInputs(phi *ssa.Phi) *loopInputs {
	if !a.HasUntilNode() || len(phi.Edge) != 2 || phi.SelectBranch > 0 || phi.IsMember() {
		return nil
	}
	block := phi.GetBlock()
	if block == nil {
		return nil
	}
	header := block
	instr, ok := branchInstruction(header).(*ssa.Loop)
	if !ok && len(phi.LoopCarriedEdges) > 0 && len(block.Succs) == 1 {
		if next, found := block.GetInstructionById(block.Succs[0]); found {
			if hb, isBlk := ssa.ToBasicBlock(next); isBlk {
				header = hb
				instr, ok = branchInstruction(header).(*ssa.Loop)
			}
		}
	}
	if !ok || len(header.Preds) != 2 {
		return nil
	}
	return &loopInputs{analysis: a, header: header, loop: instr}
}

func (l *loopInputs) literal(id int64) (int64, bool) {
	v, ok := l.header.GetValueById(id)
	if !ok || v.IsMember() {
		return 0, false
	}
	c, ok := ssa.ReachingConstant(v)
	if !ok || !c.IsInteger() {
		return 0, false
	}
	return ssa.EvalConstIntValue(c)
}

// Recognize i = start; i < bound; i++. Require the actual backedge to
// increment that very phi. Keep the arithmetic inside the range of even
// narrow signed counters. All other shapes retain both alternatives.
func (l *loopInputs) count() (int64, bool) {
	c, ok := l.header.GetValueById(l.loop.Cond)
	if !ok {
		return 0, false
	}
	if truth, known := branchTruth(c); known && !truth {
		return 0, true
	}
	cmp, ok := ssa.ToBinOp(c)
	if !ok || (cmp.Op != ssa.OpLt && cmp.Op != ssa.OpLtEq) {
		return 0, false
	}
	counter, _ := l.header.GetValueById(cmp.X)
	phi, ok := ssa.ToPhi(counter)
	if !ok || phi.GetBlock() == nil || phi.GetBlock().GetId() != l.header.GetId() || len(phi.Edge) != 2 || phi.IsMember() {
		return 0, false
	}
	first, ok := l.literal(phi.Edge[0])
	if !ok {
		return 0, false
	}
	limit, ok := l.literal(cmp.Y)
	if !ok && l.analysis != nil && supportsLiteralControl(cmp.GetProgram()) {
		a := l.analysis
		if c, known := a.controlConstant(cmp, a.getLastCauseCall(a.direct), cmp.Y); known && c.IsInteger() {
			limit, ok = c.Int64()
		}
	}
	if !ok || first < 0 || first > 127 || limit < 0 || limit > 127 {
		return 0, false
	}
	if cmp.Op == ssa.OpLtEq {
		if limit == 127 {
			return 0, false
		}
		limit++
	}
	update, _ := l.header.GetValueById(phi.Edge[1])
	add, ok := ssa.ToBinOp(update)
	if !ok || add.Op != ssa.OpAdd || add.X != phi.GetId() {
		return 0, false
	}
	step, ok := l.literal(add.Y)
	if !ok || step != 1 {
		return 0, false
	}
	l.first, l.limit, l.counter, l.next = first, limit, phi.GetId(), add.GetId()
	if first >= limit {
		return 0, true
	}
	return limit - first, true
}

// A value assigned in a block with a single incoming path cannot feed the
// latch when an enclosing guard always breaks or continues before that path.
func (l *loopInputs) excluded(v ssa.Value) bool {
	block := v.GetBlock()
	for hops := 0; hops < 8 && block != nil && len(block.Preds) == 1; hops++ {
		if block.GetId() == l.loop.Body || block.GetId() == l.header.GetId() {
			return false
		}
		pred, _ := block.GetInstructionById(block.Preds[0])
		parent, ok := ssa.ToBasicBlock(pred)
		if !ok {
			return false
		}
		branch := branchInstruction(parent)
		// When the inner body always transfers control to an enclosing
		// loop its latch is absent or has no predecessors. This sole exit
		// path can then be taken only if the first condition fails.
		if nested, ok := branch.(*ssa.Loop); ok && nested.Exit == block.GetId() {
			if len(parent.Preds) == 1 {
				if condVal, ok := parent.GetValueById(nested.Cond); ok {
					if truth, known := branchTruth(condVal); known && truth {
						return true
					}
					if cmp, ok := ssa.ToBinOp(condVal); ok {
						inner := loopInputs{header: parent, loop: nested}
						if x, xok := inner.literal(cmp.X); xok {
							if y, yok := inner.literal(cmp.Y); yok {
								switch cmp.Op {
								case ssa.OpLt:
									if x < y {
										return true
									}
								case ssa.OpLtEq:
									if x <= y {
										return true
									}
								case ssa.OpGt:
									if x > y {
										return true
									}
								case ssa.OpGtEq:
									if x >= y {
										return true
									}
								case ssa.OpEq:
									if x == y {
										return true
									}
								case ssa.OpNotEq:
									if x != y {
										return true
									}
								}
							}
						}
					}
				}
			} else if len(parent.Preds) == 2 {
				latch, _ := parent.GetInstructionById(parent.Preds[1])
				if blk, ok := ssa.ToBasicBlock(latch); ok && len(blk.Preds) == 0 {
					inner := loopInputs{header: parent, loop: nested}
					if n, known := inner.count(); known && n > 0 {
						return true
					}
				}
			}
		}
		if cond, ok := branch.(*ssa.If); ok && cond.True != cond.False {
			value, ok := parent.GetValueById(cond.Cond)
			if !ok {
				return false
			}
			truth, known := branchTruth(value)
			if cmp, ok := ssa.ToBinOp(value); !known && ok && cmp.Op == ssa.OpLt && l.counter > 0 && (cmp.X == l.counter || cmp.X == l.next) {
				if bound, ok := l.literal(cmp.Y); ok && bound >= 0 && bound <= 127 {
					first, last := l.first, l.limit-1
					if cmp.X == l.next {
						first++
						last++
					}
					truth, known = last < bound, last < bound || first >= bound
				}
			}
			if known && (truth && cond.False == block.GetId() || !truth && cond.True == block.GetId()) {
				return true
			}
		}
		block = parent
	}
	return false
}

func (a *AnalyzeContext) loopEntryInput(p *ssa.Phi, prev *Value) ssa.Value {
	l := a.loopInputs(p)
	if l == nil {
		return nil
	}
	count, known := l.count()
	if known && count == 0 {
		v, _ := a.getResolvedValue(p, p.Edge[0])
		return v
	}
	// A shift x = y; y = source() needs two iterations to transmit the
	// new y through x. A single pass reads y's entry value.
	if known && count == 1 && a.direct == TopDefAnalysis {
		if prev != nil && prev.IsPhi() {
			if dst, ok := ssa.ToPhi(prev.getValue()); ok && sameLoopCarry(p, dst) {
				v, _ := a.getResolvedValue(p, p.Edge[0])
				return v
			}
		}
	}
	if incoming, ok := a.getResolvedValue(p, p.Edge[1]); ok && l.excluded(incoming) {
		v, _ := a.getResolvedValue(p, p.Edge[0])
		return v
	}
	return nil
}

func sameLoopCarry(src, dst *ssa.Phi) bool {
	return src.GetId() != dst.GetId() && len(src.Edge) == 2 && len(dst.Edge) == 2 &&
		dst.Edge[1] == src.GetId() && src.GetProgram() == dst.GetProgram() &&
		src.GetBlock() != nil && dst.GetBlock() != nil && src.GetBlock().GetId() == dst.GetBlock().GetId()
}

func (a *AnalyzeContext) skipPhiUse(v, user *Value) bool {
	if !a.HasUntilNode() {
		return false
	}
	if !user.IsPhi() {
		if !v.IsPhi() || !isBranchOperation(user) {
			return false
		}
		first, ok := ssa.ToPhi(v.getValue())
		if !ok {
			return false
		}
		return a.excludedBranchInput(first, user)
	}
	dst, ok := ssa.ToPhi(user.getValue())
	if !ok {
		return false
	}
	if len(dst.Edge) > 2 && dst.SelectBranch > 0 {
		selected := a.selectedPhiInput(dst)
		return selected != nil && selected.GetId() != v.GetId() && slices.Contains(dst.Edge, v.GetId())
	}
	if len(dst.Edge) != 2 || (dst.Edge[0] != v.GetId() && dst.Edge[1] != v.GetId()) {
		return false
	}
	if selected := a.selectedPhiInput(dst); selected != nil {
		return selected.GetId() != v.GetId()
	}
	if !v.IsPhi() {
		return false
	}
	src, ok := ssa.ToPhi(v.getValue())
	if !ok {
		return false
	}
	if src.SelectBranch > 0 {
		return a.excludedBranchInput(src, user)
	}
	if !sameLoopCarry(src, dst) {
		return false
	}
	l := a.loopInputs(src)
	if l == nil {
		return false
	}
	prev := a.getLastRecursiveNode()
	if prev == nil || prev.GetId() != src.Edge[1] {
		return false
	}
	n, known := l.count()
	return known && n == 1
}

// Use only the induction variable of a verified unit-stride loop. Its
// value on the exit edge is outside the body's range. Require an unbroken
// chain of predecessors from the conditional back to the loop body.
func (a *AnalyzeContext) inductionTest(cmp *ssa.BinOp, branch *ssa.If) (bool, bool) {
	switch cmp.Op {
	case ssa.OpLt, ssa.OpLtEq, ssa.OpGt, ssa.OpGtEq, ssa.OpEq, ssa.OpNotEq:
	default:
		return false, false
	}
	v, _ := a.getResolvedValue(cmp, cmp.X)
	p, ok := ssa.ToPhi(v)
	if !ok {
		return false, false
	}
	l := a.loopInputs(p)
	if l == nil {
		return false, false
	}
	n, ok := l.count()
	if !ok || n == 0 || l.counter != cmp.X {
		return false, false
	}
	limit, ok := l.literal(cmp.Y)
	if !ok || limit < 0 || limit > 127 {
		return false, false
	}
	block := branch.GetBlock()
	for steps := 0; block != nil && steps < 8; steps++ {
		if block.GetId() == l.loop.Body {
			lo, hi := l.first, l.limit-1
			switch cmp.Op {
			case ssa.OpLt:
				return hi < limit, hi < limit || lo >= limit
			case ssa.OpLtEq:
				return hi <= limit, hi <= limit || lo > limit
			case ssa.OpGt:
				return lo > limit, lo > limit || hi <= limit
			case ssa.OpGtEq:
				return lo >= limit, lo >= limit || hi < limit
			case ssa.OpEq, ssa.OpNotEq:
				equal := lo == hi && lo == limit
				return equal == (cmp.Op == ssa.OpEq), equal || limit < lo || limit > hi
			}
			break
		}
		if len(block.Preds) != 1 {
			break
		}
		parent, _ := block.GetInstructionById(block.Preds[0])
		block, _ = ssa.ToBasicBlock(parent)
	}
	return false, false
}
