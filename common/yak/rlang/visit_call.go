package rlang

import (
	"fmt"
	"math"
	"strings"

	rparser "github.com/yaklang/yaklang/common/yak/rlang/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *rVisitor) callWithArgs(call *rparser.CallContext, named []namedValue) ssa.Value {
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	name := ""
	if ident, ok := call.GetFunction().(*rparser.IdentifierContext); ok {
		name = strings.TrimSpace(ident.GetText())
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
	return v.callWithArgs(call, v.namedArguments(call.Argument_list()))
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
