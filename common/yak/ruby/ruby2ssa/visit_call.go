package ruby2ssa

import (
	"strings"

	rubyparser "github.com/yaklang/yaklang/common/yak/ruby/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (v *rubyVisitor) evalArgument(raw rubyparser.IArgumentContext) ssa.Value {
	if raw == nil {
		return v.EmitConstInstNil()
	}
	arg, ok := raw.(*rubyparser.ArgumentContext)
	if !ok || arg == nil {
		return v.EmitConstInstNil()
	}
	if arg.Pair() != nil {
		return v.evalPair(arg.Pair())
	}
	if arg.MINUS() != nil && arg.Expression() != nil {
		return v.EmitUnOp(ssa.OpNeg, v.nilValue(v.eval(arg.Expression())))
	}
	if arg.PLUS() != nil && arg.Expression() != nil {
		return v.nilValue(v.eval(arg.Expression()))
	}
	if arg.COLON() != nil && arg.Hash_key_symbol() != nil {
		container := v.EmitEmptyContainer()
		keyName := strings.TrimSpace(arg.Hash_key_symbol().GetText())
		val := v.nilValue(v.readIdentifier(keyName))
		if arg.Expression() != nil {
			val = v.nilValue(v.eval(arg.Expression()))
		}
		v.AssignVariable(v.CreateMemberCallVariable(container, v.EmitConstInst(keyName)), val)
		return container
	}
	if arg.COLON() != nil && arg.String_() != nil {
		container := v.EmitEmptyContainer()
		key := v.EmitConstInst(v.stringValue(arg.String_()))
		var val ssa.Value = v.EmitConstInstNil()
		if arg.Expression() != nil {
			val = v.nilValue(v.eval(arg.Expression()))
		}
		v.AssignVariable(v.CreateMemberCallVariable(container, key), val)
		return container
	}
	if arg.Expression() != nil {
		return v.nilValue(v.eval(arg.Expression()))
	}
	return v.EmitConstInstNil()
}

func (v *rubyVisitor) evalCommandArgument(raw rubyparser.ICommand_argumentContext) ssa.Value {
	if raw == nil {
		return v.EmitConstInstNil()
	}
	switch arg := raw.(type) {
	case *rubyparser.Command_expr_argContext:
		return v.nilValue(v.eval(arg.Expression()))
	case *rubyparser.Command_kw_argContext:
		container := v.EmitEmptyContainer()
		keyName := strings.TrimSpace(arg.Hash_key_symbol().GetText())
		val := v.nilValue(v.readIdentifier(keyName))
		if arg.Expression() != nil {
			val = v.nilValue(v.eval(arg.Expression()))
		}
		v.AssignVariable(v.CreateMemberCallVariable(container, v.EmitConstInst(keyName)), val)
		return container
	case *rubyparser.Command_string_argContext:
		container := v.EmitEmptyContainer()
		key := v.EmitConstInst(v.stringValue(arg.String_()))
		var val ssa.Value = v.EmitConstInstNil()
		if arg.Expression() != nil {
			val = v.nilValue(v.eval(arg.Expression()))
		}
		v.AssignVariable(v.CreateMemberCallVariable(container, key), val)
		return container
	case *rubyparser.Command_expr_colon_argContext:
		container := v.EmitEmptyContainer()
		key := v.nilValue(v.eval(arg.GetLeft()))
		val := v.nilValue(v.eval(arg.GetRight()))
		v.AssignVariable(v.CreateMemberCallVariable(container, key), val)
		return container
	case *rubyparser.Command_arrow_argContext:
		container := v.EmitEmptyContainer()
		key := v.nilValue(v.eval(arg.GetLeft()))
		val := v.nilValue(v.eval(arg.GetRight()))
		v.AssignVariable(v.CreateMemberCallVariable(container, key), val)
		return container
	}
	return v.EmitConstInstNil()
}

