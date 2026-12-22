package compiler

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/yaklang/go-llvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa2llvm/callframe"
	"github.com/yaklang/yaklang/common/yak/ssa2llvm/runtime/abi"
	"github.com/yaklang/yaklang/common/yak/ssa2llvm/runtime/tiers"
	"github.com/yaklang/yaklang/common/yak/yaklang"
)

func (c *Compiler) compileInstruction(inst ssa.Instruction) error {
	id := inst.GetId()

	switch op := inst.(type) {
	case *ssa.BinOp:
		return c.compileBinOp(op, id)
	case *ssa.Jump:
		return c.compileJump(op)
	case *ssa.If:
		return c.compileIf(op)
	case *ssa.Loop:
		return c.compileLoop(op)
	case *ssa.Switch:
		return c.compileSwitch(op)
	case *ssa.Return:
		return c.compileReturn(op)
	case *ssa.ConstInst:
		return c.compileConst(op)
	case *ssa.Call:
		return c.compileCall(op)
	case *ssa.SideEffect:
		return c.compileSideEffectInstruction(op)
	case *ssa.Panic:
		return c.compilePanic(op)
	case *ssa.Assert:
		return c.compileAssert(op)
	case *ssa.Recover:
		return c.compileRecover(op)
	case *ssa.Make:
		return c.compileMake(op)
	case *ssa.ParameterMember:
		return c.compileParameterMember(op)
	case *ssa.Undefined:
		return c.compileUndefined(op)
	case *ssa.TypeCast:
		return c.compileTypeCast(op)
	case *ssa.UnOp:
		return c.compileUnOp(op, id)
	case *ssa.Next:
		return c.compileNext(op)
	default:
		// Ignore unimplemented instructions for now
		return nil
	}
}

func (c *Compiler) finishGetValue(contextInst ssa.Instruction, id int64) (llvm.Value, error) {
	if val, ok := c.getCachedValue(contextInst, id); ok {
		return val, nil
	}
	return llvm.Value{}, fmt.Errorf("getValue: value %d not materialized", id)
}

