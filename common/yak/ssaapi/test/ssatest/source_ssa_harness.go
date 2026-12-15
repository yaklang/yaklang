package ssatest

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// EvalStatus distinguishes exact execution from unmodeled instructions,
// path-budget exhaustion, or malformed IR.
type EvalStatus string

const (
	EvalStatusOK        EvalStatus = "MATCH"
	EvalStatusUnmodeled EvalStatus = "UNMODELED"
	EvalStatusBudget    EvalStatus = "TIMEOUT"
	EvalStatusError     EvalStatus = "RUN_ERR"
)

// CallEvent captures an observable call executed by EvalSSAFunction.
type CallEvent struct {
	Callee     string
	Args       []any
	BlockName  string
	BlockVisit int
	InstID     int64
}

// EvalResult is the concrete execution trace produced by EvalSSAFunction.
type EvalResult struct {
	Status  EvalStatus
	Reason  string
	Returns []any
	Calls   []CallEvent
	Blocks  []string
	Values  map[int64]any
}

// EvalOptions configures the restricted SSA interpreter for tests.
type EvalOptions struct {
	// Params maps parameter name or 0-based index ("#0") to concrete input values.
	Params map[string]any
	// CallStubs optionally supplies concrete results for marker calls.
	CallStubs map[string]func(args []any) (any, bool)
	// MaxSteps bounds dynamic block transitions (default 256). Test-only guard.
	MaxSteps int
}

// CompileSourceForHarness compiles source using the real language pipeline and
// forces lazy function bodies to materialize so IR can be inspected directly.
func CompileSourceForHarness(lang ssaconfig.Language, code string, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
	allOpts := make([]ssaconfig.Option, 0, len(opts)+2)
	allOpts = append(allOpts, ssaapi.WithLanguage(lang))
	allOpts = append(allOpts, opts...)
	prog, err := ssaapi.Parse(code, allOpts...)
	if err != nil {
		return nil, err
	}
	if raw := prog.Program; raw != nil && raw.Funcs != nil {
		for _, fn := range raw.Funcs.Values() {
			if fn != nil {
				fn.Build()
			}
		}
	}
	return prog, nil
}

