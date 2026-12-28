package rlang

import (
	"strings"

	rparser "github.com/yaklang/yaklang/common/yak/rlang/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *rVisitor) isContainer(val ssa.Value) bool {
	if val == nil {
		return false
	}
	_, ok := ssa.ToMake(val)
	return ok
}

func (v *rVisitor) ensureContainer(target rparser.IExpressionContext, obj ssa.Value) ssa.Value {
	if v.isContainer(obj) {
		return obj
	}
	container := v.EmitEmptyContainer()
	if target != nil {
		v.assignTarget(target, container)
	}
	return container
}

func (v *rVisitor) assignTarget(target rparser.IExpressionContext, val ssa.Value) {
	if target == nil {
		return
	}
	val = v.nilValue(val)
	switch n := target.(type) {
	case *rparser.IdentifierContext:
		v.assignName(strings.TrimSpace(n.GetText()), val)
	case *rparser.Parenthesized_expressionContext:
		v.assignTarget(n.Expression(), val)
	case *rparser.Extract_operatorContext:
		base := n.GetLhs()
		obj := v.ensureContainer(base, v.eval(base))
		key := v.EmitConstInst(unquoteRString(tokenText(n.GetMember())))
		v.addField(obj, key, val)
	case *rparser.Index_operatorContext:
		v.assignIndex(n.GetObject(), n.GetIndex(), val)
	case *rparser.Double_index_operatorContext:
		v.assignIndex(n.GetObject(), n.GetIndex(), val)
	}
}

func (v *rVisitor) assignIndex(object rparser.IExpressionContext, index rparser.ISubscript_listContext, val ssa.Value) {
	obj := v.ensureContainer(object, v.eval(object))
	var keys []ssa.Value
	if index != nil {
		for _, raw := range index.AllArgument() {
			if arg, ok := raw.(*rparser.ArgumentContext); ok && arg != nil {
				keys = append(keys, v.nilValue(v.eval(arg.GetValue())))
			}
		}
	}
	if len(keys) == 0 {
		keys = []ssa.Value{v.EmitConstInst(int64(1))}
	}
	container := obj
	for i := 0; i < len(keys)-1; i++ {
		next := v.readIndex(container, keys[i])
		if !v.isContainer(next) {
			next = v.EmitEmptyContainer()
			v.addField(container, keys[i], next)
		}
		container = next
	}
	v.addField(container, keys[len(keys)-1], val)
}
