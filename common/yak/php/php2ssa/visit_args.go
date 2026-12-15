package php2ssa

import (
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Nested argument lists invoke successive return values. Index suffixes
// apply to the last call, and must not be discarded or evaluated twice.
func (y *builder) visitCallChain(target ssa.Value, raw phpparser.IActualArgumentsContext, name string) ssa.Value {
	if y == nil || raw == nil || y.IsStop() {
		return nil
	}
	i, ok := raw.(*phpparser.ActualArgumentsContext)
	if !ok {
		return nil
	}
	for n, group := range i.AllArguments() {
		// The grammar accepts unset both as a statement and a call.
		if n == 0 && foldPHPName(name) == "unset" {
			for _, arg := range group.AllActualArgument() {
				if v, ok := arg.Expression().(*phpparser.VariableExpressionContext); ok {
					y.unsetVariable(v.FlexiVariable())
				}
			}
			return y.EmitConstInstNil()
		}
		if n == 0 && foldPHPName(name) == "array" && group.Ellipsis() == nil {
			target = y.arrayInvocation(target, group)
			continue
		}
		args, ellipsis := y.VisitArguments(group)
		if n == 0 && name == "define" && len(args) >= 2 && args[0] != nil {
			target = y.EmitConstInstPlaceholder(y.AssignConst(args[0].String(), args[1]))
		} else {
			target = y.emitInvocation(target, args, ellipsis, group)
		}
	}
	for _, suffix := range i.AllSquareCurlyExpression() {
		if key := y.VisitSquareCurlyExpression(suffix); key != nil {
			target = y.ReadMemberCallValue(target, key)
		}
	}
	return target
}

func (y *builder) VisitArguments(raw phpparser.IArgumentsContext) ([]ssa.Value, bool) {
	if y == nil || raw == nil || y.IsStop() {
		return nil, false
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*phpparser.ArgumentsContext)
	if i == nil {
		return nil, false
	}
	tmp := y.isFunction
	y.isFunction = false
	defer func() {
		y.isFunction = tmp
	}()
	var ret []ssa.Value

	var ellipsis bool
	if i.Ellipsis() != nil {
		return ret, true
	}
	for _, arg := range i.AllActualArgument() {
		value, b := y.VisitActualArgument(arg)
		if b {
			ellipsis = true
		}
		ret = append(ret, value)
	}

	return ret, ellipsis
}

func (y *builder) VisitActualArgument(raw phpparser.IActualArgumentContext) (ssa.Value, bool) {
	if y == nil || raw == nil || y.IsStop() {
		return nil, false
	}
	recoverRange := y.SetRange(raw)
	defer recoverRange()
	i, _ := raw.(*phpparser.ActualArgumentContext)
	if i == nil {
		return nil, false
	}

	if i.Expression() != nil {
		val := y.VisitExpression(i.Expression())
		return val, i.Ellipsis() != nil
	} else if i.Ampersand() != nil {
		return y.VisitChain(i.Chain()), false
	}
	return nil, false
}

// The parser also represents array(v, ...) as a call. Preserve its
// original arguments for whole-array and iteration queries, and attach
// individual indexed cells so reads and copies can select one element.
func (y *builder) arrayInvocation(target ssa.Value, group phpparser.IArgumentsContext) ssa.Value {
	prev := y.isFunction
	y.isFunction = false
	defer func() { y.isFunction = prev }()
	args := group.AllActualArgument()
	values := make([]ssa.Value, len(args))
	refs := make([]*referenceCell, len(args))
	spread := false
	for n, arg := range args {
		if ref := referenceVariable(arg.Expression(), arg.Chain()); ref != nil {
			values[n], refs[n] = y.referenceSource(ref)
		} else {
			v, isSpread := y.VisitActualArgument(arg)
			if _, ok := arg.Expression().(*phpparser.VariableExpressionContext); ok {
				v = y.copyArray(v)
			}
			values[n] = v
			spread = spread || isSpread
		}
	}
	result := y.emitInvocation(target, values, spread, group)
	if call, ok := ssa.ToCall(result); ok && !spread {
		y.GetProgram().AnalysisCache.Store(phpArrayKey(call.GetId()), struct{}{})
		for n, v := range values {
			key := y.EmitConstInstPlaceholder(int64(n))
			y.assignReference(y.CreateMemberCallVariable(call, key), v, refs[n])
		}
	}
	return result
}