// getValue resolves an SSA value ID to an LLVM value, performing lazy compilation
// for constants if they haven't been visited yet.
func (c *Compiler) getValue(contextInst ssa.Instruction, id int64) (llvm.Value, error) {
	if id == 0 {
		return llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false), nil
	}
	// A catch variable snapshots the panic at catch entry. recover() clears
	// the live panic word, but must not change that variable's value.
	if c != nil && c.function != nil && c.function.exceptionValueIDs != nil {
		if _, ok := c.function.exceptionValueIDs[id]; ok {
			slot := c.ensureExceptionSlot(id)
			if slot.IsNil() {
				return llvm.Value{}, fmt.Errorf("getValue: no slot for exception %d", id)
			}
			return c.Builder.CreateLoad(c.LLVMCtx.Int64Type(), slot, fmt.Sprintf("yak_exc_%d", id)), nil
		}
	}

	// 1. Find the SSA value. Dynamic member reads are intentionally handled
	// before the cache below because field writes can mutate their backing
	// runtime object after the member value was first materialized.
	var fn *ssa.Function
	if contextInst != nil {
		fn = contextInst.GetFunc()
	} else {
		fn = c.currentFunction()
	}

	if fn == nil {
		return llvm.Value{}, fmt.Errorf("getValue: cannot determine function (contextInst is nil and current function is nil)")
	}

	valObj, ok := fn.GetValueById(id)
	if !ok {
		return llvm.Value{}, fmt.Errorf("getValue: value %d not found in function", id)
	}
	c.ensureOwnerValueIDs(fn)
	if _, owned := c.function.ownerValueIDs[id]; !owned {
		// Cross-function reference (front-end artifact): never compile a value
		// owned by another function from this function's context. The front end
		// can misplace loop-body values (e.g. "#<next>.field") into the entry
		// function while the referenced Next belongs to the callee; allow those
		// only when their object/key chain points back into the current
		// function so the callee can compile them correctly.
		// Extern value placeholders (e.g. VULINBOX injected from the compile
		// environment) belong to no function, so keep them flowing into the
		// extern-value lowering below instead of folding to zero here.
		isExternUndef := false
		if undef, ok := valObj.(*ssa.Undefined); ok && undef != nil && undef.IsExtern() {
			isExternUndef = true
		}
		_, isExternLib := ssa.ToExternLib(valObj)
		if !isExternUndef && !isExternLib && !c.valueHasLocalDependency(fn, valObj) {
			// #5720 may leave a member phi in a callee pointing at the caller's
			// object value (the shared map/global) instead of the callee's
			// free-value parameter. The same object is bound into this frame
			// under the same variable name, so resolve it through the local
			// parameter before falling back to the cross-function side effect.
			if alias := c.resolveForeignAliasInFunction(fn, valObj); alias != nil && alias.GetId() != id {
				return c.getValue(contextInst, alias.GetId())
			}
			// A value owned by a closure the caller reads after the call (the
			// `m.n++` result) is not a word in this function. The side effect the
			// front end attached to the call carries it.
			if recovered := c.sideEffectForForeignValue(contextInst, fn, id); !recovered.IsNil() {
				return recovered, nil
			}
			return llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false), nil
		}
	}
	// A variable captured by a closure lives in one heap cell. A later read,
	// including a side effect the front end attached to an async go, loads
	// that cell. A loop that does not assign the variable still builds a phi
	// of the pre-loop word; that phi is not the cell, so the read loads the
	// cell too. Shared loop variables have no remembered cell and keep the
	// phi slot.
	// A weak-update Phi emitted in the same block as its side effect has no
	// CFG predecessors to store edge values. Resolve it through the latest
	// side-effect edge at each use site.
	if phi, ok := valObj.(*ssa.Phi); ok && phi != nil && c.function != nil && c.function.weakPhiAliases != nil {
		if alias, ok := c.function.weakPhiAliases[phi.GetId()]; ok && alias > 0 && alias != id {
			return c.getValue(contextInst, alias)
		}
	}
	if phi, isPhi := valObj.(*ssa.Phi); isPhi {
		if ptr := c.capturedCellForPhi(phi); !ptr.IsNil() {
			return c.Builder.CreateLoad(c.LLVMCtx.Int64Type(), ptr, fmt.Sprintf("yak_cell_%d", id)), nil
		}
	} else if ptr := c.capturedCellPointer(valObj); !ptr.IsNil() {
		return c.Builder.CreateLoad(c.LLVMCtx.Int64Type(), ptr, fmt.Sprintf("yak_cell_%d", id)), nil
	}
	if se, ok := valObj.(*ssa.SideEffect); ok {
		err := c.withLazyCompileInsertPoint(contextInst, se, func() error {
			return c.compileSideEffectValue(se)
		})
		if err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		// A by-ref side effect does not snapshot the word. The closure slot
		// is resolved at this use, so a callback that ran after the call
		// (and before this read) is visible.
		if c.function != nil && c.function.redirectedSlots != nil {
			if src, ok := c.function.redirectedSlots[id]; ok {
				if ptr, ok := c.redirectedSlotPtr(id, src); ok && !ptr.IsNil() {
					return c.Builder.CreateLoad(c.LLVMCtx.Int64Type(), ptr, fmt.Sprintf("yak_redir_load_%d", id)), nil
				}
			}
		}
		return llvm.Value{}, fmt.Errorf("getValue: compileSideEffect succeeded but value %d not cached", id)
	}
	if inst, ok := valObj.(ssa.Instruction); ok && inst.IsLazy() {
		if self := inst.Self(); self != nil {
			if materialized, ok := self.(ssa.Value); ok && materialized != nil {
				valObj = materialized
			}
		}
	}

	if memberVal, ok := valObj.(ssa.Value); ok && c.shouldReadMemberValueDynamically(memberVal, id) {
		if err := c.compileDynamicMemberValue(contextInst, memberVal); err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return llvm.Value{}, fmt.Errorf("getValue: compileMemberCall succeeded but value %d not cached", id)
	}

	// A parameter member keyed by a value defined later (a loop index) must be
	// re-read at every use, not once into its slot: the entry read would index
	// with a word the loop has not written yet. This check sits before the
	// cache on purpose; a stored slot would otherwise answer every later use
	// with the first iteration's element.
	if pm, ok := valObj.(*ssa.ParameterMember); ok && sameFunctionAsContext(contextInst, pm) && c.parameterMemberReadIsDynamic(pm) {
		if err := c.compileDynamicParameterMemberRead(contextInst, pm); err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return c.loadSSAValue(id), nil
	}

	// A loop-carried member phi (`a[0] = 9` inside a loop) is not a word the
	// loop computes: the front end merges the assigned member with the pre-loop
	// member, and the edge order of that merge can disagree with the CFG. The
	// container itself is mutated through set_field, so reading the field at the
	// use site yields the value of the last iteration instead of an edge token.
	if phi, ok := valObj.(*ssa.Phi); ok && sameFunctionAsContext(contextInst, phi) && c.memberPhiReadsContainer(phi) {
		if err := c.compileDynamicMemberValue(contextInst, phi); err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return c.loadSSAValue(id), nil
	}

	// A member-read phi (`a[2]` after a loop) has no owner pair of its own:
	// the front end merges the member read of each object edge instead, so its
	// edges are placeholders such as `#5[2]` and `#24[2]`. At the use site the
	// loop-carried object holds the last write, so index that container instead
	// of merging the placeholders.
	if phi, ok := valObj.(*ssa.Phi); ok && sameFunctionAsContext(contextInst, phi) {
		if obj, key, ok := c.memberReadPhiContainer(phi); ok {
			if err := c.compileMemberReadPhi(contextInst, phi, obj, key); err != nil {
				return llvm.Value{}, err
			}
			if val, ok := c.getCachedValue(contextInst, id); ok {
				return val, nil
			}
			return c.loadSSAValue(id), nil
		}
	}

	// A member read the front end folded to the literal written before a
	// closure ran must observe the closure's update, which lives in the side
	// effect the front end attached to the call (or, when the closure was
	// handed to a Go function, in the closure's own cell).
	if folded := c.closureMemberReadValue(contextInst, valObj, id); !folded.IsNil() {
		return folded, nil
	}

	// 2. Check cache for non-dynamic values.
	if val, ok := c.getCachedValue(contextInst, id); ok {
		return val, nil
	}

	// ExternLib values are compile-time module handles. Materialize an
	// immutable runtime export map so an imported module can be aliased and
	// called through a variable (for example `tools = pcapdb`).
	if extern, ok := ssa.ToExternLib(valObj); ok && extern != nil {
		moduleName := extern.LibraryName
		if moduleName == "" {
			moduleName = extern.GetName()
		}
		if moduleName == "" {
			val := llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false)
			c.cacheValue(id, val)
			return c.finishGetValue(contextInst, id)
		}
		c.recordYaklibDependency(moduleName, "")
		fn, fnType := c.getOrInsertRuntimeGetModule()
		namePtr := c.Builder.CreateGlobalStringPtr(moduleName, fmt.Sprintf("yak_module_name_%d", id))
		val := c.Builder.CreateCall(fnType, fn, []llvm.Value{namePtr}, "yak_module")
		c.cacheValue(id, val)
		return c.finishGetValue(contextInst, id)
	}

	// 3. Lazy compile if ConstInst
	if constInst, ok := valObj.(*ssa.ConstInst); ok {
		if err := c.compileConst(constInst); err != nil {
			return llvm.Value{}, err
		}
		// Should be in cache now
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return llvm.Value{}, fmt.Errorf("getValue: compileConst succeded but value %d not cached", id)
	}

	// 3. Lazy compile if Phi (slot-backed; incoming stores emitted in resolvePhi)
	if phi, ok := valObj.(*ssa.Phi); ok && phi != nil {
		if err := c.ensurePhiNode(phi); err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return c.loadSSAValue(id), nil
	}

	// 4. Lazy compile if Parameter (function argument / closure binding)
	if param, ok := ssa.ToParameter(valObj); ok && param != nil {
		if param.GetFunc() != nil && c.currentFunction() != nil && param.GetFunc() != c.currentFunction() {
			// A parameter owned by another function has no word here. Cache the
			// zero so callers that probe the slot (finishGetValue) still resolve
			// a value instead of reporting it as unmaterialized.
			val := llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false)
			c.cacheValue(id, val)
			return val, nil
		}
		var loadedOK bool
		err := c.withEntryInsertPoint(fn, func() error {
			val, ok := c.loadBoundParameterValue(fn, param)
			if ok {
				loadedOK = true
				c.cacheValue(id, val)
			}
			return nil
		})
		if err != nil {
			return llvm.Value{}, err
		}
		if loadedOK {
			return c.finishGetValue(contextInst, id)
		}
		if def := param.GetDefault(); def != nil {
			if ssaFn, ok := ssa.ToFunction(def); ok && ssaFn != nil {
				llvmFn, _ := c.getOrDeclareLLVMFunction(ssaFn)
				val := c.Builder.CreatePtrToInt(llvmFn, c.LLVMCtx.Int64Type(), "yak_fn_i64")
				c.cacheValue(id, val)
				return c.finishGetValue(contextInst, id)
			}
			if defConst, ok := ssa.ToConstInst(def); ok {
				if err := c.compileConst(defConst); err == nil {
					if val, ok := c.Values[id]; ok {
						return val, nil
					}
				}
			}
		}
		val := llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false)
		c.cacheValue(id, val)
		return c.finishGetValue(contextInst, id)
	}

	// 5. Treat unresolved globals / placeholders as nil i64 for compile-through.
	// Extern member values (e.g. ssa.ModeAll) are Undefined placeholders; lower them via
	// MemberCall / yaklib export instead of folding to zero here.
	if undef, ok := valObj.(*ssa.Undefined); ok && undef != nil {
		isMember := false
		if mc, ok := valObj.(ssa.MemberCall); ok && mc.IsMember() {
			isMember = true
		}
		if undef.IsExtern() {
			if !isMember && isKnownYaklibModule(undef.GetName()) {
				fn, fnType := c.getOrInsertRuntimeGetModule()
				namePtr := c.Builder.CreateGlobalStringPtr(undef.GetName(), fmt.Sprintf("yak_module_name_%d", id))
				val := c.Builder.CreateCall(fnType, fn, []llvm.Value{namePtr}, "yak_module")
				c.recordYaklibDependency(undef.GetName(), "module")
				c.cacheValue(id, val)
				return val, nil
			}
			if isMember {
				// fall through to MemberCall lowering
			} else if pkg, key, ok := splitExternValueName(undef.GetName()); ok {
				if err := c.compileYaklibExportMember(contextInst, undef, pkg, key); err == nil {
					if val, ok := c.getCachedValue(contextInst, id); ok {
						return val, nil
					}
				}
			} else if val, ok := c.compileExternInstanceValue(contextInst, undef, id); ok {
				return val, nil
			} else {
				switch undef.Kind {
				case ssa.UndefinedValueValid, ssa.UndefinedValueInValid, ssa.UndefinedMemberInValid:
					val := llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false)
					c.cacheValue(id, val)
					return val, nil
				}
			}
		} else if !isMember {
			switch undef.Kind {
			case ssa.UndefinedValueValid, ssa.UndefinedValueInValid, ssa.UndefinedMemberInValid:
				val := llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false)
				c.cacheValue(id, val)
				return val, nil
			}
		}
	}

	// 6. Lazy compile if ParameterMember (Value, not Instruction)
	if pm, ok := valObj.(*ssa.ParameterMember); ok {
		err := c.withLazyCompileInsertPoint(contextInst, pm, func() error {
			return c.compileParameterMember(pm)
		})
		if err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return llvm.Value{}, fmt.Errorf("getValue: compileParameterMember succeeded but value %d not cached", id)
	}

	// 7. Lazy compile if TypeCast
	if tc, ok := valObj.(*ssa.TypeCast); ok {
		if err := c.compileTypeCast(tc); err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return llvm.Value{}, fmt.Errorf("getValue: compileTypeCast succeeded but value %d not cached", id)
	}

	// 9. Lazy compile if Make
	if mk, ok := valObj.(*ssa.Make); ok {
		err := c.withLazyCompileInsertPoint(contextInst, mk, func() error {
			return c.compileMake(mk)
		})
		if err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return llvm.Value{}, fmt.Errorf("getValue: compileMake succeeded but value %d not cached", id)
	}

	// 10. Lazy compile if BinOp
	if binOp, ok := valObj.(*ssa.BinOp); ok {
		err := c.withLazyCompileInsertPoint(contextInst, binOp, func() error {
			return c.compileBinOp(binOp, id)
		})
		if err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return llvm.Value{}, fmt.Errorf("getValue: compileBinOp succeeded but value %d not cached", id)
	}

	// 11. Lazy compile if Call
	if callInst, ok := valObj.(*ssa.Call); ok {
		err := c.withLazyCompileInsertPoint(contextInst, callInst, func() error {
			return c.compileCall(callInst)
		})
		if err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return llvm.Value{}, fmt.Errorf("getValue: compileCall succeeded but value %d not cached", id)
	}

	// 12. Lazy compile if UnOp
	if unOp, ok := valObj.(*ssa.UnOp); ok {
		err := c.withLazyCompileInsertPoint(contextInst, unOp, func() error {
			return c.compileUnOp(unOp, id)
		})
		if err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return llvm.Value{}, fmt.Errorf("getValue: compileUnOp succeeded but value %d not cached", id)
	}

	// 13. Lazy compile if Recover
	if rec, ok := valObj.(*ssa.Recover); ok {
		err := c.withLazyCompileInsertPoint(contextInst, rec, func() error {
			return c.compileRecover(rec)
		})
		if err != nil {
			return llvm.Value{}, err
		}
		if val, ok := c.getCachedValue(contextInst, id); ok {
			return val, nil
		}
		return llvm.Value{}, fmt.Errorf("getValue: compileRecover succeeded but value %d not cached", id)
	}

	// 14. Lazy compile if Next
	if next, ok := valObj.(*ssa.Next); ok {
		if next.GetFunc() != nil && c.currentFunction() != nil && next.GetFunc() != c.currentFunction() {
			return llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false), nil
		}
		if !c.isSSAValueStored(id) {
			err := c.withLazyCompileInsertPoint(contextInst, next, func() error {
				return c.compileNext(next)
			})
			if err != nil {
				return llvm.Value{}, err
			}
			if val, ok := c.getCachedValue(contextInst, id); ok {
				return val, nil
			}
			return llvm.Value{}, fmt.Errorf("getValue: compileNext succeeded but value %d not cached", id)
		}
		return c.loadSSAValue(id), nil
	}

	// 15. Generic MemberCall
	if mc, ok := valObj.(ssa.MemberCall); ok && mc.IsMember() {
		if _, isFn := ssa.ToFunction(valObj); isFn {
			// A function value stored as an object member is a closure/function
			// pointer, not a member read: fall through to case 16 so it is
			// materialized directly instead of being read back through the object.
		} else {
			if err := c.compileMemberCall(contextInst, valObj, mc); err != nil {
				return llvm.Value{}, err
			}
			if val, ok := c.getCachedValue(contextInst, id); ok {
				return val, nil
			}
			return llvm.Value{}, fmt.Errorf("getValue: compileMemberCall succeeded but value %d not cached", id)
		}
	}

	// 16. Function values are materialized as i64 function pointers in the
	// unified InvokeContext representation. A yaklib export used as a value is
	// materialized as a dispatch closure instead of an undefined symbol.
	if ssaFn, ok := ssa.ToFunction(valObj); ok && ssaFn != nil {
		if ssaFn.IsExtern() {
			if pkg, method, ok := splitQualifiedName(ssaFn.GetName()); ok {
				if _, ok := yaklang.LookupExport(pkg, method); ok {
					c.recordYaklibDependency(pkg, method)
					val := c.materializeYaklibExportCallable(valObj, pkg, method)
					c.cacheValue(id, val)
					return val, nil
				}
				// Modules registered only in the AOT runtime table (e.g. poc,
				// http via runtimeRegisterYaklibModule) are still yaklib
				// dependencies for tier selection and per-module DCE.
				c.recordYaklibDependency(pkg, method)
			}
		}
		llvmFn, _ := c.getOrDeclareLLVMFunction(ssaFn)
		val := c.Builder.CreatePtrToInt(llvmFn, c.LLVMCtx.Int64Type(), "yak_fn_i64")
		c.cacheValue(id, val)
		return val, nil
	}

	// 17. Return error if not found and not a constant
	// This usually means we are referencing an instruction that hasn't been compiled yet
	// (back-edge or dependency order issue) or not implemented.
	return llvm.Value{}, fmt.Errorf("getValue: value %d (%T) not found (dependency missing?)", id, valObj)
}