// EvalSSAFunction executes a restricted subset of YakSSA concrete semantics on
// a single function, committing block-entry PHIs simultaneously from the real
// predecessor edge and honoring SelectBranch and LoopCarriedEdges metadata.
func EvalSSAFunction(fn *ssa.Function, opts EvalOptions) EvalResult {
	res := EvalResult{
		Status: EvalStatusError,
		Values: make(map[int64]any),
	}
	if fn == nil {
		res.Reason = "nil function"
		return res
	}
	fn.Build()
	if len(fn.Blocks) == 0 {
		res.Reason = "function has no basic blocks"
		return res
	}
	maxSteps := opts.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 256
	}

	// Bind concrete parameter inputs.
	paramIndex := 0
	for _, pid := range fn.Params {
		val, ok := fn.GetValueById(pid)
		if !ok || val == nil {
			continue
		}
		if v, exists := opts.Params[val.GetName()]; exists {
			res.Values[pid] = v
		} else if v, exists := opts.Params[val.GetVerboseName()]; exists {
			res.Values[pid] = v
		} else if v, exists := opts.Params[fmt.Sprintf("#%d", paramIndex)]; exists {
			res.Values[pid] = v
		}
		paramIndex++
	}

	enterID := fn.EnterBlock
	if enterID == 0 {
		enterID = fn.Blocks[0]
	}
	curBlock, ok := resolveBlock(fn, enterID)
	if !ok {
		res.Reason = fmt.Sprintf("invalid enter block %d", enterID)
		return res
	}

	prevBlockID := int64(0)
	prevBranchTruth := map[int64]bool{}
	phiPrevValues := map[int64]any{}
	blockVisit := map[int64]int{}

	resolveVal := func(id int64) (any, bool) {
		if v, ok := res.Values[id]; ok {
			return v, true
		}
		raw, ok := fn.GetValueById(id)
		if !ok || raw == nil {
			return nil, false
		}
		if c, ok := ssa.ToConstInst(raw); ok && c != nil {
			if c.ConstType == ssa.ConstTypePlaceholder {
				return nil, false
			}
			return c.GetRawValue(), true
		}
		if p, ok := ssa.ToParameter(raw); ok && p != nil {
			if v, exists := opts.Params[p.GetName()]; exists {
				return v, true
			}
		}
		if u, ok := ssa.ToUndefined(raw); ok && u != nil {
			if v, exists := opts.Params[u.GetName()]; exists {
				return v, true
			}
		}
		return nil, false
	}

	for step := 0; step < maxSteps; step++ {
		if curBlock == nil {
			res.Status = EvalStatusOK
			return res
		}
		blockVisit[curBlock.GetId()]++
		res.Blocks = append(res.Blocks, curBlock.GetName())

		// Simultaneously evaluate all block-entry PHIs against prevBlockID.
		phiUpdates := make(map[int64]any, len(curBlock.Phis))
		for _, phiID := range curBlock.Phis {
			raw, ok := fn.GetValueById(phiID)
			if !ok || raw == nil {
				continue
			}
			phi, ok := ssa.ToPhi(raw)
			if !ok || phi == nil {
				continue
			}
			val, status, reason := evalPhi(phi, curBlock, prevBlockID, prevBranchTruth, phiPrevValues, resolveVal)
			if status != EvalStatusOK {
				res.Status = status
				res.Reason = reason
				return res
			}
			phiUpdates[phiID] = val
		}
		for phiID, val := range phiUpdates {
			res.Values[phiID] = val
			phiPrevValues[phiID] = val
		}

		// Execute non-PHI instructions in block order.
		var nextBlock *ssa.BasicBlock
		terminated := false
		for _, instID := range curBlock.Insts {
			inst, ok := fn.GetInstructionById(instID)
			if !ok || inst == nil {
				continue
			}
			switch ins := inst.(type) {
			case *ssa.Phi:
				if _, already := phiUpdates[ins.GetId()]; !already {
					val, status, reason := evalPhi(ins, curBlock, prevBlockID, prevBranchTruth, phiPrevValues, resolveVal)
					if status != EvalStatusOK {
						res.Status = status
						res.Reason = reason
						return res
					}
					res.Values[ins.GetId()] = val
					phiPrevValues[ins.GetId()] = val
				}
			case *ssa.ConstInst:
				if ins.ConstType != ssa.ConstTypePlaceholder {
					res.Values[ins.GetId()] = ins.GetRawValue()
				}
			case *ssa.Parameter, *ssa.Undefined:
				if v, ok := resolveVal(ins.GetId()); ok {
					res.Values[ins.GetId()] = v
				}
			case *ssa.Make:
				res.Values[ins.GetId()] = map[string]any{}
			case *ssa.TypeCast:
				if v, ok := resolveVal(ins.Value); ok {
					res.Values[ins.GetId()] = v
				}
			case *ssa.UnOp:
				xv, ok := resolveVal(ins.X)
				if !ok {
					res.Status = EvalStatusUnmodeled
					res.Reason = fmt.Sprintf("unresolved UnOp operand %d in %s", ins.X, curBlock.GetName())
					return res
				}
				v, err := evalUnOp(ins.Op, xv)
				if err != nil {
					res.Status = EvalStatusUnmodeled
					res.Reason = err.Error()
					return res
				}
				res.Values[ins.GetId()] = v
			case *ssa.BinOp:
				xv, xok := resolveVal(ins.X)
				yv, yok := resolveVal(ins.Y)
				if !xok || !yok {
					res.Status = EvalStatusUnmodeled
					res.Reason = fmt.Sprintf("unresolved BinOp(%s) operands (%d=%v,%d=%v)", ins.Op, ins.X, xok, ins.Y, yok)
					return res
				}
				v, err := evalBinOp(ins.Op, xv, yv)
				if err != nil {
					res.Status = EvalStatusUnmodeled
					res.Reason = err.Error()
					return res
				}
				res.Values[ins.GetId()] = v
			case *ssa.Call:
				callee := resolveCalleeName(fn, ins)
				args := make([]any, 0, len(ins.Args))
				for _, aid := range ins.Args {
					av, ok := resolveVal(aid)
					if !ok {
						args = append(args, fmt.Sprintf("<unresolved:%d>", aid))
					} else {
						args = append(args, av)
					}
				}
				res.Calls = append(res.Calls, CallEvent{
					Callee:     callee,
					Args:       args,
					BlockName:  curBlock.GetName(),
					BlockVisit: blockVisit[curBlock.GetId()],
					InstID:     ins.GetId(),
				})
				if stub, ok := opts.CallStubs[callee]; ok {
					if rv, has := stub(args); has {
						res.Values[ins.GetId()] = rv
					}
				}
			case *ssa.Jump:
				nb, ok := resolveBlock(fn, ins.To)
				if !ok {
					res.Status = EvalStatusError
					res.Reason = fmt.Sprintf("jump target %d not found", ins.To)
					return res
				}
				nextBlock = nb
				terminated = true
			case *ssa.If:
				cv, ok := resolveVal(ins.Cond)
				if !ok {
					res.Status = EvalStatusUnmodeled
					res.Reason = fmt.Sprintf("unresolved If cond %d in %s", ins.Cond, curBlock.GetName())
					return res
				}
				truth, ok := toBool(cv)
				if !ok {
					res.Status = EvalStatusUnmodeled
					res.Reason = fmt.Sprintf("non-boolean If cond %T(%v)", cv, cv)
					return res
				}
				prevBranchTruth[ins.GetId()] = truth
				targetID := ins.False
				if truth {
					targetID = ins.True
				}
				nb, ok := resolveBlock(fn, targetID)
				if !ok {
					res.Status = EvalStatusError
					res.Reason = fmt.Sprintf("if target %d not found", targetID)
					return res
				}
				nextBlock = nb
				terminated = true
			case *ssa.Loop:
				cv, ok := resolveVal(ins.Cond)
				if !ok {
					res.Status = EvalStatusUnmodeled
					res.Reason = fmt.Sprintf("unresolved Loop cond %d in %s", ins.Cond, curBlock.GetName())
					return res
				}
				truth, ok := toBool(cv)
				if !ok {
					res.Status = EvalStatusUnmodeled
					res.Reason = fmt.Sprintf("non-boolean Loop cond %T(%v)", cv, cv)
					return res
				}
				targetID := ins.Exit
				if truth {
					targetID = ins.Body
				}
				nb, ok := resolveBlock(fn, targetID)
				if !ok {
					res.Status = EvalStatusError
					res.Reason = fmt.Sprintf("loop target %d not found", targetID)
					return res
				}
				nextBlock = nb
				terminated = true
			case *ssa.Return:
				rets := make([]any, 0, len(ins.Results))
				for _, rid := range ins.Results {
					rv, ok := resolveVal(rid)
					if !ok {
						res.Status = EvalStatusUnmodeled
						res.Reason = fmt.Sprintf("unresolved return value %d", rid)
						return res
					}
					rets = append(rets, rv)
				}
				res.Returns = rets
				res.Status = EvalStatusOK
				return res
			default:
				res.Status = EvalStatusUnmodeled
				res.Reason = fmt.Sprintf("unmodeled instruction %T (opcode=%s)", inst, inst.GetOpcode())
				return res
			}
			if terminated {
				break
			}
		}

		if !terminated {
			if len(curBlock.Succs) == 0 {
				res.Status = EvalStatusOK
				return res
			}
			if len(curBlock.Succs) == 1 {
				nb, ok := resolveBlock(fn, curBlock.Succs[0])
				if !ok {
					res.Status = EvalStatusError
					res.Reason = fmt.Sprintf("fallthrough succ %d not found", curBlock.Succs[0])
					return res
				}
				nextBlock = nb
			} else {
				res.Status = EvalStatusError
				res.Reason = fmt.Sprintf("block %s has %d succs without terminator", curBlock.GetName(), len(curBlock.Succs))
				return res
			}
		}
		prevBlockID = curBlock.GetId()
		curBlock = nextBlock
	}

	res.Status = EvalStatusBudget
	res.Reason = fmt.Sprintf("exceeded maxSteps=%d", maxSteps)
	return res
}

