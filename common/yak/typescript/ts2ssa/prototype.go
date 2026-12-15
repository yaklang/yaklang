package ts2ssa

import (
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/typescript/frontend/ast"
)

// Save the object at construction time, not its members. Later writes
// to that object are visible; replacing the constructor's prototype
// affects only instances constructed after the replacement.
func (b *builder) rememberPrototype(instance, constructor ssa.Value) {
	fn, ok := ssa.ToFunction(constructor)
	if !ok || fn.IsExtern() || utils.IsNil(instance) {
		return
	}
	proto, exists := ssa.GetLatestMemberByKeyString(fn, "prototype")
	if !exists {
		proto = b.ReadMemberCallValue(fn, b.EmitConstInst("prototype"))
	}
	if utils.IsNil(proto) {
		return
	}
	if b.jsPrototype == nil {
		b.jsPrototype = make(map[int64]ssa.Value)
	}
	b.jsPrototype[instance.GetId()] = proto
}

func (b *builder) inheritedProperty(obj, key ssa.Value) ssa.Value {
	if len(b.jsPrototype) == 0 || utils.IsNil(obj) || utils.IsNil(key) {
		return nil
	}
	proto := b.jsPrototype[obj.GetId()]
	if proto == nil || obj.Masked() {
		return nil
	}
	if _, ok := ssa.GetLatestMemberByKey(obj, key); ok {
		return nil
	}
	v, ok := ssa.GetLatestMemberByKey(proto, key)
	if !ok {
		return nil
	}

	if fn, ok := ssa.ToFunction(v); ok {
		return fn
	}
	return b.ReadMemberCallMethodOrValue(proto, key)
}

// Nested ordinary functions have their own receiver; arrows inherit it.
func usesFunctionReceiver(body *ast.Node) bool {
	if body == nil {
		return false
	}
	var visit func(*ast.Node) bool
	visit = func(n *ast.Node) bool {
		if n == nil {
			return false
		}
		if n.Kind == ast.KindThisKeyword {
			return true
		}
		if ast.IsFunctionLike(n) && n.Kind != ast.KindArrowFunction {
			return false
		}
		return n.ForEachChild(visit)
	}
	return visit(body)
}

// Keep the receiver from this evaluation. Looking it up on the callee
// would select the shared prototype instead of the actual instance.
func (b *builder) callTarget(expr *ast.Node) (ssa.Value, ssa.Value) {
	if expr == nil {
		return nil, nil
	}
	var recv ssa.Value
	switch expr.Kind {
	case ast.KindPropertyAccessExpression:
		callee := b.readProperty(expr.AsPropertyAccessExpression(), &recv)
		return callee, recv
	case ast.KindElementAccessExpression:
		obj, key := b.VisitElementAccessExpression(expr.AsElementAccessExpression())
		if utils.IsNil(obj) || utils.IsNil(key) {
			return obj, nil
		}
		if v := b.proxyRead(obj, key); v != nil {
			return v, obj
		}
		if inherited := b.inheritedProperty(obj, key); inherited != nil {
			return inherited, obj
		}
		return b.ReadMemberCallValue(obj, key), obj
	}
	return b.VisitRightValueExpression(expr), nil
}

// An ordinary function used with new keeps its original binding. Creating
// a class of the same name here would overwrite it and split later writes
// to C.prototype from objects already constructed by C.
func (b *builder) constructFunction(node *ast.NewExpression, fn *ssa.Function) ssa.Value {
	var args []ssa.Value
	if node.Arguments != nil {
		for _, arg := range node.Arguments.Nodes {
			val := b.VisitRightValueExpression(arg)
			if utils.IsNil(val) {
				val = b.emitJSUndefined()
			}
			args = append(args, val)
		}
	}
	instance := b.EmitEmptyContainer()
	instance.SetType(ssa.NewObjectType())
	b.rememberPrototype(instance, fn)
	var recv ssa.Value
	if b.usesReceiver(fn) {
		recv = instance
	}
	call := b.EmitCallWithReceiver(b.NewCall(fn, args), recv)
	if call == nil {
		return nil
	}
	return instance
}

func (b *builder) trackReceiver(fn *ssa.Function, body *ast.Node) bool {
	if !usesFunctionReceiver(body) {
		return false
	}
	fn.ExplicitReceiver = true
	return true
}

func (b *builder) usesReceiver(v ssa.Value) bool {
	fn, ok := ssa.ToFunction(v)
	return ok && fn.ExplicitReceiver
}

func (b *builder) jsConstructor(c ssa.Value) *ssa.Function {
	for depth := 0; depth < 16; depth++ {
		p, ok := ssa.ToParameter(c)
		if !ok || !p.IsFreeValue || p.Masked() {
			break
		}
		c = p.GetDefault()
	}
	fn, ok := ssa.ToFunction(c)
	if !ok || !fn.Constructible || fn.IsExtern() || fn == b.Function {
		return nil
	}
	if !fn.IsFinished() && fn.GetProgram() == b.GetProgram() {
		fn.Build()
	}
	if !fn.IsFinished() || len(fn.Return) != 0 {
		return nil
	}
	return fn
}