// memberPhiSkipsResolution keeps the use-site container read for member values
// that live in a mutable object with a stable place (loops over a slice or a
// map literal). A member phi whose object is a call result has no container to
// re-read: skipping it left the phi slot uninitialised, and project detection
// read the JSON result's file_count as a pointer. Such phis resolve normally.
func (c *Compiler) memberPhiSkipsResolution(inst *ssa.Phi) bool {
	if inst == nil {
		return false
	}
	if c.memberReadPhiNeedsContainer(inst) {
		return true
	}
	if !c.memberPhiReadsContainer(inst) {
		return false
	}
	// GetObject() is the latest owner pair. When the member value is later
	// stored into another object (`result["file_count"] = params.file_count`),
	// that owner is the destination call result while the phi still reads the
	// original container (`#94.file_count`). Resolve the real container first.
	obj := c.memberPhiContainerObject(inst)
	if obj != nil {
		if _, isCall := obj.(*ssa.Call); isCall {
			return false
		}
	}
	return true
}

// memberPhiContainerObject returns the container a member phi originally
// projects from: the object encoded in its `#<id>.<field>` name, then its first
// owner pair, and only then the latest owner.
func (c *Compiler) memberPhiContainerObject(inst *ssa.Phi) ssa.Value {
	if inst == nil {
		return nil
	}
	if obj := c.memberObjectFromValueName(inst); obj != nil {
		return obj
	}
	if obj, _ := c.firstOwnerObjectKey(inst); obj != nil {
		return obj
	}
	return inst.GetObject()
}

// sameFunctionAsContext keeps the use-site member re-reads inside the function
// that owns the value. A closure can reference a phi or captured parameter of
// its parent function; re-reading that container in the closure context uses
// the wrong frame and produced garbage values (project detection read a
// pointer as file_count).
func sameFunctionAsContext(contextInst ssa.Instruction, val ssa.Value) bool {
	if contextInst == nil || val == nil {
		return true
	}
	ctxFn := contextInst.GetFunc()
	valFn := val.GetFunc()
	if ctxFn == nil || valFn == nil {
		return true
	}
	return ctxFn.GetId() == valFn.GetId()
}

// memberPhiReadsContainer reports a phi that merges a member value
// (`a[0] = 9` inside a loop, `a = append(a, x)`). Its word is not a plain
// merge of edge tokens: the container keeps the current value, the front end
// can order the merge edges against the CFG, and post-loop exit phis can even
// name deleted edge values. Reading the field at the use site observes what
// the container actually holds.
func (c *Compiler) memberPhiReadsContainer(val ssa.Value) bool {
	phi, ok := val.(*ssa.Phi)
	if !ok || phi == nil || !phi.IsMember() || phi.GetObject() == nil || phi.GetKey() == nil {
		return false
	}
	if phi.GetFunc() == nil || phi.GetBlock() == nil {
		return false
	}
	// setMemberCallRelationship(edge, key, member) with member == key leaves the
	// value paired with itself. That is not a field read of a container: taking
	// the value as its own key would recurse forever. Resolve it as a plain phi.
	if _, key := c.firstOwnerObjectKey(phi); key != nil && key.GetId() == phi.GetId() {
		return false
	}
	return true
}

// memberReadPhiContainer resolves a phi the front end built by merging the
// member reads of an object's edges (`a[2]` read after a loop). Such a phi has
// no owner pair; its name is the member path `#<objectID>[<key>]`, and the
// container is the object itself, whose word at the use site is the last write.
func (c *Compiler) memberReadPhiContainer(phi *ssa.Phi) (ssa.Value, ssa.Value, bool) {
	if phi == nil || phi.IsMember() || phi.GetFunc() == nil || phi.GetBlock() == nil {
		return nil, nil, false
	}
	name := phi.GetName()
	if len(name) < 4 || name[0] != '#' {
		return nil, nil, false
	}
	open := strings.IndexByte(name, '[')
	if open <= 1 {
		return nil, nil, false
	}
	id, err := strconv.ParseInt(name[1:open], 10, 64)
	if err != nil || id <= 0 {
		return nil, nil, false
	}
	obj, ok := phi.GetFunc().GetValueById(id)
	if !ok || obj == nil {
		return nil, nil, false
	}
	var key ssa.Value
	for _, edgeID := range phi.Edge {
		edge, ok := phi.GetFunc().GetValueById(edgeID)
		if !ok || edge == nil {
			continue
		}
		edgeVal, ok := edge.(ssa.Value)
		if !ok || edgeVal.GetKey() == nil {
			continue
		}
		key = edgeVal.GetKey()
		break
	}
	if key == nil {
		return nil, nil, false
	}
	return obj, key, true
}

