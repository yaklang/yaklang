package rlang

import (
	"fmt"
	"math"
	"strings"

	rparser "github.com/yaklang/yaklang/common/yak/rlang/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *rVisitor) callWithArgs(call *rparser.CallContext, piped ssa.Value) ssa.Value {
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	name := ""
	if ident, ok := call.GetFunction().(*rparser.IdentifierContext); ok {
		name = strings.TrimSpace(ident.GetText())
	}
	var raw []rparser.IArgumentContext
	if list := call.Argument_list(); list != nil {
		raw = list.AllArgument()
	}
	if name == "switch" {
		return v.evalSwitch(call, piped, raw)
	}
	var named []namedValue
	if piped != nil {
		named = append(named, namedValue{val: piped})
	}
	for _, arg := range raw {
		key, node := argumentParts(arg)
		named = append(named, namedValue{name: key, val: v.eval(node)})
	}
	if name == "c" || name == "list" {
		return v.builtinAggregate(named)
	}
	args := make([]ssa.Value, len(named))
	for i, arg := range named {
		args[i] = arg.val
	}
	if name == "return" && v.Function != v.root {
		if len(args) == 0 {
			v.EmitReturn(nil)
		} else {
			v.EmitReturn([]ssa.Value{v.nilValue(args[0])})
		}
		return v.EmitConstInstNil()
	}
	if name == "print" || name == "cat" {
		var last ssa.Value
		for _, arg := range args {
			last = v.callByName("println", []ssa.Value{arg})
		}
		if last == nil {
			last = v.callByName("println", nil)
		}
		return last
	}
	if name == "println" {
		return v.callByName("println", args)
	}
	switch name {
	case "invisible":
		if len(args) > 0 {
			return args[0]
		}
		return v.EmitConstInstNil()
	case "paste0", "paste":
		sep := " "
		if name == "paste0" {
			sep = ""
		}
		parts := make([]string, 0, len(args))
		allConst := true
		for _, arg := range args {
			txt, ok := rConstString(arg)
			if !ok {
				allConst = false
				break
			}
			parts = append(parts, txt)
		}
		if allConst {
			return v.EmitConstInst(strings.Join(parts, sep))
		}
		return v.callRuntime(name, args)
	case "nchar", "length", "toupper", "tolower", "trimws":
		if len(args) == 1 {
			if txt, ok := rConstString(args[0]); ok {
				switch name {
				case "nchar", "length":
					return v.EmitConstInst(int64(len([]rune(txt))))
				case "toupper":
					return v.EmitConstInst(strings.ToUpper(txt))
				case "tolower":
					return v.EmitConstInst(strings.ToLower(txt))
				case "trimws":
					return v.EmitConstInst(strings.TrimSpace(txt))
				}
			}
		}
		return v.callRuntime(name, args)
	case "abs", "sqrt", "floor", "ceiling", "round":
		if len(args) == 1 {
			if num, ok := rConstFloat(args[0]); ok {
				switch name {
				case "abs":
					return v.EmitConstInst(math.Abs(num))
				case "sqrt":
					return v.EmitConstInst(math.Sqrt(num))
				case "floor":
					return v.EmitConstInst(math.Floor(num))
				case "ceiling":
					return v.EmitConstInst(math.Ceil(num))
				case "round":
					return v.EmitConstInst(math.Round(num))
				}
			}
		}
		return v.callRuntime(name, args)
	}
	if call.GetFunction() == nil {
		return v.EmitConstInstNil()
	}
	target := v.eval(call.GetFunction())
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *rVisitor) evalCall(call *rparser.CallContext) ssa.Value {
	if call == nil {
		return v.EmitConstInstNil()
	}
	return v.callWithArgs(call, nil)
}

// switch is a special form: lower each alternative inside its own block,
// not as an eagerly evaluated argument of an opaque runtime call.
func (v *rVisitor) evalSwitch(call *rparser.CallContext, selector ssa.Value, args []rparser.IArgumentContext) ssa.Value {
	if selector == nil && len(args) > 0 {
		_, node := argumentParts(args[0])
		selector = v.eval(node)
		args = args[1:]
	}
	if selector == nil || len(args) == 0 || v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	type arm struct {
		label string
		body  rparser.IExpressionContext
	}
	var arms []arm
	byName := false
	for _, arg := range args {
		label, body := argumentParts(arg)
		byName = byName || label != ""
		arms = append(arms, arm{label, body})
	}
	if c, ok := ssa.ToConstInst(selector); ok {
		byName = c.IsString()
	}
	tmp := v.tempName("switch", call.GetStart().GetStart())
	v.assignName(tmp, v.EmitConstInstNil())
	sw := v.BuildSwitch()
	sw.AutoBreak, sw.MatchLabels = true, true
	sw.BuildCondition(func() ssa.Value { return selector })
	if byName {
		for i, item := range arms {
			if item.label == "" {
				sw.BuildDefault(func() { v.assignName(tmp, v.eval(item.body)) })
				arms = append(arms[:i], arms[i+1:]...)
				break
			}
		}
	}
	sw.BuildCaseSize(len(arms))
	sw.SetCase(func(i int) []ssa.Value {
		if byName {
			return []ssa.Value{v.EmitConstInst(arms[i].label)}
		}
		return []ssa.Value{v.intValue(int64(i + 1))}
	})
	sw.BuildBody(func(i int) { v.assignName(tmp, v.eval(arms[i].body)) })
	sw.Finish()
	return v.readIdentifierName(tmp)
}

func (v *rVisitor) evalIf(n *rparser.If_statementContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	tmp := v.tempName("if", n.GetStart().GetStart())
	v.AssignVariable(v.CreateVariable(tmp), v.EmitConstInstNil())
	ib := v.CreateIfBuilder()
	ib.SetCondition(func() ssa.Value {
		if c := v.eval(n.GetCondition()); c != nil {
			return c
		}
		return v.EmitConstInst(false)
	}, func() {
		v.assignName(tmp, v.eval(n.GetConsequence()))
	})
	if n.GetAlternative() != nil {
		ib.SetElse(func() {
			v.assignName(tmp, v.eval(n.GetAlternative()))
		})
	}
	ib.Build()
	return v.readIdentifierName(tmp)
}

func rConstString(val ssa.Value) (string, bool) {
	ci, ok := val.(*ssa.ConstInst)
	if !ok || ci == nil || ci.GetRawValue() == nil {
		return "", false
	}
	switch raw := ci.GetRawValue().(type) {
	case string:
		return raw, true
	case bool:
		if raw {
			return "TRUE", true
		}
		return "FALSE", true
	case int:
		return fmt.Sprintf("%d", raw), true
	case int64:
		return fmt.Sprintf("%d", raw), true
	case float64:
		return fmt.Sprintf("%g", raw), true
	}
	return "", false
}

func rConstFloat(val ssa.Value) (float64, bool) {
	ci, ok := val.(*ssa.ConstInst)
	if !ok || ci == nil || ci.GetRawValue() == nil {
		return 0, false
	}
	switch raw := ci.GetRawValue().(type) {
	case int:
		return float64(raw), true
	case int64:
		return float64(raw), true
	case float64:
		return raw, true
	}
	return 0, false
}
