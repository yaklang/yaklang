package ssa

import "github.com/yaklang/yaklang/common/utils"

// A pointee materialized while exposing a struct can stand for a formal
// pointer. Record its exact origin, since the same field can be assigned
// several times before the enclosing record escapes.
type projectedPointer int64

// Values inside a copied package record are part of the callee summary.
// Resolve each load against this invocation. Reusing the callee allocation
// would join all the argument vectors of repeated stores.
func (c *Call) publishedRecord(b *FunctionBuilder, root Value) Value {
	if root.GetOpcode() != SSAOpcodeMake || root.GetFunc() == nil || root.GetFunc().GetId() != c.Method {
		return nil
	}
	shape := UnderlyingObjectType(root.GetType())
	if shape == nil || shape.Kind != StructTypeKind || IsPointerLike(root.GetProgram(), root.GetId()) {
		return nil
	}
	state := &packageCopy{call: c, b: b, owner: root.GetFunc(), active: make(map[int64]bool)}
	return state.record(root)
}

type packageCopy struct {
	call   *Call
	b      *FunctionBuilder
	owner  *Function
	active map[int64]bool
	budget AggregateCopyBudget
}

func (cp *packageCopy) record(source Value) Value {
	id := source.GetId()
	if cp.active[id] {
		cp.b.reportMemberLimit("cyclic package record copy")
		return nil
	}
	cp.active[id] = true
	defer delete(cp.active, id)
	pairs := GetLastWinsMemberPairs(source)
	if len(pairs) == 0 || !cp.budget.Reserve(cp.b, len(pairs)) {
		return nil
	}
	vals := make([]Value, len(pairs))
	for i, pair := range pairs {
		v, k := pair.Member, pair.Key
		if utils.IsNil(v) || utils.IsNil(k) || !IsConstInst(k) {
			return nil
		}
		v = cp.field(v)
		if utils.IsNil(v) {
			return nil
		}
		vals[i] = v
	}
	dst := cp.b.InterfaceAddFieldBuild(len(vals), func(i int) Value { return pairs[i].Key }, func(i int) Value { return vals[i] })
	if dst == nil {
		return nil
	}
	dst.SetTypeExact(source.GetType())
	return dst
}

func (cp *packageCopy) field(v Value) Value {
	if cast, ok := ToTypeCast(v); ok {
		if raw, ok := cast.GetValueById(cast.Value); ok && !utils.IsNil(raw) && raw.GetOpcode() == SSAOpcodeParameterMember {
			v = raw
		}
	}
	if v.GetFunc() != cp.owner {
		return v
	}
	if v.GetOpcode() == SSAOpcodeMake {
		if IsPointerLike(v.GetProgram(), v.GetId()) {
			if id, ok := v.GetProgram().AnalysisCache.Load(projectedPointer(v.GetId())); ok {
				if raw, ok := v.GetValueById(id.(int64)); ok && !utils.IsNil(raw) && raw.GetFunc() == cp.owner {
					v = raw
				}
			}
		} else if typ := UnderlyingObjectType(v.GetType()); typ != nil && typ.Kind == StructTypeKind {
			return cp.record(v)
		}
	}
	if pm, ok := ToParameterMember(v); ok {
		actual, _ := pm.GetActualCallParam(cp.call)
		return actual
	}
	if p, ok := ToParameter(v); ok {
		i := p.FormalParameterIndex
		if !p.IsFreeValue && i >= 0 && i < len(cp.call.Args) {
			actual, _ := cp.call.GetValueById(cp.call.Args[i])
			return actual
		}
	}
	return v
}