// memberReadPhiNeedsContainer reports whether getValue must re-read a
// member-read phi through its container instead of loading the phi slot.
func (c *Compiler) memberReadPhiNeedsContainer(val ssa.Value) bool {
	phi, ok := val.(*ssa.Phi)
	if !ok || phi == nil {
		return false
	}
	_, _, ok = c.memberReadPhiContainer(phi)
	return ok
}

func (c *Compiler) compileMemberReadPhi(contextInst ssa.Instruction, phi *ssa.Phi, obj, key ssa.Value) error {
	if phi == nil || obj == nil || key == nil {
		return nil
	}
	fn := phi.GetFunc()
	if !c.memberValueAvailableAt(fn, contextInst, obj) || !c.memberValueAvailableAt(fn, contextInst, key) {
		c.storeSSAValue(phi.GetId(), llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false))
		return nil
	}
	objVal, err := c.getValue(contextInst, obj.GetId())
	if err != nil {
		return fmt.Errorf("member-read phi %s: object %d: %w", phi.GetName(), obj.GetId(), err)
	}
	read := c.emitRuntimeGetFieldByKey(objVal, key, contextInst, phi.GetId())
	c.storeSSAValue(phi.GetId(), read)
	return nil
}

func (c *Compiler) compileBinOp(inst *ssa.BinOp, resultID int64) error {
	if _, ok := c.getCachedValue(inst, resultID); ok {
		return nil
	}
	lhs, err := c.getValue(inst, inst.X)
	if err != nil {
		return err
	}
	rhs, err := c.getValue(inst, inst.Y)
	if err != nil {
		return err
	}

	var val llvm.Value
	name := fmt.Sprintf("val_%d", resultID)

	// Float operands (float constants carry their bit pattern in the i64
	// word) must not go through integer arithmetic: 1.0 * 2 would multiply
	// the bit pattern. Route add/sub/mul/div through the runtime when either
	// operand is a float constant.
	floatOp := c.binOpIsFloat(inst)

	switch inst.Op {
	case ssa.OpAdd:
		if c.binOpAddIsString(inst) {
			val = c.emitRuntimeConcat(lhs, rhs, name)
		} else if floatOp {
			val = c.emitRuntimeFloatBinop(inst, 0, lhs, rhs, name)
		} else {
			val = c.Builder.CreateAdd(lhs, rhs, name)
		}
	case ssa.OpSub:
		if floatOp {
			val = c.emitRuntimeFloatBinop(inst, 1, lhs, rhs, name)
		} else {
			val = c.Builder.CreateSub(lhs, rhs, name)
		}
	case ssa.OpMul:
		if floatOp {
			val = c.emitRuntimeFloatBinop(inst, 2, lhs, rhs, name)
		} else {
			val = c.Builder.CreateMul(lhs, rhs, name)
		}
	case ssa.OpDiv:
		if floatOp {
			val = c.emitRuntimeFloatBinop(inst, 3, lhs, rhs, name)
		} else {
			checked, err := c.emitCheckedIntDiv(inst, lhs, rhs, name, false)
			if err != nil {
				return err
			}
			val = checked
		}
	case ssa.OpMod:
		// `"fmt" % args` is sprintf, not integer remainder. A string left
		// operand (or a []byte) takes that path; numbers stay on checked mod.
		if c.binOpLeftIsString(inst) {
			val = c.emitRuntimeSprintf(lhs, rhs, name)
			break
		}
		checked, err := c.emitCheckedIntDiv(inst, lhs, rhs, name, true)
		if err != nil {
			return err
		}
		val = checked
	case ssa.OpGt, ssa.OpLt, ssa.OpGtEq, ssa.OpLtEq:
		// Ordered compares go through the runtime so a float bit pattern
		// (0.2, or Duration.Seconds()) is not ordered as a signed integer.
		// Opcodes match yak_runtime_float_binop: 4 >, 5 <, 6 >=, 7 <=.
		opID := int64(4)
		switch inst.Op {
		case ssa.OpLt:
			opID = 5
		case ssa.OpGtEq:
			opID = 6
		case ssa.OpLtEq:
			opID = 7
		}
		val = c.emitRuntimeFloatBinop(inst, opID, lhs, rhs, name)
	case ssa.OpEq:
		spec, err := c.newRuntimeEqDispatchSpec(inst, false)
		if err != nil {
			return err
		}
		return c.lowerResolvedContextCall(spec)
	case ssa.OpNotEq:
		spec, err := c.newRuntimeEqDispatchSpec(inst, true)
		if err != nil {
			return err
		}
		return c.lowerResolvedContextCall(spec)
	case ssa.OpIn:
		spec, err := c.newRuntimeInDispatchSpec(inst)
		if err != nil {
			return err
		}
		return c.lowerResolvedContextCall(spec)
	case ssa.OpShl:
		val = c.Builder.CreateShl(lhs, rhs, name)
	case ssa.OpShr:
		val = c.Builder.CreateAShr(lhs, rhs, name)
	case ssa.OpAnd:
		val = c.Builder.CreateAnd(lhs, rhs, name)
	case ssa.OpLogicAnd:
		val = c.Builder.CreateAnd(lhs, rhs, name)
	case ssa.OpOr:
		val = c.Builder.CreateOr(lhs, rhs, name)
	case ssa.OpLogicOr:
		val = c.Builder.CreateOr(lhs, rhs, name)
	case ssa.OpXor:
		val = c.Builder.CreateXor(lhs, rhs, name)
	default:
		return fmt.Errorf("unknown BinOp opcode: %v", inst.Op)
	}

	c.cacheValue(resultID, val)
	if err := c.maybeEmitMemberSet(inst, inst, resultID); err != nil {
		return err
	}
	return nil
}

func isKnownYaklibModule(name string) bool {
	for _, tier := range tiers.All {
		for _, module := range tier.Modules {
			if module == name {
				return true
			}
		}
	}
	return false
}

func (c *Compiler) compileConst(inst *ssa.ConstInst) error {
	id := inst.GetId()
	if _, ok := c.getCachedValue(inst, id); ok {
		return c.finishConstValue(inst, id)
	}

	// Handle different constant types
	// For now, assume int64 unless we can detect otherwise
	if inst.GetRawValue() == nil {
		llvmVal := llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false)
		c.cacheValue(id, llvmVal)
		return c.finishConstValue(inst, id)
	}
	if inst.IsNumber() {
		// Use Int64 for simplicity as per Phase 1
		val := inst.Number()
		llvmVal := llvm.ConstInt(c.LLVMCtx.Int64Type(), uint64(val), true) // Signed
		c.cacheValue(id, llvmVal)
		return c.finishConstValue(inst, id)
	} else if inst.IsFloat() {
		bits := math.Float64bits(inst.Float())
		llvmVal := llvm.ConstInt(c.LLVMCtx.Int64Type(), bits, false)
		c.cacheValue(id, llvmVal)
		return c.finishConstValue(inst, id)
	} else if inst.IsBoolean() {
		// Represent bool as i64 0 or 1 for compatibility with mixed ops,
		// or handle strictly.
		// NOTE: BinOps expect i64 operands in our current implementation.
		// If explicit bool type needed, we might need zext/sext.
		// Let's use i64 0/1 for now.
		bVal := inst.Boolean()
		iVal := uint64(0)
		if bVal {
			iVal = 1
		}
		llvmVal := llvm.ConstInt(c.LLVMCtx.Int64Type(), iVal, false)
		c.cacheValue(id, llvmVal)
		return c.finishConstValue(inst, id)
	} else if inst.IsString() || (inst.GetType() != nil && inst.GetType().GetTypeKind() == ssa.BytesTypeKind) {
		// x`...` fuzztag templates expand at runtime into a string slice
		// (like yakvm's FuzzTagExec): the first element is the expanded
		// value. Non-x strings keep the C-string representation.
		if inst.Unary == 'x' {
			// x`...` templates need the fuzz/mutate engine at runtime; record
			// the dependency so tier selection keeps the module and elfsplit
			// does not prune its shared groups (e.g. sharednet).
			c.recordYaklibDependency("fuzz", "fuzztag")
			ptr := c.Builder.CreateGlobalStringPtr(inst.VarString(), fmt.Sprintf("str_%d", id))
			fn, fnType := c.getOrInsertRuntimeFuzztag()
			val := c.Builder.CreateCall(fnType, fn, []llvm.Value{llvm.ConstPtrToInt(ptr, c.LLVMCtx.Int64Type())}, fmt.Sprintf("fuzztag_%d", id))
			c.cacheValue(id, c.coerceToInt64(val))
			return c.finishConstValue(inst, id)
		}
		ptr := c.Builder.CreateGlobalStringPtr(inst.VarString(), fmt.Sprintf("str_%d", id))
		// Represent pointers as i64 (uintptr) in LLVM IR.
		// NOTE: Do not tag here. Tagging is applied selectively at stdlib
		// call sites (e.g. print/println) so non-print stdlib calls can receive
		// raw C-string pointers. Bytes constants use the same C-string
		// representation; the runtime converts them to []byte on demand.
		llvmVal := llvm.ConstPtrToInt(ptr, c.LLVMCtx.Int64Type())
		c.cacheValue(id, llvmVal)
		return c.finishConstValue(inst, id)
	} else if rawBool, ok := inst.GetRawValue().(bool); ok {
		// A boolean whose SSA type is Any (e.g. true written through a
		// dynamic map key) still must compile to 0/1.
		iVal := uint64(0)
		if rawBool {
			iVal = 1
		}
		llvmVal := llvm.ConstInt(c.LLVMCtx.Int64Type(), iVal, false)
		c.cacheValue(id, llvmVal)
		return c.finishConstValue(inst, id)
	}

	// Fallback/TODO: floats, nil
	// For now, log warning or create undef?
	// Return 0 for unknown to prevent crash?
	fmt.Printf("WARNING: Unsupported constant type for %v (ID: %d)\n", inst.GetRawValue(), id)
	llvmVal := llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false)
	c.cacheValue(id, llvmVal)
	return c.finishConstValue(inst, id)
}