func evalPhi(
	phi *ssa.Phi,
	block *ssa.BasicBlock,
	prevBlockID int64,
	branchTruth map[int64]bool,
	phiPrev map[int64]any,
	resolveVal func(int64) (any, bool),
) (any, EvalStatus, string) {
	idx := -1
	if phi.SelectBranch > 0 {
		if truth, ok := branchTruth[phi.SelectBranch]; ok && len(phi.Edge) == 2 {
			if truth {
				idx = 0
			} else {
				idx = 1
			}
		}
	}
	if idx < 0 {
		idx = slices.Index(block.Preds, prevBlockID)
	}
	if idx < 0 || idx >= len(phi.Edge) {
		return nil, EvalStatusError, fmt.Sprintf("phi %d in %s: pred %d not aligned with preds=%v edges=%v",
			phi.GetId(), block.GetName(), prevBlockID, block.Preds, phi.Edge)
	}
	if phi.IsLoopCarriedEdge(idx) {
		if prev, ok := phiPrev[phi.GetId()]; ok {
			return prev, EvalStatusOK, ""
		}
	}
	v, ok := resolveVal(phi.Edge[idx])
	if !ok {
		return nil, EvalStatusUnmodeled, fmt.Sprintf("phi %d edge[%d]=%d unresolved", phi.GetId(), idx, phi.Edge[idx])
	}
	return v, EvalStatusOK, ""
}

