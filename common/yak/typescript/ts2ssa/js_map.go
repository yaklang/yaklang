package ts2ssa

import (
	"math"
	"strconv"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/ast"
)

// Map distinguishes types and uses object identity. Keep every user
// string in its own namespace. For Number keys, SameValueZero merges
// both signs of zero and all NaNs.
func (b *builder) jsMapKey(key ssa.Value) ssa.Value {
	if isJSUndefined(key) {
		return b.EmitConstInst("undefined")
	}
	if obj, ok := ssa.ToMake(key); ok && obj.GetId() > 0 && !obj.Masked() {
		return b.EmitConstInst("object:" + strconv.FormatInt(obj.GetId(), 10))
	}
	c, ok := ssa.ReachingConstant(key)
	if !ok {
		return key
	}
	var n float64
	switch k := c.GetRawValue().(type) {
	case nil:
		return b.EmitConstInst("null")
	case string:
		return b.EmitConstInst("string:" + k)
	case bool:
		return b.EmitConstInst(k)
	case float64:
		n = k
	case int:
		n = float64(k)
	case int64:
		n = float64(k)
	default:
		return key
	}
	if n == 0 {
		n = 0
	}
	if math.IsNaN(n) {
		return b.EmitConstInst("number:NaN")
	}
	return b.EmitConstInst("number:" + strconv.FormatFloat(n, 'g', -1, 64))
}

// A literal iterable is safe to inspect only if every element is
// present and no spread changes its positions. Do not revisit arguments.
func (b *builder) mapEntries(expr *ast.Node, v ssa.Value) ([][2]ssa.Value, bool) {
	if isKnownJSNullish(v) {
		return nil, true
	}
	node := ast.SkipOuterExpressions(expr, ast.OEKAll)
	if node == nil || !ast.IsArrayLiteralExpression(node) {
		return nil, false
	}
	list := node.AsArrayLiteralExpression().Elements
	if list == nil || len(list.Nodes) > 128 {
		return nil, false
	}
	pairs := make([][2]ssa.Value, 0, len(list.Nodes))
	for i, item := range list.Nodes {
		entry := ast.SkipOuterExpressions(item, ast.OEKAll)
		if entry == nil || !ast.IsArrayLiteralExpression(entry) {
			return nil, false
		}
		elems := entry.AsArrayLiteralExpression().Elements
		if elems == nil || len(elems.Nodes) < 2 || ast.IsSpreadElement(elems.Nodes[0]) || ast.IsSpreadElement(elems.Nodes[1]) {
			return nil, false
		}
		pair, ok := ssa.GetLatestMemberByKeyString(v, strconv.Itoa(i))
		if !ok {
			return nil, false
		}
		key, ok := ssa.GetLatestMemberByKeyString(pair, "0")
		if !ok {
			return nil, false
		}
		val, ok := ssa.GetLatestMemberByKeyString(pair, "1")
		if !ok {
			return nil, false
		}
		pairs = append(pairs, [2]ssa.Value{b.jsMapKey(key), val})
	}
	return pairs, true
}

func (b *builder) constructMap(node *ast.NewExpression, ctor ssa.Value) ssa.Value {
	var args []ssa.Value
	var pairs [][2]ssa.Value
	known := true
	if node.Arguments != nil {
		for _, expr := range node.Arguments.Nodes {
			v := b.VisitRightValueExpression(expr)
			if utils.IsNil(v) {
				v = b.emitJSUndefined()
				known = false
			}
			args = append(args, v)
		}
		if len(args) > 0 && known {
			pairs, known = b.mapEntries(node.Arguments.Nodes[0], args[0])
		}
	}
	instance := b.EmitCall(b.NewCall(ctor, args))
	if instance == nil {
		return b.emitJSUndefined()
	}
	if !known {
		return instance
	}
	instance.SetType(ssa.NewMapType(ssa.CreateAnyType(), ssa.CreateAnyType()))
	m := &ssa.KnownMap{}
	m.Bind(instance)
	for _, pair := range pairs {
		if _, ok := m.Put(b.FunctionBuilder, pair[0], pair[1]); !ok {
			return instance
		}
	}
	if b.jsMaps == nil {
		b.jsMaps = make(map[int64]*ssa.KnownMap)
	}
	b.jsMaps[instance.GetId()] = m
	return instance
}

// Keep the invocation in the IR. Bind the returned value to the entry
// at the point of the read, even if the same key is overwritten later.
func (b *builder) applyMapMethod(node *ast.CallExpression, call *ssa.Call, callee ssa.Value, args []ssa.Value) {
	var bound *ssa.KnownMap
	for _, arg := range args {
		if m := b.jsMaps[arg.GetId()]; m != nil {
			if bound == nil {
				bound = m
			} else {
				m.Invalidate()
				bound.Invalidate()
			}
		}
	}
	if bound != nil {
		if b.applyMapHelper(call, callee, args, bound) {
			return
		}
		bound.Invalidate()
	}
	if !callee.IsUndefined() || (!ast.IsPropertyAccessExpression(node.Expression) && !ast.IsElementAccessExpression(node.Expression)) {
		return
	}
	pair, ok := ssa.GetLatestObjectKeyPair(callee)
	if !ok || pair.Object == nil {
		return
	}
	recv := pair.Object
	m := b.jsMaps[recv.GetId()]
	if m == nil {
		return
	}
	method, ok := ssa.ToConstInst(pair.Key)
	if !ok || !method.IsString() {
		m.Invalidate()
		return
	}
	b.modelMapInvocation(call, recv, m, method.VarString(), args)
}

