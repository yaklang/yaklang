package php2ssa

import (
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Resolve literal names forwarded through identity returns. Argument
// IDs strictly decrease, including when call graphs are recursive.
func (y *builder) stringCallable(v ssa.Value) *ssa.Function {
	for {
		call, ok := ssa.ToCall(v)
		if !ok || call.IsEllipsis {
			break
		}
		raw, _ := call.GetValueById(call.Method)
		fn, ok := ssa.ToFunction(raw)
		if !ok || !fn.IsFinished() {
			return nil
		}
		formal, ok := ssa.ToParameter(fn.CommonReturnValue())
		if !ok || formal.GetFunc() != fn || formal.IsFreeValue {
			return nil
		}
		i := formal.FormalParameterIndex
		if i < 0 || i >= len(call.Args) || call.Args[i] <= 0 || call.Args[i] >= call.GetId() {
			return nil
		}
		v, _ = call.GetValueById(call.Args[i])
		if utils.IsNil(v) {
			return nil
		}
	}
	ci, ok := ssa.ToConstInst(v)
	if !ok || !ci.IsNormalConst() || ci.Const == nil {
		return nil
	}
	name, ok := ci.GetRawValue().(string)
	if !ok {
		return nil
	}
	if fn := y.lookupNamedFunction(name, true); fn != nil {
		return fn
	}
	key := foldPHPName(strings.TrimPrefix(name, "\\"))
	if _, builtin := phpBuildIn[key]; builtin {
		fn, _ := ssa.ToFunction(y.TryBuildExternValue(key))
		return fn
	}
	return nil
}

func (y *builder) bindStringCallbacks(c *ssa.Call, fn *ssa.Function, args []ssa.Value) {
	if c == nil || fn == nil || !fn.IsFinished() {
		return
	}
	for i, arg := range args {
		if i >= len(fn.Params) {
			break
		}
		if utils.IsNil(arg) || (arg.GetOpcode() != ssa.SSAOpcodeConstInst && arg.GetOpcode() != ssa.SSAOpcodeCall) {
			continue
		}
		param, ok := fn.GetValueById(fn.Params[i])
		if !ok {
			continue
		}
		for _, user := range param.GetUsers() {
			if call, ok := ssa.ToCall(user); ok && (call.Method == param.GetId() || slices.Contains(call.Args, param.GetId())) {
				if target := y.stringCallable(arg); target != nil {
					c.BindInput(ssa.CallableArgumentBinding(i), target)
				}
				break
			}
		}
	}
}