func resolveBlock(fn *ssa.Function, id int64) (*ssa.BasicBlock, bool) {
	v, ok := fn.GetValueById(id)
	if !ok || v == nil {
		return nil, false
	}
	return ssa.ToBasicBlock(v)
}

func resolveCalleeName(fn *ssa.Function, c *ssa.Call) string {
	if c.Method > 0 {
		if m, ok := fn.GetValueById(c.Method); ok && m != nil {
			if name := m.GetName(); name != "" {
				return name
			}
			if vname := m.GetVerboseName(); vname != "" {
				return vname
			}
		}
	}
	return c.GetName()
}

func toBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case int:
		return x != 0, true
	case int64:
		return x != 0, true
	case uint64:
		return x != 0, true
	default:
		return false, false
	}
}

func toInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int8:
		return int64(x), true
	case int16:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case uint:
		if uint64(x) <= math.MaxInt64 {
			return int64(x), true
		}
	case uint8:
		return int64(x), true
	case uint16:
		return int64(x), true
	case uint32:
		return int64(x), true
	case uint64:
		if x <= math.MaxInt64 {
			return int64(x), true
		}
	}
	return 0, false
}

func evalUnOp(op ssa.UnaryOpcode, x any) (any, error) {
	switch op {
	case ssa.OpNot:
		if b, ok := toBool(x); ok {
			return !b, nil
		}
	case ssa.OpNeg:
		if n, ok := toInt64(x); ok {
			return -n, nil
		}
	case ssa.OpPlus:
		if n, ok := toInt64(x); ok {
			return +n, nil
		}
	case ssa.OpBitwiseNot:
		if n, ok := toInt64(x); ok {
			return ^n, nil
		}
	}
	return nil, fmt.Errorf("unmodeled unop %s on %T", op, x)
}