// A helper can be summarized without guessing at control flow when its
// entire body returns one call on a parameter. Project the operands using
// the current invocation. The same helper can be called on unrelated maps.
func (b *builder) applyMapHelper(call *ssa.Call, callee ssa.Value, args []ssa.Value, m *ssa.KnownMap) bool {
	fn, ok := ssa.ToFunction(callee)
	if !ok || !fn.IsFinished() || fn.ExplicitReceiver || fn.IsExtern() || len(fn.Blocks) != 1 || len(fn.ParameterMembers) != 1 || len(fn.Return) != 1 || len(fn.FreeValues) != 0 || len(fn.Params) != len(args) || call.IsEllipsis {
		return false
	}
	inst, ok := fn.GetInstructionById(fn.Blocks[0])
	if !ok {
		return false
	}
	block, ok := ssa.ToBasicBlock(inst)
	if !ok || len(block.Phis) != 0 {
		return false
	}
	var operation *ssa.Call
	for _, id := range block.Insts {
		x, _ := fn.GetInstructionById(id)
		if x == nil {
			return false
		}
		switch x.GetOpcode() {
		case ssa.SSAOpcodeConstInst, ssa.SSAOpcodeReturn:
		case ssa.SSAOpcodeCall:
			if operation != nil {
				return false
			}
			operation, _ = ssa.ToCall(x)
		default:
			return false
		}
	}
	if operation == nil || operation.IsEllipsis || operation.Method != fn.ParameterMembers[0] {
		return false
	}
	inst, _ = fn.GetInstructionById(fn.Return[0])
	ret, ok := ssa.ToReturn(inst)
	if !ok || len(ret.Results) != 1 || ret.Results[0] != operation.GetId() {
		return false
	}
	raw, _ := fn.GetValueById(operation.Method)
	pm, ok := ssa.ToParameterMember(raw)
	if !ok || pm.MemberCallKind != ssa.ParameterMemberCall || pm.MemberCallObjectIndex < 0 || pm.MemberCallObjectIndex >= len(args) {
		return false
	}
	recv := args[pm.MemberCallObjectIndex]
	if b.jsMaps[recv.GetId()] != m {
		return false
	}
	key, _ := fn.GetValueById(pm.MemberCallKey)
	name, ok := ssa.ToConstInst(key)
	if !ok || !name.IsString() {
		return false
	}
	var actual []ssa.Value
	for _, id := range operation.Args {
		arg, _ := fn.GetValueById(id)
		if param, ok := ssa.ToParameter(arg); ok && !param.IsFreeValue && param.FormalParameterIndex >= 0 && param.FormalParameterIndex < len(args) && param.FormalParameterIndex != pm.MemberCallObjectIndex {
			actual = append(actual, args[param.FormalParameterIndex])
		} else if c, ok := ssa.ToConstInst(arg); ok && c.ConstType == ssa.ConstTypeNormal && c.Origin == 0 {
			actual = append(actual, b.EmitConstInst(c.GetRawValue()))
		} else {
			return false
		}
	}
	b.modelMapInvocation(call, recv, m, name.VarString(), actual)
	return true
}

func (b *builder) modelMapInvocation(call *ssa.Call, recv ssa.Value, m *ssa.KnownMap, name string, args []ssa.Value) {
	fb := b.FunctionBuilder
	var result ssa.Value
	switch {
	case name == "get" && len(args) == 1:
		value, known := m.Lookup(fb, b.jsMapKey(args[0]))
		if !known && value == nil {
			return
		}
		if value == nil {
			value = b.emitJSUndefined()
		}
		if !known {
			value = b.EmitPhi(ssa.MapDefaultPhi, ssa.Values{value, b.emitJSUndefined()})
		}
		result = value
	case name == "set" && len(args) == 2:
		if _, ok := m.Put(fb, b.jsMapKey(args[0]), args[1]); !ok {
			m.Invalidate()
			return
		}
		b.jsMaps[call.GetId()] = m
		result = recv
	case (name == "delete" || name == "has") && len(args) == 1:
		key := b.jsMapKey(args[0])
		v, known := m.Lookup(fb, key)
		if name == "delete" {
			if _, ok := m.Remove(fb, key); !ok {
				m.Invalidate()
				return
			}
		}
		if known {
			result = b.EmitConstInst(v != nil)
		}
	case name == "clear" && len(args) == 0:
		m.Clear(fb)
		result = b.emitJSUndefined()
	default:
		m.Invalidate()
	}
	if !utils.IsNil(result) {
		call.BindInput(ssa.ModeledResultBinding, result)
		call.SetType(result.GetType())
	}
}
