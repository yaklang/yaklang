package ssaapi

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func branchTruth(v ssa.Value) (bool, bool) {
	if v == nil {
		return false, false
	}
	if b, ok := ssa.ConstantBoolean(v); ok {
		return b, true
	}
	if v.IsMember() || v.GetProgram() == nil {
		return false, false
	}
	switch v.GetProgram().Language {
	case ssaconfig.LUA:
		if c, ok := ssa.ReachingConstant(v); ok {
			return c.GetRawValue() != nil && c.GetRawValue() != false, true
		}
	case ssaconfig.C, ssaconfig.CPP, ssaconfig.OBJC, ssaconfig.PHP:
		if c, ok := ssa.ReachingConstant(v); ok && c.IsInteger() {
			if n, ok := ssa.EvalConstIntValue(c); ok {
				return n != 0, true
			}
		}
	}
	return false, false
}

// An early return can make a subsequent call or return unreachable
// without leaving a phi. Stop at joins and leave raw CFG queries intact.
func (a *AnalyzeContext) excludedByGuard(ret ssa.Value) bool {
	if !a.HasUntilNode() || ret == nil {
		return false
	}
	return excludedByBranch(ret, a.staticBranch)
}

// Only a single predecessor chain proves exclusion without dominance
// information. Let each analysis supply its own branch evaluator.
func excludedByBranch(ret ssa.Value, evaluate func(*ssa.If) (bool, bool)) bool {
	block := ret.GetBlock()
	for steps := 0; steps < 8 && block != nil && len(block.Preds) == 1; steps++ {
		instr, ok := block.GetInstructionById(block.Preds[0])
		if !ok {
			return false
		}
		parent, ok := ssa.ToBasicBlock(instr)
		if !ok || parent == nil {
			return false
		}
		if branch, ok := branchInstruction(parent).(*ssa.If); ok && branch.True != branch.False {
			if truth, known := evaluate(branch); known && (truth && branch.False == block.GetId() || !truth && branch.True == block.GetId()) {
				return true
			}
		}
		block = parent
	}
	return false
}

// Compare predicates by SSA identity, never by variable spelling. Normalize
// negations and comparisons with a literal zero, but never repeat a call,
// member read or free variable lookup to infer a condition.
func (a *AnalyzeContext) branchParameter(branch *ssa.If) (int64, bool) {
	v, ok := a.getResolvedValue(branch, branch.Cond)
	if !ok || v == nil || v.IsMember() {
		return 0, false
	}
	negative := false
	if unary, ok := ssa.ToUnOp(v); ok && unary.Op == ssa.OpNot {
		v, _ = a.getResolvedValue(branch, unary.X)
		negative = true
	}
	if cmp, ok := ssa.ToBinOp(v); ok && (cmp.Op == ssa.OpEq || cmp.Op == ssa.OpNotEq) {
		lit, ok := a.getResolvedValue(branch, cmp.Y)
		if !ok || lit == nil || lit.IsMember() || lit.GetLastVariable() != nil {
			return 0, false
		}
		c, ok := ssa.ReachingConstant(lit)
		if !ok || !c.IsInteger() {
			return 0, false
		}
		if n, ok := ssa.EvalConstIntValue(c); !ok || n != 0 {
			return 0, false
		}
		v, _ = a.getResolvedValue(branch, cmp.X)
		if v == nil || v.GetType() == nil || v.GetType().GetTypeKind() != ssa.NumberTypeKind {
			return 0, false
		}
		negative = negative != (cmp.Op == ssa.OpEq)
	}
	param, ok := ssa.ToParameter(v)
	if !ok || param.IsFreeValue || param.IsMember() || param.Masked() {
		return 0, false
	}
	if !stableCondition(param) {
		return 0, false
	}
	return param.GetId(), negative
}

// Arbitrary objects can change their truth value without a new SSA
// assignment. For untyped formals require a boolean at every known call,
// including uses of an omitted argument.
func stableCondition(p *ssa.Parameter) bool {
	if p.GetType() != nil {
		switch p.GetType().GetTypeKind() {
		case ssa.BooleanTypeKind, ssa.NumberTypeKind:
			return true
		}
	}
	if p.GetProgram() != nil && p.GetProgram().Language == ssaconfig.RUST {
		// A bare Rust condition must have boolean type.
		return true
	}
	fn := p.GetFunc()
	if fn == nil || p.FormalParameterIndex < 0 {
		return false
	}
	seen := false
	for _, use := range fn.GetUsers() {
		call, ok := ssa.ToCall(use)
		if !ok || call.Method != fn.GetId() || call.IsEllipsis {
			return false
		}
		var value ssa.Value
		if p.FormalParameterIndex < len(call.Args) {
			value, _ = call.GetValueById(call.Args[p.FormalParameterIndex])
		} else {
			value = p.GetDefault()
		}
		if value == nil {
			return false
		}
		if _, ok := ssa.ConstantBoolean(value); !ok {
			return false
		}
		seen = true
	}
	return seen
}

