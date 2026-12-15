package php2ssa

import (
	"strings"

	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Promoted constructor parameters initialize properties before the first
// statement of the constructor. A write in its body can replace the value.
func (y *builder) promoteParameters(obj ssa.Value, list phpparser.IFormalParameterListContext) {
	if list == nil || obj == nil {
		return
	}
	for _, p := range list.AllFormalParameter() {
		if p == nil || p.VariableInitializer() == nil || p.VariableInitializer().VarName() == nil {
			continue
		}
		visible := false
		for _, m := range p.AllMemberModifier() {
			switch strings.ToLower(m.GetText()) {
			case "public", "private", "protected":
				visible = true
			}
		}
		if !visible {
			continue
		}
		name := p.VariableInitializer().VarName().GetText()
		if value := y.PeekValueInThisFunction(name); value != nil {
			restore := y.SetRange(p)
			key := y.EmitConstInstPlaceholder(strings.TrimPrefix(name, "$"))
			if p.Ampersand() != nil {
				y.shareSlot(obj, key, name)
			}
			y.AssignVariable(y.CreateMemberCallVariable(obj, key), value)
			restore()
		}
	}
}

func (y *builder) orderConstructorArgs(class *ssa.Blueprint, raw phpparser.IArgumentsContext, args []ssa.Value) []ssa.Value {
	if class == nil || len(args) == 0 {
		return args
	}
	fn, _ := ssa.ToFunction(class.GetMagicMethod(ssa.Constructor, y.FunctionBuilder))
	return y.orderNamedArguments(fn, 1, raw, args)
}

// Evaluate expressions in source order. Only then order named arguments
// using the declared signature, excluding any implicit receiver.
func (y *builder) orderNamedArguments(fn *ssa.Function, skip int, raw phpparser.IArgumentsContext, args []ssa.Value) []ssa.Value {
	if fn == nil || raw == nil || len(args) == 0 {
		return args
	}
	actual := raw.AllActualArgument()
	if len(actual) != len(args) || actual[len(actual)-1].ArgumentName() == nil {
		return args
	}
	if !fn.IsFinished() && fn.GetProgram() == y.GetProgram() {
		fn.Build()
	}
	if len(fn.Params) < len(args)+skip {
		return args
	}
	ordered := make([]ssa.Value, len(fn.Params)-skip)
	positions := make(map[string]int, len(ordered))
	params := make([]*ssa.Parameter, len(ordered))
	for i, id := range fn.Params[skip:] {
		v, _ := fn.GetValueById(id)
		p, ok := ssa.ToParameter(v)
		if !ok {
			return args
		}
		positions[strings.TrimPrefix(p.GetName(), "$")] = i
		params[i] = p
	}
	for i, a := range actual {
		slot := i
		if n := a.ArgumentName(); n != nil {
			if n.Identifier() == nil {
				return args
			}
			pos, found := positions[n.Identifier().GetText()]
			if !found {
				return args
			}
			slot = pos
		}
		if ordered[slot] != nil || args[i] == nil {
			return args
		}
		ordered[slot] = args[i]
	}
	for i, p := range params {
		if ordered[i] != nil {
			continue
		}
		if ordered[i] = p.GetDefault(); ordered[i] == nil {
			return args
		}
	}
	return ordered
}
