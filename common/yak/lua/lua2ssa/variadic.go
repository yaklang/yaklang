package lua2ssa

import "github.com/yaklang/yaklang/common/yak/ssa"

func isVararg(v ssa.Value) bool {
	p, ok := ssa.ToParameter(v)
	return ok && !p.IsFreeValue && p.FormalParameterIndex >= 0 && p.GetFunc().VariadicParameterIndex() == p.FormalParameterIndex
}

func selectedTail(call *ssa.Call) (ssa.Value, int) {
	if call == nil || len(call.Args) != 2 {
		return nil, 0
	}
	target, ok := call.GetValueById(call.Method)
	if !ok || !target.IsUndefined() || target.IsMember() || target.GetName() != "select" {
		return nil, 0
	}
	operand, _ := call.GetValueById(call.Args[0])
	key, known := ssa.ReachingConstant(operand)
	if !known || !key.IsInteger() {
		return nil, 0
	}
	n, ok := ssa.EvalConstIntValue(key)
	if !ok || n <= 0 || n > 0x7fffffff {
		return nil, 0
	}
	last, _ := call.GetValueById(call.Args[1])
	if !isVararg(last) {
		return nil, 0
	}
	return last, int(n - 1)
}

// A final ellipsis stands for the remainder of the argument list. Project
// from this invocation only. Unknown calls keep their ordinary result.
func (b *singleFileBuilder) forwardedResults(v ssa.Value, width int) ([]ssa.Value, bool) {
	call, ok := ssa.ToCall(v)
	if !ok {
		return nil, false
	}
	if source, offset := selectedTail(call); source != nil && width >= 0 {
		values := make([]ssa.Value, 0, width)
		for i := 0; i < width; i++ {
			values = append(values, b.ReadMemberCallValue(source, b.EmitConstInstPlaceholder(i+offset)))
		}
		return values, true
	}
	if call.IsEllipsis {
		return nil, false
	}
	target, _ := call.GetValueById(call.Method)
	fn, ok := ssa.ToFunction(target)
	if !ok || fn.VariadicParameterIndex() < 0 || len(fn.Return) != 1 || fn == b.Function {
		return nil, false
	}
	prefix, offset, ok := returnedTail(fn, call)
	if !ok {
		return nil, false
	}
	start := fn.VariadicParameterIndex() + offset
	count := prefix + max(0, len(call.Args)-start)
	if width >= 0 {
		count = min(width, count)
	}
	values := make([]ssa.Value, 0, count)
	for i := 0; i < count; i++ {
		if i < prefix {
			call.Unpack = true
			values = append(values, b.ReadMemberCallValue(call, b.EmitConstInstPlaceholder(i)))
		} else {
			value, ok := call.GetValueById(call.Args[start+i-prefix])
			if !ok {
				return nil, false
			}
			values = append(values, value)
		}
	}
	return values, true
}

// Only expand as far as a known callee can observe. Leave the pack intact
// when it escapes, or its indices are data-dependent. A sparse or huge key
// cannot cause an allocation proportional to the index.
func argumentWidth(fn *ssa.Function) int {
	start := fn.VariadicParameterIndex()
	if start < 0 {
		return len(fn.Params)
	}
	formal, ok := fn.GetValueById(fn.Params[start])
	if !ok || formal.HasUsers() {
		return -1
	}
	width := start
	for _, id := range fn.ParameterMembers {
		val, ok := fn.GetValueById(id)
		if !ok {
			return -1
		}
		pm, ok := ssa.ToParameterMember(val)
		if !ok || pm.MemberCallKind != ssa.ParameterMemberCall || pm.MemberCallObjectIndex != start {
			continue
		}
		key, _ := pm.GetValueById(pm.MemberCallKey)
		c, ok := ssa.ToConstInst(key)
		if !ok {
			return -1
		}
		n, ok := c.Index(len(fn.ParameterMembers))
		if !ok {
			return -1
		}
		width = max(width, start+n+1)
	}
	return width
}

// Follow a single, unambiguous return forwarding the exact same tail.
// A captured relay is resolved from the specific caller's binding.
func returnedTail(fn *ssa.Function, site *ssa.Call) (int, int, bool) {
	var seen map[int64]bool
	for {
		start := fn.VariadicParameterIndex()
		if start < 0 || len(fn.Return) != 1 {
			return 0, 0, false
		}
		v, _ := fn.GetValueById(fn.Return[0])
		ret, ok := ssa.ToReturn(v)
		if !ok || len(ret.Results) == 0 {
			return 0, 0, false
		}
		prefix := len(ret.Results) - 1
		id := ret.Results[prefix]
		if id == fn.Params[start] {
			return prefix, 0, true
		}
		tail, _ := fn.GetValueById(id)
		next, ok := ssa.ToCall(tail)
		if !ok {
			return 0, 0, false
		}
		if pack, offset := selectedTail(next); pack != nil && pack.GetId() == fn.Params[start] {
			return prefix, offset, true
		}
		if prefix != 0 || !next.IsEllipsis || next.Binding[ssa.VariadicArgsBinding] != fn.Params[start] {
			return 0, 0, false
		}
		method, _ := next.GetValueById(next.Method)
		if p, ok := ssa.ToParameter(method); ok && p.IsFreeValue {
			method, _ = site.GetValueById(site.Binding[p.GetName()])
		}
		actual, ok := ssa.ToFunction(method)
		if !ok || seen[actual.GetId()] {
			return 0, 0, false
		}
		if seen == nil {
			seen = make(map[int64]bool)
		}
		seen[fn.GetId()] = true
		fn, site = actual, next
	}
}