func (v *rubyVisitor) evalArgumentListArg(ctx rubyparser.IArgument_listContext) []ssa.Value {
	var args []ssa.Value
	if al, ok := ctx.(*rubyparser.Argument_listContext); ok && al != nil {
		for _, arg := range al.AllArgument() {
			args = append(args, v.nilValue(v.evalArgument(arg)))
		}
	}
	return args
}

func (v *rubyVisitor) evalBareArgumentsArg(ctx rubyparser.IBare_argumentsContext) []ssa.Value {
	var args []ssa.Value
	if ba, ok := ctx.(*rubyparser.Bare_argumentsContext); ok && ba != nil {
		if arg := ba.Command_argument(); arg != nil {
			args = append(args, v.nilValue(v.evalCommandArgument(arg)))
		}
		for _, arg := range ba.AllCommand_tail_argument() {
			args = append(args, v.nilValue(v.evalCommandTailArgument(arg)))
		}
	}
	return args
}

func (v *rubyVisitor) evalCommandTailArgument(raw rubyparser.ICommand_tail_argumentContext) ssa.Value {
	if raw == nil {
		return nil
	}
	switch arg := raw.(type) {
	case *rubyparser.Command_tail_argumentContext:
		if arg.Command_argument() != nil {
			return v.evalCommandArgument(arg.Command_argument())
		}
		if arg.Expression() != nil {
			return v.nilValue(v.eval(arg.Expression()))
		}
	}
	return nil
}

func (v *rubyVisitor) evalCommandArguments(ctx rubyparser.ICommand_argumentsContext) []ssa.Value {
	var args []ssa.Value
	if ca, ok := ctx.(*rubyparser.Command_argumentsContext); ok && ca != nil {
		if arg := ca.Command_argument(); arg != nil {
			args = append(args, v.nilValue(v.evalCommandArgument(arg)))
		}
		for _, arg := range ca.AllCommand_tail_argument() {
			args = append(args, v.nilValue(v.evalCommandTailArgument(arg)))
		}
	}
	return args
}

func (v *rubyVisitor) evalCallArgumentsArg(ctx rubyparser.ICall_argumentsContext) []ssa.Value {
	if ctx == nil {
		return nil
	}
	ca, ok := ctx.(*rubyparser.Call_argumentsContext)
	if !ok || ca == nil {
		return nil
	}
	if ca.Argument_list() != nil {
		return v.evalArgumentListArg(ca.Argument_list())
	}
	if ca.Bare_arguments() != nil {
		return v.evalBareArgumentsArg(ca.Bare_arguments())
	}
	return nil
}

func (v *rubyVisitor) callArgs(call *rubyparser.CallContext) []ssa.Value {
	if call == nil {
		return nil
	}
	if call.Call_arguments() != nil {
		return v.evalCallArgumentsArg(call.Call_arguments())
	}
	if call.Argument_list() != nil {
		return v.evalArgumentListArg(call.Argument_list())
	}
	if call.Bare_arguments() != nil {
		return v.evalBareArgumentsArg(call.Bare_arguments())
	}
	return nil
}

func (v *rubyVisitor) callReceiverArgs(call *rubyparser.Call_receiverContext) []ssa.Value {
	if call == nil {
		return nil
	}
	if call.Call_arguments() != nil {
		return v.evalCallArgumentsArg(call.Call_arguments())
	}
	return nil
}

func (v *rubyVisitor) callName(call *rubyparser.CallContext) string {
	if call == nil {
		return ""
	}
	if call.Method_name() != nil {
		return call.Method_name().GetText()
	}
	if call.Command_name() != nil {
		return call.Command_name().GetText()
	}
	return ""
}

