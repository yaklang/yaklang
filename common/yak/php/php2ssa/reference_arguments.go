package php2ssa

import (
	"strings"

	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type phpRefParams int64
type phpRefFields int64
type refFormal struct {
	name     string
	variadic bool
}
type refField struct {
	key   ssa.Value
	name  string
	index int
}

func (y *builder) recordRefParams(fn *ssa.Function, raw phpparser.IFormalParameterListContext) {
	if fn == nil || raw == nil {
		return
	}
	var refs map[int]refFormal
	for i, p := range raw.AllFormalParameter() {
		if p.Ampersand() != nil && p.VariableInitializer() != nil && p.VariableInitializer().VarName() != nil {
			if refs == nil {
				refs = make(map[int]refFormal)
			}
			refs[i] = refFormal{p.VariableInitializer().VarName().GetText(), p.Ellipsis() != nil}
		}
	}
	if len(refs) > 0 {
		fn.GetProgram().AnalysisCache.Store(phpRefParams(fn.GetId()), refs)
	}
}

func refParameters(fn *ssa.Function) map[int]refFormal {
	if fn == nil || fn.GetProgram() == nil {
		return nil
	}
	if v, ok := fn.GetProgram().AnalysisCache.Load(phpRefParams(fn.GetId())); ok {
		return v.(map[int]refFormal)
	}
	return nil
}

func (y *builder) copyArrayArguments(fn *ssa.Function, args []ssa.Value) {
	// External declarations have no PHP body that could write a copy.
	// Preserve the caller's array node for whole-argument queries.
	if len(args) == 0 || fn == nil || fn.IsExtern() {
		return
	}
	refs := refParameters(fn)
	for i, arg := range args {
		if ref, ok := refs[i]; ok {
			if ref.variadic {
				return
			}
			continue
		}
		args[i] = y.copyArray(arg)
	}
}

func (y *builder) recordConstructorRefs(fn *ssa.Function, obj ssa.Value) {
	refs := refParameters(fn)
	if len(refs) == 0 || y.refs(false) == nil {
		return
	}
	var fields []refField
	for _, p := range ssa.GetLastWinsMemberPairs(obj) {
		if cell := y.sharedCell(obj, p.Key); cell != nil {
			for i, ref := range refs {
				if cell.name == ref.name && !ref.variadic {
					fields = append(fields, refField{p.Key, ref.name, i})
					break
				}
			}
		}
	}
	if len(fields) > 0 {
		fn.GetProgram().AnalysisCache.Store(phpRefFields(fn.GetId()), fields)
	}
}

func (y *builder) applyConstructorRefs(obj ssa.Value, raw phpparser.IArgumentsContext) {
	c, ok := ssa.ToCall(obj)
	if !ok {
		return
	}
	m, ok := c.GetValueById(c.Method)
	if !ok {
		return
	}
	fn, ok := ssa.ToFunction(m)
	if !ok {
		return
	}
	v, ok := fn.GetProgram().AnalysisCache.Load(phpRefFields(fn.GetId()))
	if !ok {
		return
	}
	var named map[string]string
	args := raw.AllActualArgument()
	names := make([]string, len(args))
	for i, actual := range args {
		a, ok := actual.Expression().(*phpparser.VariableExpressionContext)
		if !ok {
			continue
		}
		name, ok := y.getSimpleFlexiVariableRawName(a.FlexiVariable())
		if !ok {
			continue
		}
		if n := actual.ArgumentName(); n != nil && n.Identifier() != nil {
			if named == nil {
				named = make(map[string]string)
			}
			named[n.Identifier().GetText()] = name
		} else {
			names[i] = name
		}
	}
	for _, f := range v.([]refField) {
		name := named[strings.TrimPrefix(f.name, "$")]
		if name == "" && f.index < len(names) {
			name = names[f.index]
		}
		if name != "" {
			y.shareSlot(obj, f.key, name)
		}
	}
}

func (y *builder) assignExpression(variable *ssa.Variable, expr phpparser.IExpressionContext, op string, value ssa.Value) ssa.Value {
	if _, ok := expr.(*phpparser.VariableExpressionContext); ok && op == "=" {
		value = y.copyArray(value)
	}
	y.assignPHPValue(variable, value)
	return value
}