func (a *AnalyzeContext) excludedBranchInput(src *ssa.Phi, use *Value) bool {
	if len(src.Edge) != 2 {
		return false
	}
	prev := a.getLastRecursiveNode()
	if prev == nil || prev.GetId() != src.Edge[0] && prev.GetId() != src.Edge[1] {
		return false
	}
	selected := a.adjacentBranchInput(src, use)
	return selected != nil && selected.GetId() != prev.GetId()
}

// At two consecutive conditionals, an input carried into the second
// join (or used in one arm) can only come from the corresponding arm
// of the first. Other uses and unfiltered graph traversals are unchanged.
func (a *AnalyzeContext) adjacentBranchInput(first *ssa.Phi, use *Value) ssa.Value {
	if first.SelectBranch <= 0 || len(first.Edge) != 2 || first.IsMember() || first.GetBlock() == nil || use == nil {
		return nil
	}
	if first.GetProgram() != use.getValue().GetProgram() {
		return nil
	}
	next, onTrue := adjacentCondition(first, use)
	if next == nil || first.SelectBranch == next.GetId() {
		return nil
	}
	cfg := next.GetBlock()
	if cfg == nil || len(cfg.Preds) != 1 || cfg.Preds[0] != first.GetBlock().GetId() {
		return nil
	}
	i, _ := first.GetInstructionById(first.SelectBranch)
	left, ok := ssa.ToIfInstruction(i)
	if !ok {
		return nil
	}
	x, invertX := a.branchParameter(left)
	y, invertY := a.branchParameter(next)
	if x <= 0 || x != y {
		return nil
	}
	if invertX != invertY {
		onTrue = !onTrue
	}
	return a.phiInputForTruth(first, onTrue)
}

func isBranchOperation(v *Value) bool {
	return v.IsBinOp() || v.IsUnOp() || v.IsTypeCast()
}

func adjacentCondition(first *ssa.Phi, use *Value) (*ssa.If, bool) {
	if next, ok := ssa.ToPhi(use.getValue()); ok {
		if next.SelectBranch <= 0 || len(next.Edge) != 2 || next.IsMember() || next.CFGEntryBasicBlock != first.GetBlock().GetId() {
			return nil, false
		}
		onTrue := next.Edge[0] == first.GetId()
		if onTrue == (next.Edge[1] == first.GetId()) {
			return nil, false
		}
		i, _ := next.GetInstructionById(next.SelectBranch)
		branch, _ := ssa.ToIfInstruction(i)
		return branch, onTrue
	}
	if !isBranchOperation(use) {
		return nil, false
	}
	// Some frontends insert lexical blocks inside the arm. Require a
	// straight chain of predecessors to a single dominating condition.
	block := use.getValue().GetBlock()
	for i := 0; i < 6 && block != nil && len(block.Preds) == 1; i++ {
		instr, _ := block.GetInstructionById(block.Preds[0])
		parent, ok := ssa.ToBasicBlock(instr)
		if !ok || parent.GetId() == first.GetBlock().GetId() {
			return nil, false
		}
		if control := branchInstruction(parent); control != nil {
			branch, ok := control.(*ssa.If)
			if !ok || (branch.True != block.GetId() && branch.False != block.GetId()) {
				return nil, false
			}
			return branch, branch.True == block.GetId()
		}
		block = parent
	}
	return nil, false
}

// A formal can only be substituted by the actual at the current call site.
// Never infer a value from the other callers of the same function.
func (a *AnalyzeContext) controlConstant(owner ssa.Instruction, site *Value, id int64) (*ssa.ConstInst, bool) {
	value, ok := a.getResolvedValue(owner, id)
	if !ok || value == nil {
		return nil, false
	}
	if p, ok := ssa.ToParameter(value); ok {
		fn := owner.GetFunc()
		if site == nil || fn == nil || p.IsFreeValue || p.Masked() {
			return nil, false
		}
		call, ok := ssa.ToCall(site.getValue())
		i := p.FormalParameterIndex
		if !ok || call.GetProgram() != fn.GetProgram() || call.Method != fn.GetId() || call.IsEllipsis ||
			i < 0 || i >= len(call.Args) || i >= len(fn.Params) || fn.Params[i] != id || i == fn.VariadicParameterIndex() {
			return nil, false
		}
		// Self-recursion stays in the same function frame. Once the
		// recursive invocation starts, the outer argument is no longer
		// evidence for the current guard.
		if a.direct == BottomUseAnalysis {
			if active := a.peekCall(0); active != nil && active.Method == fn.GetId() && active.GetId() != call.GetId() {
				return nil, false
			}
		}
		value, _ = a.getResolvedValue(call, call.Args[i])
	}
	return ssa.ReachingConstant(value)
}