func evalBinOp(op ssa.BinaryOpcode, x, y any) (any, error) {
	xi, xok := toInt64(x)
	yi, yok := toInt64(y)
	if xok && yok {
		switch op {
		case ssa.OpAdd:
			return xi + yi, nil
		case ssa.OpSub:
			return xi - yi, nil
		case ssa.OpMul:
			return xi * yi, nil
		case ssa.OpDiv:
			if yi == 0 {
				return nil, fmt.Errorf("division by zero")
			}
			return xi / yi, nil
		case ssa.OpMod:
			if yi == 0 {
				return nil, fmt.Errorf("modulo by zero")
			}
			return xi % yi, nil
		case ssa.OpEq:
			return xi == yi, nil
		case ssa.OpNotEq:
			return xi != yi, nil
		case ssa.OpLt:
			return xi < yi, nil
		case ssa.OpLtEq:
			return xi <= yi, nil
		case ssa.OpGt:
			return xi > yi, nil
		case ssa.OpGtEq:
			return xi >= yi, nil
		case ssa.OpAnd:
			return xi & yi, nil
		case ssa.OpOr:
			return xi | yi, nil
		case ssa.OpXor:
			return xi ^ yi, nil
		case ssa.OpShl:
			if yi < 0 || yi >= 64 {
				return nil, fmt.Errorf("out-of-range shift %d", yi)
			}
			return xi << uint(yi), nil
		case ssa.OpShr:
			if yi < 0 || yi >= 64 {
				return nil, fmt.Errorf("out-of-range shift %d", yi)
			}
			return xi >> uint(yi), nil
		}
	}
	if xb, xbok := x.(bool); xbok {
		if yb, ybok := y.(bool); ybok {
			switch op {
			case ssa.OpLogicAnd:
				return xb && yb, nil
			case ssa.OpLogicOr:
				return xb || yb, nil
			case ssa.OpEq:
				return xb == yb, nil
			case ssa.OpNotEq:
				return xb != yb, nil
			}
		}
	}
	if xs, xsok := x.(string); xsok {
		if ys, ysok := y.(string); ysok {
			switch op {
			case ssa.OpAdd:
				return xs + ys, nil
			case ssa.OpEq:
				return xs == ys, nil
			case ssa.OpNotEq:
				return xs != ys, nil
			}
		}
	}
	return nil, fmt.Errorf("unmodeled binop %s on (%T, %T)", op, x, y)
}

// MayFlowReport separates soundness (missing feasible origins) from precision
// (extra claimed origins) and rejects Top/Unknown as exact.
type MayFlowReport struct {
	Sound      bool
	Exact      bool
	Missing    []string
	Extraneous []string
	HasTop     bool
}

// CheckStaticMayFlow checks that every concretely reachable origin in feasible
// is covered by claimed. Any "TOP"/"UNKNOWN" marker is flagged separately and
// never counts as an exact proof.
func CheckStaticMayFlow(feasible []string, claimed []string) MayFlowReport {
	rSet := make(map[string]struct{}, len(feasible))
	for _, s := range feasible {
		rSet[s] = struct{}{}
	}
	mSet := make(map[string]struct{}, len(claimed))
	hasTop := false
	for _, s := range claimed {
		if strings.EqualFold(s, "TOP") || strings.EqualFold(s, "UNKNOWN") {
			hasTop = true
			continue
		}
		mSet[s] = struct{}{}
	}
	var missing, extra []string
	for s := range rSet {
		if _, ok := mSet[s]; !ok {
			missing = append(missing, s)
		}
	}
	for s := range mSet {
		if _, ok := rSet[s]; !ok {
			extra = append(extra, s)
		}
	}
	slices.Sort(missing)
	slices.Sort(extra)
	sound := len(missing) == 0
	exact := sound && len(extra) == 0 && !hasTop
	return MayFlowReport{
		Sound:      sound,
		Exact:      exact,
		Missing:    missing,
		Extraneous: extra,
		HasTop:     hasTop,
	}
}
