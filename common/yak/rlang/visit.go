package rlang

import (
	"fmt"
	"strconv"
	"strings"

	rparser "github.com/yaklang/yaklang/common/yak/rlang/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type rVisitor struct {
	*ssa.FunctionBuilder
	root *ssa.Function
	ast  rparser.IProgramContext
}

func (v *rVisitor) visitRoot() {
	if v.ast == nil {
		return
	}
	for _, expr := range v.ast.AllExpression() {
		if v.IsStop() || v.IsBlockFinish() {
			return
		}
		v.eval(expr)
	}
}

func (v *rVisitor) nilValue(val ssa.Value) ssa.Value {
	if val == nil {
		return v.EmitConstInstNil()
	}
	return val
}

func (v *rVisitor) tempName(prefix string, pos int) string {
	return fmt.Sprintf("__%s_%d", prefix, pos)
}

func (v *rVisitor) callByName(name string, args []ssa.Value) ssa.Value {
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if args == nil {
		args = []ssa.Value{}
	}
	target := v.ReadValue(name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *rVisitor) callRuntime(name string, args []ssa.Value) ssa.Value {
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	target := v.ReadValue(name)
	if target == nil {
		target = v.EmitUndefined(name)
	}
	return v.EmitCall(v.NewCall(target, args))
}

func (v *rVisitor) assignName(name string, val ssa.Value) {
	if name == "" {
		return
	}
	val = v.nilValue(val)
	v.AssignVariable(v.CreateVariable(name), val)
	if fn, ok := ssa.ToFunction(val); ok && fn != nil {
		v.GetProgram().SetExportValue(name, fn)
	}
}

func (v *rVisitor) addField(obj, key, val ssa.Value) {
	if obj == nil || v.IsBlockFinish() {
		return
	}
	if key == nil {
		key = v.EmitConstInstNil()
	}
	v.AssignVariable(v.CreateMemberCallVariable(obj, key), v.nilValue(val))
}

func (v *rVisitor) readIndex(obj, key ssa.Value) ssa.Value {
	if obj == nil {
		return v.EmitConstInstNil()
	}
	if key == nil {
		key = v.EmitConstInstNil()
	}
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if v.isContainer(obj) {
		if val := v.ReadMemberCallValue(obj, key); val != nil {
			return val
		}
	}
	return v.callRuntime("[[", []ssa.Value{obj, key})
}

func (v *rVisitor) builtinAggregate(name string, args []namedValue) ssa.Value {
	container := v.EmitEmptyContainer()
	for i, arg := range args {
		key := arg.name
		var keyVal ssa.Value
		if key != "" {
			keyVal = v.EmitConstInst(key)
		} else {
			keyVal = v.EmitConstInst(int64(i + 1))
		}
		v.addField(container, keyVal, v.evalArgValue(arg))
	}
	return container
}

type namedValue struct {
	name string
	node rparser.IExpressionContext
	val  ssa.Value
}

func (v *rVisitor) evalArgValue(arg namedValue) ssa.Value {
	if arg.val != nil {
		return arg.val
	}
	return v.eval(arg.node)
}

func (v *rVisitor) namedArguments(ctx rparser.IArgument_listContext) []namedValue {
	if ctx == nil {
		return nil
	}
	var out []namedValue
	for _, raw := range ctx.AllArgument() {
		arg, ok := raw.(*rparser.ArgumentContext)
		if !ok || arg == nil {
			continue
		}
		name := ""
		valueNode := arg.GetValue()
		if arg.Argument_name() != nil {
			name = unquoteRString(arg.Argument_name().GetText())
		} else if bin, ok := valueNode.(*rparser.Binary_operatorContext); ok && bin != nil && tokenText(bin.GetOperator()) == "=" {
			if id, ok := bin.GetLhs().(*rparser.IdentifierContext); ok && id != nil {
				name = unquoteRString(id.GetText())
				valueNode = bin.GetRhs()
			}
		}
		out = append(out, namedValue{name: name, node: valueNode})
	}
	return out
}

func (v *rVisitor) callArgs(ctx rparser.IArgument_listContext) []ssa.Value {
	named := v.namedArguments(ctx)
	if len(named) == 0 {
		return nil
	}
	args := make([]ssa.Value, 0, len(named))
	for _, arg := range named {
		args = append(args, v.nilValue(v.eval(arg.node)))
	}
	return args
}

func (v *rVisitor) intValue(n int64) ssa.Value {
	return v.EmitConstInst(n)
}

func parseRInt(text string) (int64, bool) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "_", ""))
	text = strings.TrimSuffix(text, "L")
	if strings.HasPrefix(strings.ToLower(text), "0x") {
		if n, err := strconv.ParseInt(text, 0, 64); err == nil {
			return n, true
		}
		return 0, false
	}
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		return n, true
	}
	return 0, false
}
