// Package ssapass applies typed C function definitions and value type
// refinements to a YakSSA program after LowIR conversion.
package pass

import (
	"context"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// ApplyFunctionDefine sets the return type and known argument types of calls
// whose target matches a C definition or well-known runtime noreturn/void
// symbol. It returns the number of matched calls.
func ApplyFunctionDefine(program *ssa.Program) int {
	matched := 0
	eachCall(program, func(_ *ssa.Function, call *ssa.Call) {
		definition, ok := definitionForCall(call)
		if !ok {
			if isKnownVoidRuntimeSymbol(internalCallName(call)) {
				call.SetType(ssa.CreateNullType())
				matched++
			}
			return
		}
		matched++
		call.SetType(ssaType(definition.Return))
		if !definition.Variadic && len(call.Args) > len(definition.Params) {
			call.Args = call.Args[:len(definition.Params)]
		}
		for index, argID := range call.Args {
			if index >= len(definition.Params) {
				break
			}
			param := definition.Params[index]
			if param.Type.IsVoid() {
				continue
			}
			value, ok := call.GetValueById(argID)
			if !ok || value == nil || preserveIntegerCast(value) {
				continue
			}
			if _, isConst := ssa.ToConstInst(value); isConst {
				continue
			}
			// A string prototype describes this use. Keep a shared address
			// pointer-typed when it also feeds a register merge, so the
			// string type and parameter name don't leak into sibling paths.
			if param.Type.IsString() && sharedInputAddress(value) {
				setPointer(value)
				continue
			}
			value.SetType(ssaType(param.Type))
			if parameter, ok := ssa.ToParameter(value); ok && parameter != nil && param.Type.IsString() && param.Name != "" {
				parameter.SetName(param.Name)
			}
		}
	})
	return matched
}

func sharedInputAddress(value ssa.Value) bool {
	switch value.(type) {
	case *ssa.Parameter:
	case *ssa.ConstInst:
		if !isPointerType(value.GetType()) {
			return false
		}
	default:
		return false
	}
	for _, user := range value.GetUsers() {
		if _, ok := user.(*ssa.Phi); ok {
			return true
		}
	}
	return false
}

func definitionForCall(call *ssa.Call) (symbol.Definition, bool) {
	if call == nil {
		return symbol.Definition{}, false
	}
	value, ok := call.GetValueById(call.Method)
	if !ok || value == nil {
		return symbol.Definition{}, false
	}
	function, ok := ssa.ToFunction(value)
	if !ok || function == nil {
		return symbol.Definition{}, false
	}
	return symbol.Lookup(function.GetName())
}

// isKnownVoidRuntimeSymbol reports whether symbol names a runtime panic, exit,
// stack-split, or write-barrier helper whose return value should not bind to an
// unused register temporary.
func isKnownVoidRuntimeSymbol(name string) bool {
	s := strings.TrimSpace(name)
	if s == "" {
		return false
	}
	s = strings.TrimSuffix(s, "@plt")
	s = strings.TrimSuffix(s, ".abi0")
	s = strings.TrimSuffix(s, ".abiinternal")
	switch s {
	case "os.Exit", "syscall.Exit",
		"runtime.gopanic", "runtime.throw", "runtime.fatalthrow",
		"runtime.morestack", "runtime.morestack_noctxt", "runtime.morestackc",
		"runtime.gcWriteBarrier", "runtime.badmorestackg0", "runtime.badmorestackgsignal",
		"exit", "_exit", "_Exit", "quick_exit", "abort", "_abort",
		"__assert_fail", "__assert_rtn", "__stack_chk_fail",
		"__chk_fail", "__fortify_fail", "__cxa_throw", "__cxa_rethrow",
		"_Unwind_Resume", "rust_begin_unwind", "std::process::exit":
		return true
	}
	return strings.HasPrefix(s, "runtime.panic") ||
		strings.HasPrefix(s, "runtime.fatal") ||
		strings.HasPrefix(s, "runtime.morestack_") ||
		strings.HasPrefix(s, "runtime.gcWriteBarrier") ||
		strings.HasPrefix(s, "core::panicking::panic") ||
		strings.HasPrefix(s, "std::rt::begin_panic")
}

func ssaType(typ symbol.Type) ssa.Type {
	switch typ.Kind {
	case symbol.Void:
		return ssa.CreateNullType()
	case symbol.String:
		return ssa.CreateStringType()
	case symbol.Pointer, symbol.Struct:
		return ssa.NewBasicType(ssa.NumberTypeKind, "ptr64")
	case symbol.Int:
		if typ.Bits == 64 {
			return ssa.NewBasicType(ssa.NumberTypeKind, "int64")
		}
		return ssa.NewBasicType(ssa.NumberTypeKind, "int32")
	case symbol.UInt:
		if typ.Bits == 64 {
			return ssa.NewBasicType(ssa.NumberTypeKind, "uint64")
		}
		return ssa.NewBasicType(ssa.NumberTypeKind, "uint32")
	case symbol.Size:
		return ssa.NewBasicType(ssa.NumberTypeKind, "size_t")
	case symbol.Float:
		if typ.Bits == 32 {
			return ssa.NewBasicType(ssa.NumberTypeKind, "f32")
		}
		return ssa.NewBasicType(ssa.NumberTypeKind, "f64")
	default:
		return ssa.CreateAnyType()
	}
}

func eachCall(program *ssa.Program, visit func(*ssa.Function, *ssa.Call)) {
	if program == nil {
		return
	}
	program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if function == nil || function.IsExtern() {
			return true
		}
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			instructionIDs := make([]int64, 0, len(block.Insts)+len(block.Phis))
			instructionIDs = append(instructionIDs, block.Insts...)
			instructionIDs = append(instructionIDs, block.Phis...)
			for _, instructionID := range instructionIDs {
				instruction, ok := function.GetInstructionById(instructionID)
				if !ok || instruction == nil {
					continue
				}
				if call, ok := ssa.ToCall(instruction); ok && call != nil {
					visit(function, call)
				}
			}
		}
		return true
	})
}

// ApplyDefault runs the standard SSA preparation sequence.
func ApplyDefault(program *ssa.Program, stringAt func(uint64) (string, bool)) {
	_ = ApplySelectedWith(program, stringAt, DefaultNames()...)
}

// ApplyDefaultContext runs the standard SSA preparation pipeline and stops
// between passes when ctx is canceled.
func ApplyDefaultContext(ctx context.Context, program *ssa.Program, stringAt func(uint64) (string, bool)) error {
	return ApplySelectedWithContext(ctx, program, stringAt, DefaultNames()...)
}

// DefaultNames returns the standard SSA preparation pipeline.
func DefaultNames() []string {
	return []string{
		"apply-function-define",
		"infer-types",
		"trim-internal-calls",
		"mark-void-returns",
		"refine-return-types",
		"simplify-partial-writes",
		"redefine-type-value",
	}
}
