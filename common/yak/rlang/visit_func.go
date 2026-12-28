package rlang

import (
	"strings"

	rparser "github.com/yaklang/yaklang/common/yak/rlang/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *rVisitor) evalFunction(n *rparser.Function_definitionContext, name string) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	if name == "" || name == "anonymous" {
		name = "anonymous"
	}
	fn := v.NewFunc(name)
	prev := v.FunctionBuilder
	v.FunctionBuilder = v.PushFunction(fn)
	if params := n.Parameters(); params != nil {
		for _, raw := range params.AllParameter() {
			p, ok := raw.(*rparser.ParameterContext)
			if !ok || p == nil {
				continue
			}
			if p.ELLIPSIS() != nil {
				v.NewParam("...")
				continue
			}
			if p.GetName() != nil {
				v.NewParam(strings.TrimSpace(p.GetName().GetText()))
			}
		}
	}
	var last ssa.Value
	if n.GetBody() != nil {
		last = v.nilValue(v.eval(n.GetBody()))
	}
	if !v.IsBlockFinish() && !v.IsStop() {
		v.EmitReturn([]ssa.Value{v.nilValue(last)})
	}
	v.Finish()
	v.FunctionBuilder = v.PopFunction()
	v.FunctionBuilder = prev
	return fn
}