func supportsLiteralControl(prog *ssa.Program) bool {
	if prog == nil {
		return false
	}
	switch prog.Language {
	case ssaconfig.SWIFT, ssaconfig.OBJC, ssaconfig.PERL, ssaconfig.ERLANG, ssaconfig.RUBY, ssaconfig.R, ssaconfig.FORTRAN:
		return true
	}
	return false
}

// Project a literal key test only in the matching invocation. A lookup
// from another call, a mutable predicate, or a comparison with coercions
// must keep both branches feasible.
func (a *AnalyzeContext) staticBranch(branch *ssa.If) (bool, bool) {
	cond, ok := a.getResolvedValue(branch, branch.Cond)
	if !ok || cond == nil {
		return false, false
	}
	if p, ok := ssa.ToPhi(cond); ok {
		return a.joinTruth(p)
	}
	if ssa.IsConstInst(cond) && !cond.IsMember() && cond.GetLastVariable() == nil {
		return branchTruth(cond)
	}
	cmp, ok := ssa.ToBinOp(cond)
	if ok {
		if truth, known := a.inductionTest(cmp, branch); known {
			return truth, true
		}
		if ssa.IsCompareOpcode(cmp.Op) && supportsLiteralControl(cmp.GetProgram()) {
			site := a.getLastCauseCall(a.direct)
			x, xok := a.controlConstant(cmp, site, cmp.X)
			y, yok := a.controlConstant(cmp, site, cmp.Y)
			if xok && yok && x.IsInteger() && y.IsInteger() {
				if c := ssa.CalcConstBinary(x, y, cmp.Op); c != nil {
					truth, known := c.GetRawValue().(bool)
					return truth, known
				}
			}
		}
	}
	if !ok || cmp.Op != ssa.OpEq && cmp.Op != ssa.OpNotEq || cmp.GetProgram() == nil {
		return false, false
	}
	switch cmp.GetProgram().Language {
	case ssaconfig.GO, ssaconfig.TS, ssaconfig.LUA, ssaconfig.PYTHON:
	default:
		return false, false
	}
	site := a.getLastCauseCall(a.direct)
	fn := branch.GetFunc()
	if site == nil || fn == nil {
		return false, false
	}
	call, ok := ssa.ToCall(site.getValue())
	if !ok || call.Method != fn.GetId() {
		return false, false
	}
	operand := func(id int64) (string, bool) {
		v, ok := a.getResolvedValue(cmp, id)
		if !ok || v == nil {
			return "", false
		}
		if p, ok := ssa.ToParameter(v); ok {
			i := p.FormalParameterIndex
			if p.IsFreeValue || p.Masked() || i < 0 || i >= len(call.Args) || i >= len(fn.Params) || fn.Params[i] != p.GetId() {
				return "", false
			}
			v, _ = a.getResolvedValue(call, call.Args[i])
		}
		c, ok := ssa.ToConstInst(v)
		if !ok || c.Const == nil {
			return "", false
		}
		val, ok := c.GetRawValue().(string)
		return val, ok
	}
	x, l := operand(cmp.X)
	y, r := operand(cmp.Y)
	return (x == y) == (cmp.Op == ssa.OpEq), l && r
}

// Infer only the truth of the merged value. Value-returning logical
// operators can yield different data on the two arms even when both
// arms make an enclosing conditional take the same branch.
func (a *AnalyzeContext) joinTruth(p *ssa.Phi) (bool, bool) {
	if p.SelectBranch <= 0 || len(p.Edge) != 2 || p.Masked() || p.IsMember() {
		return false, false
	}
	raw, ok := p.GetInstructionById(p.SelectBranch)
	if !ok {
		return false, false
	}
	guard, ok := ssa.ToIfInstruction(raw)
	if !ok || guard.True == guard.False {
		return false, false
	}
	cond, ok := a.getResolvedValue(p, guard.Cond)
	if !ok || cond == nil || cond.IsMember() || cond.Masked() {
		return false, false
	}
	arm := func(i int) (bool, bool) {
		id := p.Edge[i]
		if id == guard.Cond {
			// Only reuse the branch predicate for boolean values or languages
			// where testing an object's truth cannot call user code.
			if typ := cond.GetType(); typ != nil && typ.GetTypeKind() == ssa.BooleanTypeKind {
				return i == 0, true
			}
			if prog := cond.GetProgram(); prog != nil {
				switch prog.Language {
				case ssaconfig.TS, ssaconfig.LUA, ssaconfig.C, ssaconfig.OBJC, ssaconfig.Yak:
					return i == 0, true
				}
			}
			return false, false
		}
		value, ok := a.getResolvedValue(p, id)
		if !ok || value == nil || value.IsMember() || value.Masked() {
			return false, false
		}
		return branchTruth(value)
	}
	if truth, known := branchTruth(cond); known {
		if truth {
			return arm(0)
		}
		return arm(1)
	}
	left, known := arm(0)
	if !known {
		return false, false
	}
	right, known := arm(1)
	return left, known && left == right
}