// returnedValueNeedsCStringTag reports a returned word that is a raw C string.
// Shadow strings (concat, sprintf, yaklib) already compare through their
// handle and must stay untagged so callers can use the address directly.
func returnedValueNeedsCStringTag(val ssa.Value) bool {
	ci, ok := val.(*ssa.ConstInst)
	if !ok || ci == nil || ci.Unary == 'x' {
		return false
	}
	if ci.IsString() {
		return true
	}
	if t := ci.GetType(); t != nil && t.GetTypeKind() == ssa.BytesTypeKind {
		return true
	}
	return false
}

func (c *Compiler) compileReturn(inst *ssa.Return) error {
	retVal := llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false)
	if len(inst.Results) > 1 {
		// Callers unpack `a, b = f()` by reading member keys "0" and "1".
		// A single ABI word cannot carry both results.
		packed, err := c.emitReturnTuple(inst)
		if err != nil {
			return err
		}
		retVal = packed
	} else if len(inst.Results) > 0 {
		val, err := c.getValue(inst, inst.Results[0])
		if err != nil {
			return err
		}
		retVal = c.coerceToInt64(val)
		// A returned closure must be materialized in the function that owns its
		// free values (e.g. a counter factory returning func() { n++; return n }).
		// Materializing at the caller's call site would resolve the captured
		// variable from the caller's scope, where it does not exist.
		if fn := inst.GetFunc(); fn != nil {
			if ssaFn, ok := c.functionValueForArg(fn, inst.Results[0]); ok && ssaFn != nil && !ssaFn.IsExtern() && c.closureNeedsFreeValues(ssaFn) {
				closure, err := c.materializeCallableClosure(inst, ssaFn)
				if err != nil {
					return fmt.Errorf("compileReturn: materialize returned closure: %w", err)
				}
				retVal = c.coerceToInt64(closure)
			} else if ssaVal, ok := fn.GetValueById(inst.Results[0]); ok && returnedValueNeedsCStringTag(ssaVal) {
				// String constants are raw C strings. Equality only GoStrings a
				// word when bit 62 is set; an untagged return compares as an
				// address against a tagged literal. OR is idempotent, and bit
				// 62 sits above the i32 exit code.
				retVal = c.Builder.CreateOr(retVal, llvm.ConstInt(c.LLVMCtx.Int64Type(), yakTaggedPointerMask, false), "yak_ret_cstr_tag")
			}
		}
	}
	// Apply the closure's return side effects: writes to captured variables
	// must go through the by-reference free-value slots so mutable state
	// persists across calls (counter factories, i++ in per-iteration loop
	// closures). This must also run for implicit exits (functions without an
	// explicit ret), so closures like `func() { count += 1 }` still write back.
	if fn := inst.GetFunc(); fn != nil {
		if err := c.applyClosureSideEffectWriteback(fn, inst); err != nil {
			return err
		}
	}
	if err := c.storeContextReturn(retVal); err != nil {
		return err
	}

	// If this function has a DeferBlock, route all returns through it.
	currentFunction := c.currentFunction()
	if currentFunction != nil && currentFunction.DeferBlock > 0 && c.function != nil && !c.function.returnBlock.IsNil() {
		deferBB, ok := c.ssaBlockEntry(currentFunction.DeferBlock)
		if !ok {
			return fmt.Errorf("compileReturn: defer block %d not found", currentFunction.DeferBlock)
		}
		c.Builder.CreateBr(deferBB)
		return nil
	}

	c.Builder.CreateRetVoid()
	return nil
}

// closureWritebackSite is one captured-variable write the front end recorded
// for a closure. The front end collapses the per-return maps into
// Function.SideEffectReturnSites during Finish, because their Variable keys
// retain the body scope, so both forms are accepted here: the maps when the
// function has not finished yet, the scope-free list afterwards.
type closureWritebackSite struct {
	name         string
	verboseName  string
	modify       int64
	kind         ssa.SideEffectKind
	variableName string
}

// closureWritebackSites lists every writeback site recorded for fn.
func closureWritebackSites(fn *ssa.Function) []closureWritebackSite {
	if fn == nil {
		return nil
	}
	if len(fn.SideEffectReturnSites) > 0 {
		sites := make([]closureWritebackSite, 0, len(fn.SideEffectReturnSites))
		for _, site := range fn.SideEffectReturnSites {
			sites = append(sites, closureWritebackSite{
				name:         site.Name,
				verboseName:  site.VerboseName,
				modify:       site.Modify,
				kind:         site.Kind,
				variableName: site.VariableName,
			})
		}
		return sites
	}
	var sites []closureWritebackSite
	for _, ser := range fn.SideEffectsReturn {
		for variable, se := range ser {
			if se == nil {
				continue
			}
			site := closureWritebackSite{
				name:        se.Name,
				verboseName: se.VerboseName,
				modify:      se.Modify,
				kind:        se.Kind,
			}
			if variable != nil {
				site.variableName = variable.GetName()
			} else if se.Variable != nil {
				site.variableName = se.Variable.GetName()
			}
			sites = append(sites, site)
		}
	}
	return sites
}

// storeClosureCaptureAtDefinition writes a by-ref capture in the block that
// produces the new value. Exit writeback only stores a modification that
// dominates the exit, so a branch-local assignment such as
// `if recover() != nil { ok = false }` never reaches the shared slot.
// Side-effect instructions are the caller's view of a write the callee
// already performed; reading one here does not yield a cached word.
func (c *Compiler) storeClosureCaptureAtDefinition(fn *ssa.Function, inst ssa.Instruction) error {
	if fn == nil || inst == nil || c == nil || c.function == nil || len(c.function.freeValuePointers) == 0 {
		return nil
	}
	if _, ok := inst.(*ssa.SideEffect); ok {
		return nil
	}
	id := inst.GetId()
	if id <= 0 {
		return nil
	}
	for _, site := range closureWritebackSites(fn) {
		if site.modify != id {
			continue
		}
		if err := c.storeFreeValueSideEffect(fn, site, inst); err != nil {
			return err
		}
	}
	return nil
}

func (c *Compiler) storeFreeValueSideEffect(fn *ssa.Function, site closureWritebackSite, contextInst ssa.Instruction) error {
	return c.storeFreeValueSideEffectWord(fn, site, contextInst, llvm.Value{})
}