func (v *rubyVisitor) unqualifiedCall(name string, args []ssa.Value, block rubyparser.ICall_blockContext) ssa.Value {
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if name == "puts" || name == "print" || name == "p" || name == "println" {
		var last ssa.Value
		for _, arg := range args {
			last = v.callByName("println", []ssa.Value{arg})
		}
		if last == nil {
			last = v.callByName("println", nil)
		}
		_ = last
		return v.EmitConstInstNil()
	}
	switch name {
	case "attr_reader":
		v.defineAccessors(args, true, false)
		return v.EmitConstInstNil()
	case "attr_writer":
		v.defineAccessors(args, false, true)
		return v.EmitConstInstNil()
	case "attr_accessor":
		v.defineAccessors(args, true, true)
		return v.EmitConstInstNil()
	case "include":
		v.includeModule(args)
		return v.EmitConstInstNil()
	case "extend":
		v.extendModule(args)
		return v.EmitConstInstNil()
	case "require", "require_relative":
		return v.callRuntime(name, args)
	case "raise", "yield":
		return v.callRuntime(name, args)
	}
	if v.currentClass != nil {
		if self := v.ReadValue("self"); self != nil {
			if fnVal := v.currentClass.GetNormalMethod(name); fnVal != nil {
				if fn, ok := ssa.ToFunction(fnVal); ok && fn != nil {
					return v.EmitCallWithReceiver(v.NewCall(fn, args), self)
				}
			}
		}
	}
	if target := v.ReadValue(name); target != nil {
		if _, ok := ssa.ToFunction(target); ok {
			return v.EmitCall(v.NewCall(target, args))
		}
	}
	res := v.callByName(name, args)
	if block != nil {
		v.evalBlockOnce(block)
	}
	return res
}

func (v *rubyVisitor) evalCall(call *rubyparser.CallContext) ssa.Value {
	if call == nil {
		return v.EmitConstInstNil()
	}
	name := v.callName(call)
	args := v.callArgs(call)
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	return v.unqualifiedCall(name, args, call.Call_block())
}

func (v *rubyVisitor) evalCallReceiver(call *rubyparser.Call_receiverContext) ssa.Value {
	if call == nil {
		return v.EmitConstInstNil()
	}
	name := ""
	if call.GetMethod() != nil {
		name = strings.TrimSpace(call.GetMethod().GetText())
	}
	args := v.callReceiverArgs(call)
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	receiverNode := call.GetReceiver()
	if receiverNode == nil {
		return v.unqualifiedCall(name, args, call.Call_block())
	}

	if constant, ok := receiverNode.(*rubyparser.ConstantContext); ok && constant != nil {
		className := strings.TrimSpace(constant.GetText())
		if bp := v.GetBluePrint(className); bp != nil {
			if name == "new" {
				return v.instantiateClass(bp, args)
			}
			if fnVal := bp.GetStaticMethod(name); fnVal != nil {
				if fn, ok := ssa.ToFunction(fnVal); ok && fn != nil {
					return v.EmitCall(v.NewCall(fn, args))
				}
			}
		}
	}

	receiver := v.nilValue(v.eval(receiverNode))
	if v.IsBlockFinish() {
		return v.EmitConstInstNil()
	}
	if block := call.Call_block(); block != nil {
		if handled, val := v.evalBlockCall(block, receiver, name); handled {
			return val
		}
	}
	res := v.send(receiver, name, args)
	if block := call.Call_block(); block != nil {
		v.evalBlockOnce(block)
	}
	return res
}

func (v *rubyVisitor) instantiateClass(bp *ssa.Blueprint, args []ssa.Value) ssa.Value {
	obj := v.EmitEmptyContainer()
	obj.SetType(bp)
	if initVal := bp.GetNormalMethod("initialize"); initVal != nil {
		if initFn, ok := ssa.ToFunction(initVal); ok && initFn != nil {
			v.EmitCallWithReceiver(v.NewCall(initFn, args), obj)
		}
	}
	return obj
}

func (v *rubyVisitor) blockBodyAndParams(block rubyparser.ICall_blockContext) (rubyparser.IBody_statementContext, []string) {
	if block == nil {
		return nil, nil
	}
	db, ok := block.(*rubyparser.Do_blockContext)
	if !ok || db == nil {
		return nil, nil
	}
	names := rubyParameterNamesFromBlockParameters(db.Block_parameters())
	return db.GetBody(), names
}

