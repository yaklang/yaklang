package ssaapi

import (
	"math"
	"strconv"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Replay the finite set of recursive call sites on the concrete objects
// iteratively. The same query allowance covers the plan and its execution.
func (p *readPlanner) walk(plans map[readState]*tailRead) ([]projectedInput, bool) {
	e := p.entry
	type visit struct {
		state  readState
		object int64
		// The same object can be visited with a smaller remaining count.
		// Do not infer progress from a subset of a multi-argument state.
		param, count int64
	}
	type inputKey struct{ value, at, member int64 }
	emitted := make(map[inputKey]bool)
	seen := make(map[visit]bool)
	var fields []projectedInput
	state := readState{e.root.GetId(), e.slot}
	numbers, obj := e.numbers, e.obj
	for {
		step := visit{state: state, object: obj.GetId()}
		if len(numbers) == 1 {
			for id, n := range numbers {
				step.param, step.count = id, n
			}
		}
		if seen[step] || !p.account() {
			return nil, false
		}
		seen[step] = true
		if end, ok := ssa.ToConstInst(obj); ok && end.GetRawValue() == nil {
			break
		}
		r := plans[state]
		for _, op := range r.fields {
			if excludedRead(op.at, numbers, e.at, obj, r.slot) {
				continue
			}
			leaf, ok := readSnapshot(e.at, obj, op.keys)
			if !ok || leaf == nil || leaf.Masked() || leaf.IsObject() || !p.account() {
				return nil, false
			}
			key := inputKey{leaf.GetId(), op.at.GetId(), op.member.GetId()}
			if emitted[key] {
				continue
			}
			if len(fields) >= dataflowValueLimit {
				p.a.interrupted(DataflowFanoutLimit)
				return nil, false
			}
			emitted[key] = true
			fields = append(fields, projectedInput{leaf, op.at, op.member})
		}
		if excludedRead(r.recur, numbers, e.at, obj, r.slot) {
			break
		}
		numbers = r.nextNumbers(numbers)
		child, ok := readSnapshot(e.at, obj, r.path)
		if !ok || child == nil || child.Masked() {
			return nil, false
		}
		obj, state = child, readState{r.next.GetId(), r.nextSlot}
	}
	return fields, true
}

func (r *tailRead) nextNumbers(env map[int64]int64) map[int64]int64 {
	if len(r.advance.Args) < 2 {
		return nil
	}
	next := make(map[int64]int64)
	for i, id := range r.advance.Args {
		if i == r.nextSlot {
			continue
		}
		arg, _ := r.advance.GetValueById(id)
		if value, ok := readInteger(arg, env); ok {
			next[r.next.Params[i]] = value
		}
	}
	return next
}

func (a *AnalyzeContext) recursiveReadUse(site *Value, call *ssa.Call, incoming int64, opt ...OperationOption) (Values, bool) {
	fields, handled := a.recursiveReadSet(site, call)
	if !handled {
		return nil, false
	}
	a.foreachObjectStack(func(o, k, m *Value) bool {
		if o == nil || o.GetId() != incoming || m == nil {
			return false
		}
		incoming = m.GetId()
		return true
	})

	var vals Values
	returned := false
	seen := map[int64]bool{}
	for _, field := range fields {
		if field.value.GetId() != incoming || seen[field.at.GetId()] {
			continue
		}
		if a.foundAllSymbols() || a.reachedDepthLimited {
			break
		}
		seen[field.at.GetId()] = true
		if _, ok := ssa.ToReturn(field.at); ok {
			returned = true
			continue
		}
		func() {
			a.pushNode(site.NewValue(field.member))
			defer a.popNode()
			vals = append(vals, site.NewValue(field.at).getBottomUses(a, opt...)...)
		}()
	}
	if returned && !a.foundAllSymbols() {
		vals = append(vals, site.visitUserFallback(a, opt...)...)
	}
	return vals, true
}

// A search may start at an inner consumer rather than at the result
// of the call. Reuse exactly the reads at that formal, across every
// concrete entry. A dynamic or missing caller keeps the general walk.
func (a *AnalyzeContext) recursiveMemberInputs(pm *ssa.ParameterMember, calls Values) ([]ssa.Value, bool) {
	if a.config == nil || a.config.symbolTargets == nil || len(calls) < 2 || len(calls) > dataflowValueLimit {
		return nil, false
	}
	fn := pm.GetFunc()
	if fn == nil {
		return nil, false
	}
	var values []ssa.Value
	self := false
	for _, v := range calls {
		call, ok := ssa.ToCall(v.getValue())
		if !ok || !ssa.SameValue(a.projectionCallee(call), fn) {
			return nil, false
		}
		if ssa.SameValue(call.GetFunc(), fn) {
			self = true
			continue
		}
		reads, ok := a.recursiveReadSet(v, call)
		if !ok {
			return nil, false
		}
		for _, r := range reads {
			if r.member.GetId() == pm.GetId() && ssa.SameValue(r.member.GetFunc(), fn) {
				if _, consumer := ssa.ToCall(r.at); consumer {
					values = append(values, r.value)
				}
			}
		}
	}
	return values, self && len(values) > 0
}

// A later declaration may not have an eager snapshot on the call. When
// multiple writes exist require a single straight-line block and an
// ordered sequence of fresh selector keys. A value's ID alone is not a
// timestamp: a later assignment may reuse an earlier value.
func readSnapshot(call *ssa.Call, obj ssa.Value, path []ssa.Value) (ssa.Value, bool) {
	for i := len(path) - 1; i >= 0; i-- {
		// A direct aggregate address already denotes the payload. Only
		// synthetic pointer loads can be skipped here.
		if k, ok := ssa.ToConstInst(path[i]); ok && k.ConstType == ssa.ConstTypePlaceholder && k.GetRawValue() == "@value" {
			if ssa.IsPointerLike(obj.GetProgram(), obj.GetId()) {
				continue
			}
			if end, stop := ssa.ToConstInst(obj); stop && end.GetRawValue() == nil {
				return obj, true
			}
		}
		if _, ok := ssa.ToMake(obj); !ok || obj.GetId() >= call.GetId() || obj.Masked() || ssa.MemberPairCount(obj) > dataflowValueLimit {
			return nil, false
		}
		k := ssa.GetKeyString(path[i])
		if slot, ok := projectionIndex(path[i]); ok {
			if root, index, ok := ssa.GoSliceElement(obj, slot); ok {
				if _, ok := ssa.ToMake(root); !ok || ssa.MemberPairCount(root) > dataflowValueLimit {
					return nil, false
				}
				obj, k = root, strconv.FormatInt(index, 10)
			}
		}
		values := obj.GetMembersByKeyString(k)
		if len(values) == 1 && values[0] != nil && values[0].GetId() < call.GetId() && !values[0].IsUndefined() {
			obj = values[0]
			continue
		}
		if len(values) < 2 || len(values) > dataflowValueLimit || call.GetProgram() == nil || call.GetProgram().Language != ssaconfig.GO || obj.GetBlock() == nil || call.GetBlock() == nil || obj.GetBlock().GetId() != call.GetBlock().GetId() {
			return nil, false
		}
		var last ssa.Value
		prev := obj.GetId()
		for _, pair := range ssa.GetMemberPairs(obj) {
			if pair.Key == nil || pair.Member == nil || !ssa.IsConstInst(pair.Key) {
				return nil, false
			}
			if pair.KeyString() != k {
				continue
			}
			key, member := pair.Key, pair.Member
			if member.IsUndefined() || member.GetBlock() == nil || member.GetBlock().GetId() != call.GetBlock().GetId() || member.Masked() {
				return nil, false
			}
			if last != nil {
				if key.GetBlock() == nil || key.GetBlock().GetId() != call.GetBlock().GetId() || key.GetId() <= prev {
					return nil, false
				}
				prev = key.GetId()
			}
			if key.GetId() < call.GetId() && member.GetId() < call.GetId() {
				last = member
			}
		}
		if last == nil {
			return nil, false
		}
		obj = last
	}
	return obj, true
}

// A valid Go argument can represent both its initial literal and all
// integers between it and zero. Outside this interval use only values
// shared by every integer width. Unknown arithmetic keeps both paths live.
func readInteger(value ssa.Value, env map[int64]int64) (int64, bool) {
	if value == nil || value.Masked() || value.IsMember() {
		return 0, false
	}
	if n, ok := env[value.GetId()]; ok {
		return n, true
	}
	if lit, ok := ssa.ToConstInst(value); ok && lit.IsInteger() {
		n, ok := lit.Int64()
		if !ok {
			return 0, false
		}
		goCode := lit.GetProgram() != nil && lit.GetProgram().Language == ssaconfig.GO
		if lit.Origin == 0 {
			return n, n >= 0 && (n <= 127 || goCode && n <= math.MaxInt32)
		}
		if goCode && n < 0 && n >= math.MinInt32 {
			raw, _ := lit.GetValueById(lit.Origin)
			if op, ok := ssa.ToUnOp(raw); ok && op.Op == ssa.OpNeg {
				val, _ := op.GetValueById(op.X)
				if x, ok := ssa.ToConstInst(val); ok && x.Origin == 0 && x.IsInteger() {
					v, ok := x.Int64()
					return n, ok && v == -n
				}
			}
		}
		return 0, false
	}
	op, ok := ssa.ToBinOp(value)
	if !ok || op.Op != ssa.OpAdd && op.Op != ssa.OpSub {
		return 0, false
	}
	n, ok := env[op.X]
	if !ok {
		return 0, false
	}
	v, ok := op.GetValueById(op.Y)
	if !ok || !ssa.IsConstInst(v) {
		return 0, false
	}
	k, ok := readInteger(v, env)
	if !ok {
		return 0, false
	}
	if op.Op == ssa.OpSub {
		k = -k
	}
	result := n + k
	if n < 0 {
		return result, result >= n && result <= 0
	}
	return result, result >= 0 && (result <= n || result <= 127)
}

func excludedRead(ret ssa.Value, numbers map[int64]int64, call *ssa.Call, obj ssa.Value, slot int) bool {
	return excludedByBranch(ret, func(branch *ssa.If) (bool, bool) {
		cond, ok := branch.GetValueById(branch.Cond)
		if !ok {
			return false, false
		}
		cmp, ok := ssa.ToBinOp(cond)
		if !ok {
			return false, false
		}
		lhs, _ := cmp.GetValueById(cmp.X)
		rhs, _ := cmp.GetValueById(cmp.Y)
		x, l := readInteger(lhs, numbers)
		y, r := readInteger(rhs, numbers)
		if !l || !r {
			if cmp.Op != ssa.OpEq && cmp.Op != ssa.OpNotEq {
				return false, false
			}
			if ssa.IsConstInst(lhs) {
				lhs, rhs = rhs, lhs
			}
			c, ok := ssa.ToConstInst(rhs)
			if !ok || c.GetRawValue() != nil || c.Origin != 0 {
				return false, false
			}
			var actual ssa.Value
			if pm, ok := ssa.ToParameterMember(lhs); ok {
				pos, keys := memberPath(ret.GetFunc(), pm)
				if pos < 0 || pos != slot {
					return false, false
				}
				actual, _ = readSnapshot(call, obj, keys)
			} else if p, ok := ssa.ToParameter(lhs); ok && !p.IsFreeValue && p.FormalParameterIndex == slot {
				actual = obj
			}
			if actual == nil {
				return false, false
			}
			if c, ok := ssa.ToConstInst(actual); ok && c.GetRawValue() == nil {
				x = 0
			} else if _, ok := ssa.ToMake(actual); ok {
				x = 1
			} else {
				return false, false
			}
			y = 0
		}
		test := false
		switch cmp.Op {
		case ssa.OpEq:
			test = x == y
		case ssa.OpNotEq:
			test = x != y
		case ssa.OpLt:
			test = x < y
		case ssa.OpLtEq:
			test = x <= y
		case ssa.OpGt:
			test = x > y
		case ssa.OpGtEq:
			test = x >= y
		default:
			return false, false
		}
		return test, true
	})
}