// sideEffectModifiesOwnMember reports a side effect that writes a member of
// the captured value itself: the front end records `m["c"] = 7` as a side
// effect on `m` whose Modify is the member value. The captured cell holds the
// object, so it must keep that word.
func (c *Compiler) sideEffectModifiesOwnMember(fn *ssa.Function, site closureWritebackSite, binding callframe.FreeValueBinding) bool {
	if fn == nil || binding.ValueID <= 0 || site.modify <= 0 {
		return false
	}
	// The merged exit effect can name a member of the captured object while
	// its Modify is a Phi/Call of the field's values (no owner pair left on
	// the merged value). `#<objectID>.<field>` / `params.field` still says the
	// root object itself must not be replaced by the field's word.
	if sideEffectSiteTargetsMember(site, binding) {
		return true
	}
	modify, ok := fn.GetValueById(site.modify)
	if !ok || modify == nil || !modify.IsMember() {
		return false
	}
	obj := modify.GetObject()
	if obj == nil {
		return false
	}
	if obj.GetId() == binding.ValueID {
		return true
	}
	// The member's object may be a parameter alias of the captured value.
	if obj.GetFunc() == fn && obj.GetName() != "" && binding.Variable != nil && obj.GetName() == binding.Variable.GetName() {
		return true
	}
	return false
}

// sideEffectSiteTargetsMember reports whether a recorded side-effect location
// names a field of the captured binding rather than the binding's root word.
func sideEffectSiteTargetsMember(site closureWritebackSite, binding callframe.FreeValueBinding) bool {
	if binding.ValueID <= 0 {
		return false
	}
	var rootNames []string
	if binding.Variable != nil {
		if name := binding.Variable.GetName(); name != "" {
			rootNames = append(rootNames, name)
		}
	}
	if binding.Name != "" {
		rootNames = append(rootNames, binding.Name)
	}
	for _, name := range []string{site.name, site.verboseName} {
		if name == "" {
			continue
		}
		if len(name) > 2 && name[0] == '#' {
			if dot := strings.IndexByte(name, '.'); dot > 1 {
				if id, err := strconv.ParseInt(name[1:dot], 10, 64); err == nil && id == binding.ValueID {
					return true
				}
			}
		}
		for _, root := range rootNames {
			if strings.HasPrefix(name, root+".") {
				return true
			}
		}
	}
	return false
}

func (c *Compiler) storeFreeValueSideEffectWord(fn *ssa.Function, site closureWritebackSite, contextInst ssa.Instruction, preset llvm.Value) error {
	if fn == nil || site.modify <= 0 || c == nil || c.function == nil {
		return nil
	}
	for _, binding := range callframe.OrderedFreeValueBindings(fn) {
		if site.variableName != "" && binding.Variable != nil {
			if site.variableName != binding.Variable.GetName() {
				continue
			}
		} else if site.name != binding.Name {
			continue
		}
		if c.freeValueCaptureMode(fn, binding) == freeValueCaptureByValue {
			continue
		}
		// A member write on the captured value itself (`m["c"] = 7`) is
		// recorded against `m` with the member as Modify. The field write is
		// emitted where the assignment happens; storing the member's word here
		// would replace the captured object with the field value, and every
		// later read of `m` (inside or after the closure) would see garbage.
		if c.sideEffectModifiesOwnMember(fn, site, binding) {
			continue
		}
		ptr, ok := c.function.freeValuePointers[binding.ValueID]
		if !ok || ptr.IsNil() {
			continue
		}
		// The modify value may be the instruction currently being compiled
		// (a parameter member materialized from its own read). Re-entering
		// getValue would recurse; the word is already cached.
		var modifyVal llvm.Value
		if !preset.IsNil() {
			modifyVal = preset
		} else if contextInst != nil && contextInst.GetId() == site.modify {
			cached, ok := c.getCachedValue(contextInst, site.modify)
			if !ok || cached.IsNil() {
				return nil
			}
			modifyVal = cached
		} else {
			var err error
			modifyVal, err = c.getValue(contextInst, site.modify)
			if err != nil {
				return err
			}
		}
		c.Builder.CreateStore(c.coerceToInt64(modifyVal), ptr)
		return nil
	}
	return nil
}

// publishPhiClosureCapture writes a by-ref capture at the phi that merges it.
// Exit writeback only stores a modify whose block dominates the exit. With
// several `if { checkN = true }` in one closure, only the last phi shares the
// exit block, so the earlier cells stay at the value captured on entry. The
// merged word is stored here, after both incoming edges have filled the phi
// slot. A path that returns before this block does not reach the store.
func (c *Compiler) publishPhiClosureCapture(fn *ssa.Function, phi *ssa.Phi) error {
	if fn == nil || phi == nil || c == nil || c.function == nil || len(c.function.freeValuePointers) == 0 {
		return nil
	}
	phiID := phi.GetId()
	if phiID <= 0 {
		return nil
	}
	sites := closureWritebackSites(fn)
	if len(sites) == 0 {
		return nil
	}
	matched := make([]closureWritebackSite, 0, 1)
	seen := make(map[int64]struct{})
	for _, site := range sites {
		if site.modify <= 0 {
			continue
		}
		if _, ok := seen[site.modify]; ok {
			continue
		}
		if !phiCarriesSideEffect(phi, site.modify) {
			continue
		}
		seen[site.modify] = struct{}{}
		matched = append(matched, site)
	}
	if len(matched) == 0 {
		return nil
	}
	block := phi.GetBlock()
	if block == nil {
		return nil
	}
	phiBB, ok := c.Blocks[block.GetId()]
	if !ok || phiBB.IsNil() {
		return nil
	}
	// Publishing loads the merged phi at the block start. The entry block's
	// first instructions are the program-wide allocas and the free-value
	// pointers bound from the invoke context, so inserting before the terminator
	// keeps the load/store after those definitions. Non-entry blocks have no
	// such definitions and still publish before their first instruction.
	// Restore the builder afterwards so a later side-effect compile does not
	// emit into this block.
	savedBB := c.currentInsertBlock()
	prevActive := int64(0)
	if c.function != nil {
		prevActive = c.function.activeBlockID
	}
	defer func() {
		if c.function != nil {
			c.function.activeBlockID = prevActive
		}
		if !savedBB.IsNil() {
			c.restoreInsertPoint(savedBB)
		}
	}()
	if phiBB.SameAs(c.entryBlockFor(fn)) {
		c.setInsertPointBeforeTerminator(phiBB)
	} else if first := phiBB.FirstInstruction(); first.IsNil() {
		c.Builder.SetInsertPointAtEnd(phiBB)
	} else {
		c.Builder.SetInsertPointBefore(first)
	}
	if c.function != nil {
		c.function.activeBlockID = block.GetId()
	}
	word := c.loadSSAValue(phiID)
	if word.IsNil() {
		return nil
	}
	for _, site := range matched {
		if err := c.storeFreeValueSideEffectWord(fn, site, nil, word); err != nil {
			return err
		}
	}
	return nil
}

// phiCarriesSideEffect reports that the phi is the captured variable's merged
// value, or that one incoming edge is the branch assignment recorded as the
// side effect. The edge id is the const or instruction inside the branch; its
// block does not dominate the function exit.
func phiCarriesSideEffect(phi *ssa.Phi, modifyID int64) bool {
	if phi == nil || modifyID <= 0 {
		return false
	}
	if phi.GetId() == modifyID {
		return true
	}
	for _, edge := range phi.Edge {
		if edge == modifyID {
			return true
		}
	}
	return false
}

// applyClosureSideEffectWriteback stores the closure's modified captured
// variables back into their by-reference free-value slots. It is shared by
// explicit returns and implicit function exits so mutable captures persist
// across calls even when the closure body has no ret statement.
func (c *Compiler) applyClosureSideEffectWriteback(fn *ssa.Function, contextInst ssa.Instruction) error {
	if fn == nil || c.function == nil || c.function.freeValuePointers == nil {
		return nil
	}
	var retBlock *ssa.BasicBlock
	if contextInst != nil {
		retBlock = contextInst.GetBlock()
	}
	if retBlock == nil && c.function != nil && c.function.activeBlockID > 0 {
		if blockInst, ok := fn.GetInstructionById(c.function.activeBlockID); ok {
			if blk, ok := ssa.ToBasicBlock(blockInst); ok {
				retBlock = blk
			}
		}
	}
	for _, site := range closureWritebackSites(fn) {
		if site.modify <= 0 {
			continue
		}
		// Only write back on return paths where the modification actually
		// executed: an early-return branch that skips the assignment (e.g.
		// `if dir { return }` before `files = append(files, x)`) must not
		// clobber the free-value slot with an uninitialized value. The
		// modified value's defining block dominates the return iff every
		// path to the return executed the side effect.
		if !c.sideEffectModifyDominates(fn, site, retBlock) {
			continue
		}
		// The assignment already stored this word into the capture cell
		// (at the instruction, or at a phi). Storing the same register
		// again at the exit replays a snapshot from this call. Under a
		// user lock that only covers the assignment, that replay lands
		// after Unlock and races with other goroutines.
		if sideEffectStoredBeforeExit(fn, site) {
			continue
		}
		if err := c.storeFreeValueSideEffect(fn, site, contextInst); err != nil {
			continue
		}
	}
	return nil
}

