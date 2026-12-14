package pass

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type inferFuncCache struct {
	name    string
	vals    []ssa.Value
	valByID map[int64]ssa.Value
	rets    []*ssa.Return
	active  bool
}

func collectInferFunc(function *ssa.Function) inferFuncCache {
	valByID := make(map[int64]ssa.Value, len(function.Blocks)*4+len(function.Params))
	cf := inferFuncCache{name: function.GetName(), valByID: valByID, active: true}
	for _, id := range function.Params {
		if v, ok := function.GetValueById(id); ok && v != nil {
			valByID[id] = v
		}
	}
	for _, blockID := range function.Blocks {
		block, ok := function.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, id := range block.Phis {
			if instruction, ok := function.GetInstructionById(id); ok && instruction != nil {
				if value, ok := ssa.ToValue(instruction); ok && value != nil {
					cf.vals = append(cf.vals, value)
					valByID[id] = value
				}
			}
		}
		for _, id := range block.Insts {
			if instruction, ok := function.GetInstructionById(id); ok && instruction != nil {
				if ret, ok := instruction.(*ssa.Return); ok && ret != nil {
					cf.rets = append(cf.rets, ret)
				}
				if value, ok := ssa.ToValue(instruction); ok && value != nil {
					cf.vals = append(cf.vals, value)
					valByID[id] = value
				}
			}
		}
	}
	return cf
}

func lookupInferValue(valByID map[int64]ssa.Value, inst ssa.Instruction, id int64) ssa.Value {
	if id <= 0 {
		return nil
	}
	if valByID != nil {
		if v, ok := valByID[id]; ok {
			return v
		}
	}
	if v, ok := inst.GetValueById(id); ok && v != nil {
		if valByID != nil {
			valByID[id] = v
		}
		return v
	}
	return nil
}

func cachedReturnsPointer(rets []*ssa.Return, valByID map[int64]ssa.Value) bool {
	for _, ret := range rets {
		for _, id := range ret.Results {
			if item := lookupInferValue(valByID, ret, id); item != nil && isPointerType(item.GetType()) {
				return true
			}
		}
	}
	return false
}

func markCachedReturnNulls(rets []*ssa.Return, valByID map[int64]ssa.Value) bool {
	changed := false
	for _, ret := range rets {
		for _, id := range ret.Results {
			if item := lookupInferValue(valByID, ret, id); item != nil && setPointer(item) {
				changed = true
			}
		}
	}
	return changed
}

func runInferRounds(funcs []inferFuncCache, localPtrs map[string]bool, sharedReturnsPtr func(string) bool) int {
	if len(funcs) == 0 {
		return 0
	}
	changed := 0
	for round := 0; round < 12; round++ {
		roundChanged := false
		ptrSetGrew := false
		for i := range funcs {
			cf := &funcs[i]
			if !cf.active {
				continue
			}
			fnChanged := false
			isPtr := localPtrs[cf.name] || (sharedReturnsPtr != nil && sharedReturnsPtr(cf.name))
			if !isPtr && cachedReturnsPointer(cf.rets, cf.valByID) {
				localPtrs[cf.name] = true
				isPtr = true
				ptrSetGrew = true
				fnChanged = true
			}
			if isPtr && markCachedReturnNulls(cf.rets, cf.valByID) {
				fnChanged = true
			}
			for _, value := range cf.vals {
				if inferValueCached(value, cf.valByID, localPtrs, sharedReturnsPtr) {
					fnChanged = true
					changed++
				}
			}
			cf.active = fnChanged
			if fnChanged {
				roundChanged = true
			}
		}
		if !roundChanged {
			break
		}
		if ptrSetGrew {
			for i := range funcs {
				funcs[i].active = true
			}
		}
	}
	return changed
}

// InferTypes propagates pointer types from known C signatures and from
// pointer arithmetic, phi nodes, and calls to functions whose return type is
// already known. It intentionally does not guess struct layouts.
func InferTypes(program *ssa.Program) int {
	if program == nil {
		return 0
	}
	var funcs []inferFuncCache
	program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if function != nil && !function.IsExtern() {
			funcs = append(funcs, collectInferFunc(function))
		}
		return true
	})
	returnPointer := make(map[string]bool, len(funcs))
	return runInferRounds(funcs, returnPointer, nil)
}

func inferValueWith(value ssa.Value, localPtrs map[string]bool, sharedReturnsPtr func(string) bool) bool {
	return inferValueCached(value, nil, localPtrs, sharedReturnsPtr)
}