func (v *rubyVisitor) evalBlockBody(block rubyparser.ICall_blockContext) ssa.Value {
	db, ok := block.(*rubyparser.Do_blockContext)
	if !ok || db == nil {
		return v.EmitConstInstNil()
	}
	return v.evalRescuableBody(db.GetBody(), db.AllRescue_clause(), db.Ensure_clause())
}

func (v *rubyVisitor) evalBlockOnce(block rubyparser.ICall_blockContext) ssa.Value {
	return v.evalBlockBody(block)
}

func (v *rubyVisitor) evalBlockCall(block rubyparser.ICall_blockContext, receiver ssa.Value, method string) (bool, ssa.Value) {
	body, params := v.blockBodyAndParams(block)
	if body == nil {
		return false, nil
	}
	evalBlockBody := func() ssa.Value { return v.evalBlockBody(block) }
	switch method {
	case "each":
		lb := v.CreateLoopBuilder()
		name := ""
		if len(params) > 0 {
			name = params[0]
		}
		lb.SetIterator(name, receiver)
		lb.SetBody(func() { evalBlockBody() })
		lb.Finish()
		return true, receiver
	case "each_with_index":
		idxName := "__block_index"
		v.AssignVariable(v.CreateVariable(idxName), v.EmitConstInst(int64(0)))
		lb := v.CreateLoopBuilder()
		name := ""
		if len(params) > 0 {
			name = params[0]
		}
		lb.SetIterator(name, receiver)
		lb.SetBody(func() {
			if len(params) > 1 {
				v.assignName(params[1], v.lookupTemp(idxName))
			}
			evalBlockBody()
			cur := v.lookupTemp(idxName)
			v.assignName(idxName, v.EmitBinOp(ssa.OpAdd, cur, v.EmitConstInst(int64(1))))
		})
		lb.Finish()
		return true, receiver
	case "map", "collect", "select", "filter", "reject":
		result := v.EmitEmptyContainer()
		idxName := "__map_index"
		v.AssignVariable(v.CreateVariable(idxName), v.EmitConstInst(int64(1)))
		lb := v.CreateLoopBuilder()
		name := ""
		if len(params) > 0 {
			name = params[0]
		}
		lb.SetIterator(name, receiver)
		lb.SetBody(func() {
			val := v.nilValue(evalBlockBody())
			idx := v.lookupTemp(idxName)
			v.AssignVariable(v.CreateMemberCallVariable(result, idx), val)
			v.assignName(idxName, v.EmitBinOp(ssa.OpAdd, idx, v.EmitConstInst(int64(1))))
		})
		lb.Finish()
		return true, result
	case "times", "upto", "downto":
		lb := v.CreateLoopBuilder()
		name := ""
		if len(params) > 0 {
			name = params[0]
		}
		if method == "times" {
			lb.SetIntegerRange(name, v.EmitConstInst(int64(0)), v.EmitBinOp(ssa.OpSub, receiver, v.EmitConstInst(int64(1))), true)
		} else {
			lb.SetIterator(name, receiver)
		}
		lb.SetBody(func() { evalBlockBody() })
		lb.Finish()
		return true, receiver
	}
	return false, nil
}

func (v *rubyVisitor) evalCommandCall(n *rubyparser.Command_callContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	name := strings.TrimSpace(n.GetMethod().GetText())
	args := v.evalCommandArguments(n.Command_arguments())
	return v.unqualifiedCall(name, args, n.Call_block())
}

func (v *rubyVisitor) evalCommandCallReceiver(n *rubyparser.Command_call_receiverContext) ssa.Value {
	if n == nil {
		return v.EmitConstInstNil()
	}
	name := strings.TrimSpace(n.GetMethod().GetText())
	args := v.evalCommandArguments(n.Command_arguments())
	receiver := v.nilValue(v.eval(n.GetReceiver()))
	if block := n.Call_block(); block != nil {
		if handled, val := v.evalBlockCall(block, receiver, name); handled {
			return val
		}
	}
	res := v.send(receiver, name, args)
	if block := n.Call_block(); block != nil {
		v.evalBlockOnce(block)
	}
	return res
}