// sideEffectStoredBeforeExit reports that the capture cell is updated where
// the value is produced, so the exit replay must not run. Block instructions
// go through storeClosureCaptureAtDefinition. Phis go through
// publishPhiClosureCapture. A modify that is only materialized later (a
// parameter member, a constant) still needs the exit store.
func sideEffectStoredBeforeExit(fn *ssa.Function, site closureWritebackSite) bool {
	if fn == nil || site.modify <= 0 {
		return false
	}
	modifyVal, ok := fn.GetValueById(site.modify)
	if !ok || modifyVal == nil {
		return false
	}
	if _, isPhi := modifyVal.(*ssa.Phi); isPhi {
		return true
	}
	inst, ok := modifyVal.(ssa.Instruction)
	if !ok || inst == nil {
		return false
	}
	block := inst.GetBlock()
	if block == nil {
		return false
	}
	id := inst.GetId()
	for _, listed := range block.Insts {
		if listed == id {
			return true
		}
	}
	return false
}

// sideEffectModifyDominates reports whether the block defining the side
// effect's modified value dominates the return instruction's block, i.e. the
// modification is guaranteed to have executed on every path reaching the
// return. A nil defining block (e.g. a constant) is treated as dominating so
// constant assignments keep their previous writeback behavior.
func (c *Compiler) sideEffectModifyDominates(fn *ssa.Function, site closureWritebackSite, retBlock *ssa.BasicBlock) bool {
	if fn == nil || site.modify <= 0 || retBlock == nil {
		return false
	}
	modifyVal, ok := fn.GetValueById(site.modify)
	if !ok || modifyVal == nil {
		return false
	}
	modifyBlock := modifyVal.GetBlock()
	if modifyBlock == nil {
		return true
	}
	return blockDominatesInFunction(fn, modifyBlock, retBlock)
}

// blockDominatesInFunction reports whether block a dominates block b in fn's
// CFG: every path from the function entry to b passes through a.
//
// Non-entry blocks start as the full block set. A loop back-edge is still
// the universal set on the first pass; seeding those blocks empty makes the
// intersection collapse, so the entry stops dominating everything after the
// loop and a capture cell allocated there is ignored.
func blockDominatesInFunction(fn *ssa.Function, a, b *ssa.BasicBlock) bool {
	if fn == nil || a == nil || b == nil {
		return false
	}
	if a.GetId() == b.GetId() {
		return true
	}
	entryID := fn.EnterBlock
	blockIDs := fn.Blocks
	universe := make(map[int64]struct{}, len(blockIDs))
	for _, id := range blockIDs {
		universe[id] = struct{}{}
	}
	dom := make(map[int64]map[int64]struct{}, len(blockIDs))
	for _, id := range blockIDs {
		if id == entryID {
			dom[id] = map[int64]struct{}{entryID: {}}
			continue
		}
		dom[id] = cloneIDSet(universe)
	}
	changed := true
	for changed {
		changed = false
		for _, id := range blockIDs {
			if id == entryID {
				continue
			}
			blockInst, ok := fn.GetInstructionById(id)
			block, isBlock := ssa.ToBasicBlock(blockInst)
			if !ok || blockInst == nil || !isBlock || block == nil || len(block.Preds) == 0 {
				only := map[int64]struct{}{id: {}}
				if !domSetEqual(dom[id], only) {
					dom[id] = only
					changed = true
				}
				continue
			}
			var inter map[int64]struct{}
			seenPred := false
			unknownPred := false
			for _, pred := range block.Preds {
				predDom, ok := dom[pred]
				if !ok {
					unknownPred = true
					break
				}
				if !seenPred {
					inter = cloneIDSet(predDom)
					seenPred = true
					continue
				}
				for k := range inter {
					if _, ok := predDom[k]; !ok {
						delete(inter, k)
					}
				}
			}
			if !seenPred || unknownPred {
				inter = map[int64]struct{}{}
			}
			inter[id] = struct{}{}
			if !domSetEqual(dom[id], inter) {
				dom[id] = inter
				changed = true
			}
		}
	}
	domB, ok := dom[b.GetId()]
	if !ok {
		return false
	}
	_, dominates := domB[a.GetId()]
	return dominates
}

func domSetEqual(a, b map[int64]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			return false
		}
	}
	return true
}

func (c *Compiler) compileTypeCast(inst *ssa.TypeCast) error {
	val, err := c.getValue(inst, inst.Value)
	if err != nil {
		return err
	}

	if inst.GetType() != nil {
		sourceKind := ssa.AnyTypeKind
		if fn := inst.GetFunc(); fn != nil {
			if sourceVal, ok := fn.GetValueById(inst.Value); ok && sourceVal != nil && sourceVal.GetType() != nil {
				sourceKind = sourceVal.GetType().GetTypeKind()
			}
		}
		switch inst.GetType().GetTypeKind() {
		case ssa.StringTypeKind:
			if sourceKind == ssa.BytesTypeKind || sourceKind == ssa.StringTypeKind {
				fn, fnType := c.getOrInsertRuntimeToCString()
				argWord := c.coerceToInt64(val)
				val = c.Builder.CreateCall(fnType, fn, []llvm.Value{argWord}, fmt.Sprintf("to_cstring_%d", inst.GetId()))
			} else if sourceKind == ssa.BooleanTypeKind {
				castFn, castType := c.getOrInsertRuntimeBoolToString()
				val = c.Builder.CreateCall(castType, castFn, []llvm.Value{c.coerceToInt64(val)}, fmt.Sprintf("bool_to_str_%d", inst.GetId()))
			} else {
				// Number/null/any source: format through the runtime, which
				// recognizes float bit patterns and keeps nil as "".
				castFn, castType := c.getOrInsertRuntimeToString()
				val = c.Builder.CreateCall(castType, castFn, []llvm.Value{c.coerceToInt64(val)}, fmt.Sprintf("to_string_%d", inst.GetId()))
			}
		case ssa.NumberTypeKind:
			// int()/float() casts share the NumberTypeKind; the float() target
			// carries the float-cast marker so the conversion direction is
			// distinguishable at compile time. String sources are parsed.
			if sourceKind == ssa.StringTypeKind {
				if isFloatCastTarget(inst.GetType()) {
					castFn, castType := c.getOrInsertRuntimeParseFloat()
					val = c.Builder.CreateCall(castType, castFn, []llvm.Value{c.coerceToInt64(val)}, fmt.Sprintf("parse_float_%d", inst.GetId()))
				} else {
					castFn, castType := c.getOrInsertRuntimeParseInt()
					val = c.Builder.CreateCall(castType, castFn, []llvm.Value{c.coerceToInt64(val)}, fmt.Sprintf("parse_int_%d", inst.GetId()))
				}
			} else if isFloatCastTarget(inst.GetType()) {
				castFn, castType := c.getOrInsertRuntimeToFloat()
				val = c.Builder.CreateCall(castType, castFn, []llvm.Value{c.coerceToInt64(val)}, fmt.Sprintf("to_float_%d", inst.GetId()))
			} else {
				castFn, castType := c.getOrInsertRuntimeToInt()
				val = c.Builder.CreateCall(castType, castFn, []llvm.Value{c.coerceToInt64(val)}, fmt.Sprintf("to_int_%d", inst.GetId()))
			}
		case ssa.BytesTypeKind:
			// []byte(x) has to become a real byte slice. A no-op cast leaves a
			// string word in place, and len() then counts runes.
			castFn, castType := c.getOrInsertRuntimeStringToBytes()
			val = c.Builder.CreateCall(castType, castFn, []llvm.Value{c.coerceToInt64(val)}, fmt.Sprintf("to_bytes_%d", inst.GetId()))
		case ssa.BooleanTypeKind:
			// bool(x): any non-zero word is true (float bit patterns included).
			cond := c.coerceToI1(c.coerceToInt64(val), "bool_cast_cond")
			val = c.Builder.CreateZExt(cond, c.LLVMCtx.Int64Type(), "bool_cast")
		}
	}

	val = c.coerceToInt64(val)
	c.cacheValue(inst.GetId(), val)
	if err := c.maybeEmitMemberSet(inst, inst, inst.GetId()); err != nil {
		return err
	}
	return nil
}

