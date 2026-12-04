package pass

import (
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// MarkVoidReturns turns internal functions whose return value is not
// observable into void functions. Explicit scalar/pointer returns are kept;
// only an unused result produced by a load marker is treated as a spilled
// register with no source-level return value.
func MarkVoidReturns(program *ssa.Program) int {
	if program == nil {
		return 0
	}
	usedResults := make(map[string]bool)
	eachCall(program, func(_ *ssa.Function, call *ssa.Call) {
		name := internalCallName(call)
		if name != "" && call.HasUsers() {
			usedResults[name] = true
		}
	})
	voidFunctions := make(map[string]bool)
	program.Funcs.ForEach(func(name string, function *ssa.Function) bool {
		if function == nil || function.IsExtern() || function.GetName() == "" {
			return true
		}
		if _, known := symbol.Lookup(name); known {
			return true
		}
		returns := functionReturns(function)
		if len(returns) == 0 {
			voidFunctions[name] = true
			return true
		}
		weak := true
		for _, ret := range returns {
			values := ret.GetValues()
			if len(values) == 0 {
				continue
			}
			for _, value := range values {
				if !weakReturnValue(value) {
					weak = false
				}
			}
		}
		if weak && !usedResults[name] {
			voidFunctions[name] = true
		}
		return true
	})
	if len(voidFunctions) == 0 {
		return 0
	}
	program.Funcs.ForEach(func(name string, function *ssa.Function) bool {
		if function == nil || function.IsExtern() {
			return true
		}
		if voidFunctions[name] {
			for _, id := range function.Blocks {
				block, ok := function.GetBasicBlockByID(id)
				if !ok || block == nil {
					continue
				}
				for _, instructionID := range block.Insts {
					instruction, ok := function.GetInstructionById(instructionID)
					if !ok || instruction == nil {
						continue
					}
					ret, ok := instruction.(*ssa.Return)
					if ok && ret != nil {
						ret.Results = nil
					}
				}
			}
			if function.Type != nil {
				function.Type.ReturnType = ssa.CreateNullType()
			}
		}
		return true
	})
	eachCall(program, func(_ *ssa.Function, call *ssa.Call) {
		if voidFunctions[internalCallName(call)] {
			call.SetType(ssa.CreateNullType())
		}
	})
	return len(voidFunctions)
}

func functionReturns(function *ssa.Function) []*ssa.Return {
	result := make([]*ssa.Return, 0)
	if function == nil {
		return result
	}
	for _, id := range function.Blocks {
		block, ok := function.GetBasicBlockByID(id)
		if !ok || block == nil {
			continue
		}
		for _, instructionID := range block.Insts {
			instruction, ok := function.GetInstructionById(instructionID)
			if !ok || instruction == nil {
				continue
			}
			if ret, ok := instruction.(*ssa.Return); ok && ret != nil {
				result = append(result, ret)
			}
		}
	}
	return result
}

func weakReturnValue(value ssa.Value) bool {
	if value == nil {
		return true
	}
	for depth := 0; depth < 8; depth++ {
		if cast, ok := ssa.ToTypeCast(value); ok && cast != nil {
			next, ok := cast.GetValueById(cast.Value)
			if !ok || next == nil {
				return true
			}
			value = next
			continue
		}
		break
	}
	// A memory-read value is Undefined in the IR but is not a void return.
	// Only a frame-spill read, which never reached caller-visible memory, is.
	if prog := value.GetProgram(); prog != nil {
		for _, op := range prog.MemFacts().OpsBySite(value.GetId()) {
			if op != nil && op.OpKind == int64(ssadb.MemOpLoad) {
				return ssadb.MemOpFlags(op.Flags)&ssadb.MemOpFlagFrameSpill != 0
			}
		}
	}
	if _, ok := ssa.ToUndefined(value); ok {
		return true
	}
	return false
}