func inferValueCached(value ssa.Value, valByID map[int64]ssa.Value, localPtrs map[string]bool, sharedReturnsPtr func(string) bool) bool {
	changed := false
	switch typed := value.(type) {
	case *ssa.Call:
		if typed == nil {
			return false
		}
		name := ""
		if callee := lookupInferValue(valByID, typed, typed.Method); callee != nil {
			name = callee.GetName()
		}
		definition, known := symbol.Lookup(name)
		if known {
			if definition.Return.IsPointer() && setPointer(typed) {
				changed = true
			}
			limit := len(typed.Args)
			if len(definition.Params) < limit {
				limit = len(definition.Params)
			}
			for index := 0; index < limit; index++ {
				if !definition.Params[index].Type.IsPointer() {
					continue
				}
				if arg := lookupInferValue(valByID, typed, typed.Args[index]); arg != nil && setPointer(arg) {
					changed = true
				}
			}
		} else if name != "" && (localPtrs[name] || (sharedReturnsPtr != nil && sharedReturnsPtr(name))) && setPointer(typed) {
			changed = true
		}
	case *ssa.BinOp:
		if typed == nil {
			return false
		}
		if typed.Op == ssa.OpAdd || typed.Op == ssa.OpSub {
			if !isPointerType(typed.GetType()) {
				vx := lookupInferValue(valByID, typed, typed.X)
				if (vx != nil && isPointerType(vx.GetType())) || func() bool {
					vy := lookupInferValue(valByID, typed, typed.Y)
					return vy != nil && isPointerType(vy.GetType())
				}() {
					if setPointer(typed) {
						changed = true
					}
				}
			}
		} else if typed.Op == ssa.OpEq || typed.Op == ssa.OpNotEq {
			vx := lookupInferValue(valByID, typed, typed.X)
			vy := lookupInferValue(valByID, typed, typed.Y)
			if vx != nil && isPointerType(vx.GetType()) && vy != nil {
				if c, ok := ssa.ToConstInst(vy); ok && c != nil && isZeroConstant(c) && setPointer(c) {
					changed = true
				}
			}
			if vy != nil && isPointerType(vy.GetType()) && vx != nil {
				if c, ok := ssa.ToConstInst(vx); ok && c != nil && isZeroConstant(c) && setPointer(c) {
					changed = true
				}
			}
		}
	case *ssa.UnOp:
		if typed == nil {
			return false
		}
	case *ssa.Phi:
		if typed == nil {
			return false
		}
		pointer := isPointerType(typed.GetType())
		if !pointer {
			for _, edgeID := range typed.Edge {
				if item := lookupInferValue(valByID, typed, edgeID); item != nil && isPointerType(item.GetType()) {
					pointer = true
					break
				}
			}
		}
		if pointer {
			if setPointer(typed) {
				changed = true
			}
			for _, edgeID := range typed.Edge {
				if item := lookupInferValue(valByID, typed, edgeID); item != nil && setPointer(item) {
					changed = true
				}
			}
		}
	case *ssa.TypeCast:
		if typed == nil {
			return false
		}
		if isPointerType(typed.GetType()) {
			if setPointer(typed) {
				changed = true
			}
			if inner := lookupInferValue(valByID, typed, typed.Value); inner != nil && setPointer(inner) {
				changed = true
			}
		}
	}
	return changed
}

// valueByID resolves one operand of an instruction, or nil when it is gone.
func valueByID(instruction ssa.Instruction, id int64) ssa.Value {
	value, ok := instruction.GetValueById(id)
	if !ok {
		return nil
	}
	return value
}

func setPointerByID(instruction ssa.Instruction, id int64) bool {
	value := valueByID(instruction, id)
	if value == nil || isPointerType(value.GetType()) {
		return false
	}
	return setPointer(value)
}

func callName(call *ssa.Call) string {
	if call == nil {
		return ""
	}
	value, ok := call.GetValueById(call.Method)
	if !ok || value == nil {
		return ""
	}
	return value.GetName()
}

func isPointerValueByID(instruction ssa.Instruction, id int64) bool {
	value, ok := instruction.GetValueById(id)
	return ok && value != nil && isPointerType(value.GetType())
}

func setZeroPointerByID(instruction ssa.Instruction, id int64) bool {
	value, ok := instruction.GetValueById(id)
	if !ok || value == nil {
		return false
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok || constant == nil || !isZeroConstant(constant) {
		return false
	}
	return setPointer(constant)
}

func canBePointerType(typ ssa.Type) bool {
	if typ == nil {
		return true
	}
	switch typ.GetTypeKind() {
	case ssa.BooleanTypeKind:
		return false
	case ssa.NumberTypeKind:
		name := typ.String()
		if strings.HasPrefix(name, "f") || name == "v128" {
			return false
		}
		switch name {
		case "i1", "i8", "i16", "int1", "int8", "int16":
			return false
		}
	}
	return true
}

func setPointer(value ssa.Value) bool {
	if value == nil || isPointerType(value.GetType()) || !canBePointerType(value.GetType()) {
		return false
	}
	// Do not overwrite a narrow integer zero/sign extension (e.g. movzx r8d, r8b)
	// with ptr64: that erases the truncation/extension semantics of the cast.
	if cast, ok := ssa.ToTypeCast(value); ok && cast != nil {
		if inner, ok := cast.GetValueById(cast.Value); ok && inner != nil && !canBePointerType(inner.GetType()) {
			return false
		}
	}
	value.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "ptr64"))
	if phi, ok := ssa.ToPhi(value); ok && phi != nil {
		for _, item := range phi.GetValues() {
			setPointer(item)
		}
	}
	return true
}

func isPointerType(typ ssa.Type) bool {
	if typ == nil {
		return false
	}
	name := typ.String()
	return strings.Contains(name, "ptr") || strings.Contains(name, "*")
}

func isZeroConstant(constant *ssa.ConstInst) bool {
	if constant == nil || constant.Const == nil {
		return false
	}
	switch value := constant.GetRawValue().(type) {
	case int:
		return value == 0
	case int64:
		return value == 0
	case uint64:
		return value == 0
	case uint32:
		return value == 0
	default:
		return false
	}
}