func (c *Compiler) getOrInsertRuntimeToInt() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeToIntSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeToFloat() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeToFloatSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeToString() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeToStringSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeStringToBytes() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeStringToBytesSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeBoolToString() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeBoolToStringSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeIsTrue() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeIsTrueSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeParseInt() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeParseIntSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeParseFloat() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeParseFloatSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeFuzztag() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeFuzztagSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

// compileExternInstanceValue lowers a plain extern value placeholder (e.g.
// VULINBOX injected from the compile environment via WithExternValue) to its
// constant runtime representation. String values become C-string pointers;
// other kinds fall back to zero so callers keep the previous behavior.
func (c *Compiler) compileExternInstanceValue(contextInst ssa.Instruction, undef *ssa.Undefined, id int64) (llvm.Value, bool) {
	if undef == nil {
		return llvm.Value{}, false
	}
	fn := c.currentFunction()
	if fn == nil && contextInst != nil {
		fn = contextInst.GetFunc()
	}
	if fn == nil {
		return llvm.Value{}, false
	}
	prog := fn.GetProgram()
	if prog == nil || prog.ExternInstance == nil {
		return llvm.Value{}, false
	}
	v, ok := prog.ExternInstance[undef.GetName()]
	if !ok {
		return llvm.Value{}, false
	}
	s, ok := v.(string)
	if !ok {
		return llvm.Value{}, false
	}
	ptr := c.Builder.CreateGlobalStringPtr(s, fmt.Sprintf("extern_str_%d", id))
	val := llvm.ConstPtrToInt(ptr, c.LLVMCtx.Int64Type())
	c.cacheValue(id, val)
	return val, true
}

// binOpAddIsString reports whether `+` must concatenate. Yak's dynamic typing
// leaves a loop-carried string accumulator typed `any` (the merge of a string
// phi and a string literal), so the result type alone cannot select concat:
// `result = result + word` then lowers to integer addition of two words.
func (c *Compiler) binOpAddIsString(inst *ssa.BinOp) bool {
	if inst == nil || inst.GetFunc() == nil {
		return false
	}
	if t := inst.GetType(); t != nil {
		switch t.GetTypeKind() {
		case ssa.StringTypeKind, ssa.BytesTypeKind:
			return true
		}
	}
	fn := inst.GetFunc()
	for _, id := range []int64{inst.X, inst.Y} {
		value, ok := fn.GetValueById(id)
		if !ok || value == nil {
			continue
		}
		if val, ok := value.(ssa.Value); ok && c.valueIsStringLike(val, 0) {
			return true
		}
	}
	return false
}

// valueIsStringLike follows phi edges so a loop-carried string accumulator is
// still recognized as one; a string on any edge makes the merged word a
// string at runtime.
func (c *Compiler) valueIsStringLike(val ssa.Value, depth int) bool {
	if val == nil || depth > 16 {
		return false
	}
	if cst, ok := val.(*ssa.ConstInst); ok && cst != nil {
		return cst.IsString()
	}
	if t := val.GetType(); t != nil {
		switch t.GetTypeKind() {
		case ssa.StringTypeKind, ssa.BytesTypeKind:
			return true
		}
	}
	phi, ok := val.(*ssa.Phi)
	if !ok || phi == nil || phi.GetFunc() == nil {
		return false
	}
	for _, edgeID := range phi.Edge {
		if edgeID <= 0 {
			continue
		}
		edge, ok := phi.GetFunc().GetValueById(edgeID)
		if !ok || edge == nil {
			continue
		}
		if edgeVal, ok := edge.(ssa.Value); ok && c.valueIsStringLike(edgeVal, depth+1) {
			return true
		}
	}
	return false
}

// binOpIsFloat reports whether a binary operation involves a float constant
// operand (float constants carry their bit pattern in the i64 word and must
// not go through integer arithmetic).
func (c *Compiler) binOpLeftIsString(inst *ssa.BinOp) bool {
	if inst == nil || inst.GetFunc() == nil {
		return false
	}
	v, ok := inst.GetFunc().GetValueById(inst.X)
	if !ok || v == nil {
		return false
	}
	if cst, ok := v.(*ssa.ConstInst); ok && cst != nil && cst.IsString() {
		return true
	}
	if t := v.GetType(); t != nil {
		switch t.GetTypeKind() {
		case ssa.StringTypeKind, ssa.BytesTypeKind:
			return true
		}
	}
	return false
}

func (c *Compiler) emitRuntimeSprintf(lhs, rhs llvm.Value, name string) llvm.Value {
	fn, fnType := c.getOrInsertRuntimeSprintf()
	return c.Builder.CreateCall(fnType, fn, []llvm.Value{c.coerceToInt64(lhs), c.coerceToInt64(rhs)}, name)
}

func (c *Compiler) getOrInsertRuntimeSprintf() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeSprintfSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64, i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) binOpIsFloat(inst *ssa.BinOp) bool {
	if inst == nil || inst.GetFunc() == nil {
		return false
	}
	fn := inst.GetFunc()
	for _, id := range []int64{inst.X, inst.Y} {
		if v, ok := fn.GetValueById(id); ok && v != nil {
			if c, ok := v.(*ssa.ConstInst); ok && c != nil && c.IsFloat() {
				return true
			}
		}
	}
	return false
}

// emitRuntimeFloatBinop lowers a float add/sub/mul/div through the runtime,
// which decodes float bit patterns and returns the result as a bit pattern.
func (c *Compiler) emitRuntimeFloatBinop(inst *ssa.BinOp, opID int64, lhs, rhs llvm.Value, name string) llvm.Value {
	fn, fnType := c.getOrInsertRuntimeFloatBinop()
	op := llvm.ConstInt(c.LLVMCtx.Int64Type(), uint64(opID), false)
	return c.Builder.CreateCall(fnType, fn, []llvm.Value{op, c.coerceToInt64(lhs), c.coerceToInt64(rhs)}, name)
}

func (c *Compiler) getOrInsertRuntimeFloatBinop() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeFloatBinopSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64, i64, i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

// resolveForeignAliasInFunction maps a value owned by an outer function to
// the current function's parameter/free-value binding that carries the same
// object. #5720 folds global member reads after nested calls to a Phi whose
// object id belongs to the caller even though the runtime object is shared
// through this frame's free-value slot.
func (c *Compiler) resolveForeignAliasInFunction(fn *ssa.Function, val ssa.Value) ssa.Value {
	if fn == nil || val == nil {
		return nil
	}
	if vf := val.GetFunc(); vf != nil && vf.GetId() == fn.GetId() {
		return nil
	}
	names := make(map[string]struct{}, 4)
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name != "" {
			names[name] = struct{}{}
		}
	}
	add(val.GetName())
	add(val.GetVerboseName())
	for name := range val.GetAllVariables() {
		add(name)
	}
	if len(names) == 0 {
		return nil
	}
	for _, paramID := range fn.Params {
		pv, ok := fn.GetValueById(paramID)
		if !ok || pv == nil || pv.GetId() == val.GetId() {
			continue
		}
		if _, ok := names[pv.GetName()]; ok {
			return pv
		}
		if _, ok := names[pv.GetVerboseName()]; ok {
			return pv
		}
	}
	for variable, valueID := range fn.FreeValues {
		if variable == nil || valueID <= 0 {
			continue
		}
		if _, ok := names[variable.GetName()]; !ok {
			continue
		}
		fv, ok := fn.GetValueById(valueID)
		if ok && fv != nil && fv.GetId() != val.GetId() {
			return fv
		}
	}
	return nil
}

func (c *Compiler) valueHasLocalDependency(fn *ssa.Function, val ssa.Value) bool {
	if c == nil || c.function == nil || c.function.ownerValueIDs == nil || val == nil {
		return false
	}
	for _, pair := range val.GetObjectKeyPairs() {
		if pair.Object != nil {
			if _, ok := c.function.ownerValueIDs[pair.Object.GetId()]; ok {
				return true
			}
		}
		if pair.Key != nil {
			if _, ok := c.function.ownerValueIDs[pair.Key.GetId()]; ok {
				return true
			}
		}
	}
	for _, variable := range val.GetAllVariables() {
		if variable == nil {
			continue
		}
		if value := variable.GetValue(); value != nil {
			if _, ok := c.function.ownerValueIDs[value.GetId()]; ok {
				return true
			}
		}
	}
	return false
}
