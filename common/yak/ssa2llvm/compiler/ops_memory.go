package compiler

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/go-llvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa2llvm/runtime/abi"
)

// compileMake handles SSA Make instruction (allocates arrays, slices, maps, etc.)
func (c *Compiler) compileMake(inst *ssa.Make) error {
	if inst != nil {
		if _, ok := c.getCachedValue(inst, inst.GetId()); ok {
			return nil
		}
	}
	var err error
	typ := inst.GetType()
	switch typ.GetTypeKind() {
	case ssa.StructTypeKind:
		err = c.compileMakeStruct(inst, typ)
	case ssa.AnyTypeKind, ssa.ObjectTypeKind:
		// For Any/Object types, allocate generic memory. We represent addresses as `i64`
		// (uintptr) and only cast to pointers at FFI/runtime boundaries.
		err = c.compileMakeGeneric(inst)
	case ssa.SliceTypeKind, ssa.BytesTypeKind:
		err = c.compileMakeSlice(inst, typ)
	case ssa.StringTypeKind:
		// String slicing (s[low:high]) carries the parent string and rune
		// bounds; plain string constants never go through Make.
		err = c.compileMakeStringSlice(inst)
	case ssa.MapTypeKind:
		err = c.compileMakeGeneric(inst)
	case ssa.ChanTypeKind:
		err = c.compileMakeChan(inst)
	default:
		// For unhandled types, create a null/zero placeholder
		c.cacheValue(inst.GetId(), llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false))
	}
	if err != nil {
		return err
	}
	// A nested literal (`[[...]]`) is a Make that is also a member of its
	// parent. The parent's initializer skips members defined later in the
	// block, so the child has to store itself once its own elements exist.
	// Reading that member back through the parent first would overwrite the
	// allocation with the still-empty field.
	if inst == nil || inst.GetId() <= 0 {
		return nil
	}
	if _, ok := c.getCachedValue(inst, inst.GetId()); !ok {
		return nil
	}
	return c.maybeEmitMemberSet(inst, inst, inst.GetId())
}

// compileMakeStringSlice lowers s[low:high] where s is a yak string. Bounds
// are rune indices (len(str) == len([]rune(str))), so slicing must operate on
// runes, not bytes.
func (c *Compiler) compileMakeStringSlice(inst *ssa.Make) error {
	i64 := c.LLVMCtx.Int64Type()
	parentVal := llvm.ConstInt(i64, 0, false)
	if parentID := inst.GetParent(); parentID > 0 {
		val, err := c.getValue(inst, parentID)
		if err != nil {
			return err
		}
		parentVal = c.coerceToInt64(val)
	}
	low := llvm.ConstInt(i64, 0, false)
	if lowID := inst.GetLow(); lowID > 0 {
		val, err := c.getValue(inst, lowID)
		if err != nil {
			return err
		}
		low = c.coerceToInt64(val)
	}
	high := llvm.ConstInt(i64, ^uint64(0), false) // -1: slice to end
	if highID := inst.GetHigh(); highID > 0 {
		val, err := c.getValue(inst, highID)
		if err != nil {
			return err
		}
		high = c.coerceToInt64(val)
	}
	fn, fnType := c.getOrInsertRuntimeStringSlice()
	val := c.Builder.CreateCall(fnType, fn, []llvm.Value{parentVal, low, high}, fmt.Sprintf("string_slice_%d", inst.GetId()))
	val = c.coerceToInt64(val)
	c.cacheValue(inst.GetId(), val)
	return nil
}

func (c *Compiler) getOrInsertRuntimeStringSlice() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeStringSliceSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64, i64, i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) compileMakeChan(inst *ssa.Make) error {
	i64 := c.LLVMCtx.Int64Type()
	size := llvm.ConstInt(i64, 0, false)
	if inst.Len > 0 {
		val, err := c.getValue(inst, inst.Len)
		if err != nil {
			return err
		}
		size = c.coerceToInt64(val)
	}
	spec := contextCallSpec{
		inst: inst,
		kind: abi.KindDispatch,
		target: llvm.ConstInt(
			i64,
			uint64(abi.IDRuntimeMakeChan),
			false,
		),
		args: []contextCallArg{
			{value: size},
		},
		ctxName:   "yak_make_chan_ctx",
		errPrefix: "emitRuntimeMakeChan",
	}
	result, err := c.emitContextCall(spec)
	if err != nil {
		return err
	}
	c.cacheValue(inst.GetId(), c.coerceToInt64(result))
	return nil
}

func (c *Compiler) getOrInsertRuntimeMakeSlice() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.MakeSliceSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64, i64, i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeSliceSlice() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeSliceSliceSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i64, i64, i64, i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeMakeObject() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.MakeObjectSymbol)
	fn := c.Mod.NamedFunction(name)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, nil, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func sliceElementKind(typ ssa.Type) abi.SliceElemKind {
	if typ == nil {
		return abi.SliceElemAny
	}
	if typ.GetTypeKind() == ssa.BytesTypeKind {
		return abi.SliceElemByte
	}

	objectType, ok := typ.(*ssa.ObjectType)
	if !ok || objectType == nil || objectType.FieldType == nil {
		return abi.SliceElemAny
	}

	switch objectType.FieldType.GetTypeKind() {
	case ssa.NumberTypeKind:
		return abi.SliceElemInt64
	case ssa.StringTypeKind:
		return abi.SliceElemString
	case ssa.ByteTypeKind, ssa.BytesTypeKind:
		return abi.SliceElemByte
	case ssa.BooleanTypeKind:
		return abi.SliceElemBool
	default:
		return abi.SliceElemAny
	}
}

func (c *Compiler) makeInitialMemberCount(inst *ssa.Make) int64 {
	if inst == nil {
		return 0
	}
	count := int64(0)
	for _, pair := range ssa.GetMemberPairs(inst) {
		key, member := pair.Key, pair.Member
		if _, ok := c.initialMakeMemberSource(key, member, inst.GetId()); !ok {
			continue
		}
		count++
	}
	return count
}

// initialMakeMemberSource decides whether a Make's member pair names a literal
// element that has to be materialized when the container is built, and returns
// the value to read.
//
// Reads folded into the same pair list (a later `m[i]`) carry an Undefined
// placeholder and must not inflate the initial length or be written at the Make.
// Two placeholder shapes DO name a real element:
//   - one that references another value (`m = {"k": x}` shares x's word);
//   - one that is itself a member read of a producing call, which is how
//     `a, b = f(); g = [a, b]` reuses the unpack element `#<call>[0]`.
//
// Loop-carried member phis are reads as well.
func (c *Compiler) initialMakeMemberSource(key, member ssa.Value, ownerID int64) (ssa.Value, bool) {
	if key == nil || member == nil || member.GetId() <= 0 || member.GetId() == ownerID {
		return nil, false
	}
	if _, isPhi := member.(*ssa.Phi); isPhi {
		return nil, false
	}
	if _, isPhi := key.(*ssa.Phi); isPhi {
		return nil, false
	}
	if u, isUndef := key.(*ssa.Undefined); isUndef && u != nil {
		return nil, false
	}
	if u, isUndef := member.(*ssa.Undefined); isUndef && u != nil {
		if ref := u.GetReference(); ref != nil {
			return ref, true
		}
		// `a, b = f(); g = [a, b]` reuses the unpack element placeholder
		// `#<call>[0]`: its first owner is the producing call and its first
		// key is the numeric tuple index. Any other member placeholder is a
		// read (`a.Push`, `m[i]`) resolved at its own use site, never at the
		// Make, so it must not inflate the length or be written here.
		if c.isTupleElementPlaceholder(u) {
			return u, true
		}
		return nil, false
	}
	return member, true
}

func (c *Compiler) compileMakeSlice(inst *ssa.Make, typ ssa.Type) error {
	i64 := c.LLVMCtx.Int64Type()
	// Slice-of-slice (a[low:high] on a yak slice): copy the selected window
	// through the runtime, mirroring compileMakeStringSlice for strings.
	// Unspecified bounds are -1 so the runtime can apply the correct defaults
	// for positive and negative (reverse) steps.
	if parentID := inst.GetParent(); parentID > 0 {
		parentVal := llvm.ConstInt(i64, 0, false)
		if val, err := c.getValue(inst, parentID); err == nil {
			parentVal = c.coerceToInt64(val)
		}
		low := llvm.ConstInt(i64, ^uint64(0), false) // -1: unspecified
		if lowID := inst.GetLow(); lowID > 0 {
			if val, err := c.getValue(inst, lowID); err == nil {
				low = c.coerceToInt64(val)
			}
		}
		high := llvm.ConstInt(i64, ^uint64(0), false) // -1: slice to end
		if highID := inst.GetHigh(); highID > 0 {
			if val, err := c.getValue(inst, highID); err == nil {
				high = c.coerceToInt64(val)
			}
		}
		step := llvm.ConstInt(i64, 1, false)
		if maxID := inst.GetStep(); maxID > 0 {
			if val, err := c.getValue(inst, maxID); err == nil {
				step = c.coerceToInt64(val)
			}
		}
		fn, fnType := c.getOrInsertRuntimeSliceSlice()
		val := c.Builder.CreateCall(fnType, fn, []llvm.Value{parentVal, low, high, step}, fmt.Sprintf("slice_slice_%d", inst.GetId()))
		c.cacheValue(inst.GetId(), c.coerceToInt64(val))
		return nil
	}
	length := llvm.ConstInt(i64, 0, false)
	if inst.Len > 0 {
		val, err := c.getValue(inst, inst.Len)
		if err != nil {
			return err
		}
		length = c.coerceToInt64(val)
	} else if memberCount := c.makeInitialMemberCount(inst); memberCount > 0 {
		length = llvm.ConstInt(i64, uint64(memberCount), false)
	}

	capacity := length
	if inst.Cap > 0 {
		val, err := c.getValue(inst, inst.Cap)
		if err != nil {
			return err
		}
		capacity = c.coerceToInt64(val)
	}

	makeFn, makeType := c.getOrInsertRuntimeMakeSlice()
	elemKind := llvm.ConstInt(i64, uint64(sliceElementKind(typ)), false)
	val := c.Builder.CreateCall(makeType, makeFn, []llvm.Value{elemKind, length, capacity}, "make_slice")
	c.cacheValue(inst.GetId(), val)
	return c.emitInitialMakeMemberAssignments(inst, val)
}

// compileMakeGeneric allocates a generic object (i8*)
func (c *Compiler) compileMakeGeneric(inst *ssa.Make) error {
	makeFn, makeType := c.getOrInsertRuntimeMakeObject()
	objVal := c.Builder.CreateCall(makeType, makeFn, nil, "make_object")
	c.cacheValue(inst.GetId(), objVal)
	return c.emitInitialMakeMemberAssignments(inst, objVal)
}

// compileMakeStruct allocates a struct on the heap
func (c *Compiler) compileMakeStruct(inst *ssa.Make, typ ssa.Type) error {
	// 1. Get LLVM type for the struct
	llvmType := c.TypeConverter.ConvertType(typ)

	// 2. Calculate size using GEP trick (GetElementPtr null, 1) -> PtrToInt
	// Null pointer to the struct
	nullPtr := llvm.ConstPointerNull(llvm.PointerType(llvmType, 0))
	// GEP to get pointer to the "next" element (size of 1 element)
	one := llvm.ConstInt(c.LLVMCtx.Int32Type(), 1, false)
	gep := c.Builder.CreateGEP(llvmType, nullPtr, []llvm.Value{one}, "size_ptr")
	// Cast to Int64 to get the size
	size := c.Builder.CreatePtrToInt(gep, c.LLVMCtx.Int64Type(), "size_i64")

	// 3. Call malloc
	// malloc signature: i64 (int64) - returns uintptr to avoid cgo pointer checks
	mallocFn, mallocType := c.getOrInsertMalloc()
	rawVal := c.Builder.CreateCall(mallocType, mallocFn, []llvm.Value{size}, "malloc_call")

	// 4. Cast i64 -> struct*
	// Keep as i64 (uintptr)
	c.cacheValue(inst.GetId(), rawVal)
	return nil
}

func (c *Compiler) getOrInsertMalloc() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.InternalMallocSymbol)
	fn := c.Mod.NamedFunction(name)

	// Define type: i64 yak_internal_malloc(int64)
	// We return i64 (uintptr) to avoid cgo "unpinned Go pointer" checks when returning generic memory
	retType := c.LLVMCtx.Int64Type()
	paramTypes := []llvm.Type{c.LLVMCtx.Int64Type()}
	fnType := llvm.FunctionType(retType, paramTypes, false)

	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

// compileParameterMember handles parameter member access (e.g. r.w)
// ParameterMember is an instruction in YakSSA.
func (c *Compiler) compileParameterMember(inst *ssa.ParameterMember) error {
	if inst != nil {
		if _, ok := c.getCachedValue(inst, inst.GetId()); ok {
			// Parameter members are not block instructions, so the usual
			// per-instruction capture store never sees them. A closure
			// assignment `runtime = s.runtimeId` records this member as the
			// side effect; write it into the by-ref slot when it is read.
			return c.storeClosureCaptureAtDefinition(inst.GetFunc(), inst)
		}
	}
	fn := inst.GetFunc()
	if fn == nil {
		return fmt.Errorf("ParameterMember %s has no function", inst.GetName())
	}

	parentID, err := c.resolveParameterMemberParentID(fn, inst)
	if err != nil {
		return err
	}

	keyID := inst.MemberCallKey
	keyVal, ok := fn.GetValueById(keyID)
	if !ok {
		return fmt.Errorf("key value %d not found", keyID)
	}

	parentVal, err := c.getValue(inst, parentID)
	if err != nil {
		return fmt.Errorf("parent value %d for ParameterMember %s: %w", parentID, inst.GetName(), err)
	}

	val := c.emitRuntimeGetFieldByKey(parentVal, keyVal, inst, inst.GetId())
	c.cacheValue(inst.GetId(), val)
	return c.storeClosureCaptureAtDefinition(inst.GetFunc(), inst)
}

// parameterMemberReadIsDynamic reports whether a parameter-member read must be
// evaluated at each use instead of once at its creation point. The front end
// creates every ParameterMember in the entry block, including `values[mid]`
// for an array parameter. A single entry read is only valid when the key is
// also entry-defined (a constant or an earlier value); a key defined in a
// later block, notably a loop index, has not been written when the entry runs,
// so that read indexes with zero and every use then reloads the stale word.
func (c *Compiler) parameterMemberReadIsDynamic(pm *ssa.ParameterMember) bool {
	if pm == nil || pm.GetFunc() == nil || pm.MemberCallKey <= 0 {
		return false
	}
	if c != nil && c.isInitializingMemberValue(pm.GetId()) {
		return false
	}
	fn := pm.GetFunc()
	value, ok := fn.GetValueById(pm.MemberCallKey)
	if !ok || value == nil {
		return false
	}
	key, ok := value.(ssa.Value)
	if !ok || key == nil {
		return false
	}
	if _, isConst := key.(*ssa.ConstInst); isConst {
		return false
	}
	inst, ok := key.(ssa.Instruction)
	if !ok || inst == nil {
		return false
	}
	block := inst.GetBlock()
	if block == nil || block.GetId() == fn.EnterBlock {
		return false
	}
	return true
}

// compileDynamicParameterMemberRead emits a parameter-member read at the
// current use site and stores it into the value slot, so a use inside a loop
// reads the key of that iteration. When the key is not yet defined on this
// path the slot keeps zero; a later dominated use performs the read.
func (c *Compiler) compileDynamicParameterMemberRead(contextInst ssa.Instruction, pm *ssa.ParameterMember) error {
	if pm == nil || pm.GetFunc() == nil {
		return nil
	}
	return c.withInitializingMemberValue(pm.GetId(), func() error {
		return c.compileDynamicParameterMemberReadInner(contextInst, pm)
	})
}

func (c *Compiler) compileDynamicParameterMemberReadInner(contextInst ssa.Instruction, pm *ssa.ParameterMember) error {
	fn := pm.GetFunc()
	value, ok := fn.GetValueById(pm.MemberCallKey)
	if !ok || value == nil {
		return fmt.Errorf("ParameterMember %s: key value %d not found", pm.GetName(), pm.MemberCallKey)
	}
	key, ok := value.(ssa.Value)
	if !ok || key == nil {
		return fmt.Errorf("ParameterMember %s: key value %d is not an SSA value", pm.GetName(), pm.MemberCallKey)
	}
	if !c.memberValueAvailableAt(fn, contextInst, key) {
		c.storeSSAValue(pm.GetId(), llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false))
		return nil
	}
	parentID, err := c.resolveParameterMemberParentID(fn, pm)
	if err != nil {
		return err
	}
	parentVal, err := c.getValue(contextInst, parentID)
	if err != nil {
		return fmt.Errorf("parent value %d for ParameterMember %s: %w", parentID, pm.GetName(), err)
	}
	read := c.emitRuntimeGetFieldByKey(parentVal, key, contextInst, pm.GetId())
	c.storeSSAValue(pm.GetId(), read)
	return c.storeClosureCaptureAtDefinition(fn, pm)
}

func (c *Compiler) resolveParameterMemberParentID(fn *ssa.Function, inst *ssa.ParameterMember) (int64, error) {
	if fn == nil || inst == nil {
		return 0, fmt.Errorf("resolveParameterMemberParentID: missing function or parameter member")
	}

	switch inst.MemberCallKind {
	case ssa.ParameterMemberCall:
		if inst.MemberCallObjectIndex >= len(fn.Params) {
			return 0, fmt.Errorf("ParameterMember index %d out of bounds (params len %d)", inst.MemberCallObjectIndex, len(fn.Params))
		}
		return fn.Params[inst.MemberCallObjectIndex], nil
	case ssa.MoreParameterMember:
		if inst.MemberCallObjectIndex >= len(fn.ParameterMembers) {
			return 0, fmt.Errorf("MoreParameterMember index %d out of bounds", inst.MemberCallObjectIndex)
		}
		return fn.ParameterMembers[inst.MemberCallObjectIndex], nil
	case ssa.FreeValueMemberCall:
		for variable, id := range fn.FreeValues {
			if variable != nil && variable.GetName() == inst.MemberCallObjectName {
				return id, nil
			}
		}
		return 0, fmt.Errorf("free value %q not found for ParameterMember %s", inst.MemberCallObjectName, inst.GetName())
	default:
		return 0, fmt.Errorf("unsupported ParameterMember kind: %v", inst.MemberCallKind)
	}
}

// compileMemberCall handles generic member access (MemberCall interface)
func (c *Compiler) compileMemberCall(contextInst ssa.Instruction, val ssa.Value, mc ssa.MemberCall) error {
	_ = mc
	if val != nil && val.GetFunc() != nil && c.currentFunction() != nil && val.GetFunc() != c.currentFunction() {
		if !c.valueHasLocalDependency(val.GetFunc(), val) {
			return nil
		}
	}
	obj := ssa.GetLatestObject(val)
	key := ssa.GetLatestKey(val)
	if nameObj := c.memberObjectFromValueName(val); nameObj != nil && (obj == nil || nameObj.GetId() != obj.GetId()) {
		// The front end can re-parent a member value (e.g. result["kind"] =
		// params.info.kind) without renaming it; trust the name's object id so
		// params.info.kind still reads through params.info instead of result.
		obj = nameObj
	}
	keyStr := c.resolveMemberKeyString(key)

	if obj != nil {
		// A closure free-value parameter whose default is an extern lib (e.g.
		// tcp captured by a go func) must be resolved to the extern lib at
		// compile time; the runtime represents extern libs as 0 and cannot
		// dispatch methods on them.
		if param, ok := ssa.ToParameter(obj); ok && param != nil && param.GetDefault() != nil {
			if extern, ok := ssa.ToExternLib(param.GetDefault()); ok && extern != nil {
				obj = extern
			}
		}
		if extern, ok := ssa.ToExternLib(obj); ok && extern != nil {
			if err := c.compileExternLibMember(contextInst, val, extern, key, keyStr); err != nil {
				return err
			}
			return nil
		}

		var fn *ssa.Function
		if contextInst != nil {
			fn = contextInst.GetFunc()
		}
		if pkg := c.resolveMemberObjectName(fn, obj); pkg != "" && keyStr != "" {
			if err := c.compileYaklibExportMember(contextInst, val, pkg, keyStr); err != nil {
				return err
			}
			if _, ok := c.getCachedValue(contextInst, val.GetId()); ok {
				return nil
			}
		}
	}

	if obj == nil {
		if _, ok := val.(*ssa.Undefined); ok {
			zero := llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false)
			c.cacheValue(val.GetId(), zero)
			return nil
		}
		return fmt.Errorf("compileMemberCall: object is nil for value %d", val.GetId())
	}

	memberID := val.GetId()
	var loadCtx ssa.Instruction
	if inst, ok := val.(ssa.Instruction); ok {
		loadCtx = inst
	} else {
		loadCtx = contextInst
	}
	emitMemberRead := func() error {
		readObj := c.memberObjectForContext(loadCtx, obj)
		if !c.isSSAValueStored(readObj.GetId()) && !c.hasValueSlot(readObj.GetId()) {
			if _, err := c.getValue(loadCtx, readObj.GetId()); err != nil {
				return fmt.Errorf("compileMemberCall: failed to get object value: %w", err)
			}
		}
		slot := c.ensureValueSlot(memberID)
		if slot.IsNil() {
			return fmt.Errorf("compileMemberCall: slot for value %d unavailable", memberID)
		}
		parentVal := c.loadSSAValue(readObj.GetId())
		valResult := c.emitRuntimeGetFieldByKey(parentVal, key, loadCtx, memberID)
		c.Builder.CreateStore(c.coerceToInt64(valResult), slot)
		c.markSSAValueStored(memberID)
		return nil
	}
	var emitErr error
	// Member reads are emitted at the use site rather than anchored to the
	// value's SSA def block. Objects shared across functions (e.g. a global
	// params map mutated by callees) must be re-read where they are used;
	// anchoring to the def block would cache a stale (often entry-time) value.
	emitErr = emitMemberRead()
	if emitErr != nil {
		return emitErr
	}
	if err := c.maybeEmitMemberSet(contextInst, val, memberID); err != nil {
		return err
	}
	return emitErr
}

func (c *Compiler) compileDynamicMemberValue(contextInst ssa.Instruction, val ssa.Value) error {
	// A default member can be parked on the object's block while its key is
	// only defined in a later block (`result[kv[0]] = kv[1]` inside a loop).
	// Emitting the read there evaluates the key before that block and indexes
	// whatever lazy compilation materializes at the entry. Leave the slot
	// empty; a use dominated by the key still reads it.
	if !c.memberDynamicReadReady(contextInst, val) {
		c.storeSSAValue(val.GetId(), llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false))
		return nil
	}
	valResult, err := c.dynamicMemberReadValue(contextInst, val, val.GetId())
	if err != nil {
		return err
	}
	c.storeSSAValue(val.GetId(), valResult)
	return c.maybeEmitMemberSet(contextInst, val, val.GetId())
}

func (c *Compiler) dynamicMemberReadValue(contextInst ssa.Instruction, val ssa.Value, memberID int64) (llvm.Value, error) {
	if !c.memberDynamicReadReady(contextInst, val) {
		return llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false), nil
	}
	// A key that resolves back to the member itself cannot be evaluated: the
	// front end's member-call propagation can pair a loop variable with itself
	// as key. Return the placeholder word instead of recursing until the
	// compiler runs out of stack.
	if c.dynamicMemberReadInFlight == nil {
		c.dynamicMemberReadInFlight = make(map[int64]struct{})
	}
	valID := val.GetId()
	if _, busy := c.dynamicMemberReadInFlight[valID]; busy {
		return llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false), nil
	}
	c.dynamicMemberReadInFlight[valID] = struct{}{}
	defer delete(c.dynamicMemberReadInFlight, valID)
	obj, key := c.firstOwnerObjectKey(val)
	if nameObj := c.memberObjectFromValueName(val); nameObj != nil && (obj == nil || nameObj.GetId() != obj.GetId()) {
		obj = nameObj
	}
	obj = c.memberObjectForContext(contextInst, obj)
	keyStr := c.resolveRuntimeMemberKeyString(key)
	if obj == nil || keyStr == "" {
		return llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false), nil
	}

	parentVal, err := c.valueForMemberObject(contextInst, obj)
	if err != nil {
		return llvm.Value{}, fmt.Errorf("dynamicMemberReadValue: failed to get object value: %w", err)
	}
	return c.emitRuntimeGetFieldByKey(parentVal, key, contextInst, memberID), nil
}

// firstOwnerObjectKey returns the first (definition) owner pair of a member
// value. GetObject()/GetKey() return the latest owner, which for a value
// reused by a later assignment is the assignment target, not the object the
// member was originally read from.
// valueIsMemberRead reports whether val is itself a member read, i.e. its word
// comes from indexing an object. A value only receives an owner pair when it is
// written into a field (`obj.f = v`); that does not make the value a read of
// that field, so `target` after `params.info.url = target` still loads its own
// word.
func valueIsMemberRead(val ssa.Value) bool {
	switch val.(type) {
	case *ssa.Call, *ssa.Make:
		return false
	case *ssa.ConstInst:
		return false
	}
	return true
}

// nextProjectionOwner recovers the original Next projection of a loop
// variable placeholder that #5720 folded into a member write placeholder.
// The write relationship (`m[k] = x` attaching x as m's member) overwrites
// the value's owner pair with the assignment target, while the variable
// metadata still carries the loop binding `#<next>.field|key|ok`.
func (c *Compiler) nextProjectionOwner(val ssa.Value) (ssa.Value, ssa.Value, bool) {
	u, ok := val.(*ssa.Undefined)
	if !ok || u == nil || u.GetFunc() == nil {
		return nil, nil, false
	}
	fn := u.GetFunc()
	names := make([]string, 0, len(u.GetAllVariables()))
	for name := range u.GetAllVariables() {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if len(name) < 4 || name[0] != '#' {
			continue
		}
		dot := strings.IndexByte(name, '.')
		if dot <= 1 {
			continue
		}
		suffix := name[dot+1:]
		switch suffix {
		case "key", "field", "ok":
		default:
			continue
		}
		nextID, err := strconv.ParseInt(name[1:dot], 10, 64)
		if err != nil || nextID <= 0 {
			continue
		}
		nextVal, ok := fn.GetValueById(nextID)
		if !ok || nextVal == nil {
			continue
		}
		if inst, ok := nextVal.(ssa.Instruction); ok && inst.IsLazy() {
			if self := inst.Self(); self != nil {
				if materialized, ok := self.(ssa.Value); ok && materialized != nil {
					nextVal = materialized
				}
			}
		}
		if _, ok := nextVal.(*ssa.Next); !ok {
			continue
		}
		return nextVal, ssa.NewConst(suffix), true
	}
	return nil, nil, false
}

func (c *Compiler) firstOwnerObjectKey(val ssa.Value) (ssa.Value, ssa.Value) {
	if val == nil {
		return nil, nil
	}
	if obj, key, ok := c.nextProjectionOwner(val); ok {
		return obj, key
	}
	pairs := val.GetObjectKeyPairs()
	if len(pairs) == 0 {
		return nil, nil
	}
	return pairs[0].Object, pairs[0].Key
}

// memberObjectForContext resolves a foreign object reference (for example a
// callee Phi folded onto the caller's global map value) to this frame's
// parameter/free-value binding carrying the same object.
func (c *Compiler) memberObjectForContext(contextInst ssa.Instruction, obj ssa.Value) ssa.Value {
	if obj == nil {
		return nil
	}
	var fn *ssa.Function
	if contextInst != nil {
		fn = contextInst.GetFunc()
	}
	if fn == nil {
		fn = c.currentFunction()
	}
	if fn == nil {
		return obj
	}
	if alias := c.resolveForeignAliasInFunction(fn, obj); alias != nil {
		return alias
	}
	return obj
}

func (c *Compiler) valueForMemberObject(contextInst ssa.Instruction, obj ssa.Value) (llvm.Value, error) {
	if obj != nil && c.hasValueSlot(obj.GetId()) {
		return c.loadSSAValue(obj.GetId()), nil
	}
	return c.getValue(contextInst, obj.GetId())
}

func (c *Compiler) compileUndefined(inst *ssa.Undefined) error {
	if inst == nil {
		return nil
	}
	// Extern value placeholders (e.g. VULINBOX injected from the compile
	// environment via WithExternValue) carry their real value in
	// Program.ExternInstance; compile them as constants instead of zero.
	if inst.IsExtern() && inst.GetFunc() != nil {
		if prog := inst.GetFunc().GetProgram(); prog != nil && prog.ExternInstance != nil {
			if v, ok := prog.ExternInstance[inst.GetName()]; ok {
				if s, ok := v.(string); ok {
					ptr := c.Builder.CreateGlobalStringPtr(s, fmt.Sprintf("extern_str_%d", inst.GetId()))
					c.cacheValue(inst.GetId(), llvm.ConstPtrToInt(ptr, c.LLVMCtx.Int64Type()))
					return nil
				}
			}
		}
	}
	if inst.GetFunc() != nil && c.currentFunction() != nil && inst.GetFunc() != c.currentFunction() {
		if !c.valueHasLocalDependency(inst.GetFunc(), inst) {
			return nil
		}
	}
	if !inst.IsMember() || !c.hasAssignedMemberCallVariable(inst) {
		if c.shouldReadMemberValueDynamically(inst, inst.GetId()) {
			return nil
		}
		// A range-loop variable is an Undefined placeholder whose body
		// references never see the condition block's binding. Resolve the
		// variable's current value through the scope chain (e.g. a
		// "#<id>.k" member variable whose name part matches "k" in the loop
		// condition scope) so m[k] uses the per-iteration field value.
		if resolved := c.resolveUndefinedScopeValue(inst); resolved != nil {

			val, err := c.getValue(inst, resolved.GetId())
			if err == nil {
				c.cacheValue(inst.GetId(), val)
				return c.maybeEmitMemberSet(inst, inst, inst.GetId())
			}
		}
		return nil
	}
	if c.shouldReadMemberValueDynamically(inst, inst.GetId()) {
		return c.compileDynamicMemberValue(inst, inst)
	}
	return c.compileMemberCall(inst, inst, inst)
}

func (c *Compiler) resolveUndefinedScopeValue(inst *ssa.Undefined) ssa.Value {
	if inst == nil || inst.GetBlock() == nil || inst.GetBlock().ScopeTable == nil {
		return nil
	}
	scope := inst.GetBlock().ScopeTable
	for name := range inst.GetAllVariables() {
		base := name
		if idx := strings.LastIndex(base, "."); idx >= 0 {
			base = base[idx+1:]
		}
		if base == "" {
			continue
		}
		if variable := ssa.ReadVariableFromScopeAndParent(scope, base); variable != nil {
			if value := variable.GetValue(); value != nil && value.GetId() != inst.GetId() {
				return value
			}
		}
	}
	return nil
}

func (c *Compiler) getOrInsertRuntimeGetModule() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeGetModuleSymbol)
	fn := c.Mod.NamedFunction(name)

	retType := c.LLVMCtx.Int64Type()
	i8Ptr := llvm.PointerType(c.LLVMCtx.Int8Type(), 0)
	fnType := llvm.FunctionType(retType, []llvm.Type{i8Ptr}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeGetField() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeGetFieldSymbol)
	fn := c.Mod.NamedFunction(name)

	retType := c.LLVMCtx.Int64Type()
	i8Ptr := llvm.PointerType(c.LLVMCtx.Int8Type(), 0)
	fnType := llvm.FunctionType(retType, []llvm.Type{i8Ptr, i8Ptr}, false)

	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeSetField() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeSetFieldSymbol)
	fn := c.Mod.NamedFunction(name)

	i8Ptr := llvm.PointerType(c.LLVMCtx.Int8Type(), 0)
	fnType := llvm.FunctionType(c.LLVMCtx.VoidType(), []llvm.Type{i8Ptr, i8Ptr, c.LLVMCtx.Int64Type(), c.LLVMCtx.Int64Type()}, false)

	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) getOrInsertRuntimeToCString() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeToCStringSymbol)
	fn := c.Mod.NamedFunction(name)

	i8Ptr := llvm.PointerType(c.LLVMCtx.Int8Type(), 0)
	i64 := c.LLVMCtx.Int64Type()
	// The runtime export takes uintptr (not unsafe.Pointer): integer member
	// keys (m[0], m[i]) must be able to reach the conversion without cgo's
	// unpinned-pointer check rejecting small raw words.
	fnType := llvm.FunctionType(i8Ptr, []llvm.Type{i64}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

// resolveRuntimeMemberKeyString resolves a member key for a runtime field
// read. Next-tuple members are placeholder constants whose SSA name is
// "#<id>.key/field/ok"; the runtime tuple's actual keys are the suffix.
func (c *Compiler) resolveRuntimeMemberKeyString(key ssa.Value) string {
	if key == nil {
		return ""
	}
	name := strings.Trim(key.GetName(), "\"")
	if idx := strings.LastIndex(name, "."); idx >= 0 {
		suffix := name[idx+1:]
		switch suffix {
		case "key", "field", "ok":
			return suffix
		}
	}
	return c.resolveMemberKeyString(key)
}

func (c *Compiler) resolveMemberKeyString(key ssa.Value) string {
	if key == nil {
		return ""
	}
	if cinst, ok := ssa.ToConstInst(key); ok {
		return strings.Trim(cinst.String(), "\"")
	}
	if name := strings.Trim(key.GetName(), "\""); name != "" {
		return name
	}
	if key.GetId() > 0 {
		return fmt.Sprintf("#%d", key.GetId())
	}
	return ""
}

func (c *Compiler) coerceToI8Ptr(val llvm.Value) llvm.Value {
	i8PtrType := llvm.PointerType(c.LLVMCtx.Int8Type(), 0)
	if val.Type().IntTypeWidth() > 0 {
		return c.Builder.CreateIntToPtr(val, i8PtrType, "obj_ptr")
	}
	if val.Type() != i8PtrType {
		return c.Builder.CreateBitCast(val, i8PtrType, "obj_ptr_cast")
	}
	return val
}

func (c *Compiler) coerceToInt64(val llvm.Value) llvm.Value {
	if val.Type().IntTypeWidth() == 64 {
		return val
	}
	if val.Type().IntTypeWidth() > 0 {
		width := val.Type().IntTypeWidth()
		if width == 1 {
			return c.Builder.CreateZExt(val, c.LLVMCtx.Int64Type(), "val_i64")
		}
		if width > 64 {
			return c.Builder.CreateTrunc(val, c.LLVMCtx.Int64Type(), "val_i64")
		}
		return c.Builder.CreateSExt(val, c.LLVMCtx.Int64Type(), "val_i64")
	}
	return c.Builder.CreatePtrToInt(val, c.LLVMCtx.Int64Type(), "ptr_i64")
}

func (c *Compiler) emitRuntimeDropError(ctx llvm.Value, ret llvm.Value) llvm.Value {
	fn, fnType := c.getOrInsertRuntimeDropError()
	objPtr := c.coerceToI8Ptr(ret)
	return c.Builder.CreateCall(fnType, fn, []llvm.Value{ctx, objPtr}, "drop_error")
}

func (c *Compiler) getOrInsertRuntimeDropError() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeDropErrorSymbol)
	fn := c.Mod.NamedFunction(name)
	i8Ptr := llvm.PointerType(c.LLVMCtx.Int8Type(), 0)
	i64 := c.LLVMCtx.Int64Type()
	fnType := llvm.FunctionType(i64, []llvm.Type{i8Ptr, i8Ptr}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) emitRuntimeGetField(objVal llvm.Value, keyStr string, id int64) llvm.Value {
	fn, fnType := c.getOrInsertRuntimeGetField()
	keyPtr := c.Builder.CreateGlobalStringPtr(keyStr, fmt.Sprintf("member_key_%d", id))
	objPtr := c.coerceToI8Ptr(objVal)
	return c.Builder.CreateCall(fnType, fn, []llvm.Value{objPtr, keyPtr}, "member_get")
}

// memberKeyIsStaticString reports whether an SSA member key is a string
// constant (so it can be lowered to a static member_key global).
func (c *Compiler) memberKeyIsStaticString(key ssa.Value) bool {
	if key == nil {
		return false
	}
	_, ok := ssa.ToConstInst(key)
	return ok
}

// memberKeyIsStringConst reports whether the member key is a string constant
// (a method name), as opposed to a numeric index or a dynamic key.
func (c *Compiler) memberKeyIsStringConst(key ssa.Value) bool {
	if key == nil {
		return false
	}
	ci, ok := ssa.ToConstInst(key)
	if !ok {
		return false
	}
	return ci.IsString()
}

// emitRuntimeGetFieldByKey lowers a member read for a possibly dynamic key
// (e.g. m[k] where k is a loop variable). Static string keys use the existing
// global-string path; dynamic keys are converted to a C string at runtime.
func (c *Compiler) emitRuntimeGetFieldByKey(objVal llvm.Value, key ssa.Value, contextInst ssa.Instruction, id int64) llvm.Value {
	if c.memberKeyIsStaticString(key) {
		return c.emitRuntimeGetField(objVal, c.resolveMemberKeyString(key), id)
	}
	if keyVal, err := c.getValue(contextInst, key.GetId()); err == nil && !keyVal.IsNil() && !c.isZeroRuntimeKey(keyVal) {
		toCStrFn, toCStrType := c.getOrInsertRuntimeToCString()
		keyPtr := c.Builder.CreateCall(toCStrType, toCStrFn, []llvm.Value{c.coerceToInt64(keyVal)}, fmt.Sprintf("member_key_ptr_%d", id))
		fn, fnType := c.getOrInsertRuntimeGetField()
		return c.Builder.CreateCall(fnType, fn, []llvm.Value{c.coerceToI8Ptr(objVal), keyPtr}, "member_get")
	}
	// A dynamic key that cannot be resolved at the current use site (e.g. a
	// cross-function front-end artifact) yields zero instead of reading the
	// placeholder SSA name as a real key.
	return llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false)
}

func (c *Compiler) emitRuntimeSetField(objVal llvm.Value, keyStr string, val llvm.Value, ssaVal ssa.Value, id int64) {

	fn, fnType := c.getOrInsertRuntimeSetField()
	keyPtr := c.Builder.CreateGlobalStringPtr(keyStr, fmt.Sprintf("member_key_%d", id))
	objPtr := c.coerceToI8Ptr(objVal)
	intVal := c.coerceToInt64(val)
	flags := uint64(0)
	ssaVal = c.effectiveRuntimeFieldValue(ssaVal)
	if ssaVal != nil && c.ssaValueIsFunction(ssaVal) {
		// A function value stored in a container must be a materialized
		// closure object (shadow handle), not a raw function pointer: the
		// runtime decodes untagged addresses above 1 MiB as C strings, and a
		// later call through the container would either crash or call the
		// wrong target. Materialize the closure so free values travel with it.
		if fn := ssaVal.GetFunc(); fn != nil {
			if ssaFn, ok := c.functionValueForArg(fn, ssaVal.GetId()); ok && ssaFn != nil && !ssaFn.IsExtern() {
				if closure, err := c.materializeCallableClosure(nil, ssaFn); err == nil {
					intVal = c.coerceToInt64(closure)
				}
			}
		}
	} else if ssaVal != nil && c.ssaValueIsPointer(ssaVal, ssaVal.GetFunc()) {
		tag := llvm.ConstInt(c.LLVMCtx.Int64Type(), yakTaggedPointerMask, false)
		intVal = c.Builder.CreateOr(intVal, tag, "yak_set_field_arg_tag")
	}
	if ssaVal != nil {
		if typ := ssaVal.GetType(); typ != nil {
			switch typ.GetTypeKind() {
			case ssa.BooleanTypeKind:
				flags |= abi.FlagFieldBool
			case ssa.StringTypeKind:
				flags |= abi.FlagFieldString
			case ssa.NullTypeKind:
				flags |= abi.FlagFieldNil
			}
		}
		if flags&abi.FlagFieldString == 0 && c.memberTargetFieldTypeKind(ssaVal) == ssa.StringTypeKind {
			flags |= abi.FlagFieldString
		}
	}
	flagVal := llvm.ConstInt(c.LLVMCtx.Int64Type(), flags, false)
	c.Builder.CreateCall(fnType, fn, []llvm.Value{objPtr, keyPtr, intVal, flagVal}, "")
}

func (c *Compiler) getOrInsertRuntimeConcat() (llvm.Value, llvm.Type) {
	name := c.runtimeSymName(abi.RuntimeConcatSymbol)
	fn := c.Mod.NamedFunction(name)
	i8Ptr := llvm.PointerType(c.LLVMCtx.Int8Type(), 0)
	fnType := llvm.FunctionType(i8Ptr, []llvm.Type{i8Ptr, i8Ptr}, false)
	if fn.IsNil() {
		fn = llvm.AddFunction(c.Mod, name, fnType)
	}
	return fn, fnType
}

func (c *Compiler) emitRuntimeConcat(lhs, rhs llvm.Value, name string) llvm.Value {
	fn, fnType := c.getOrInsertRuntimeConcat()
	res := c.Builder.CreateCall(fnType, fn, []llvm.Value{c.coerceToI8Ptr(lhs), c.coerceToI8Ptr(rhs)}, name)
	return c.coerceToInt64(res)
}

// emitRuntimeSetFieldByKey lowers a member write for a possibly dynamic key
// (e.g. extToLanguage[ext] where ext is a loop variable). Static keys use the
// global-string path; dynamic keys are converted to a C string at runtime so
// the placeholder SSA name (e.g. "#55.field") is never written as the key.
func (c *Compiler) emitRuntimeSetFieldByKey(contextInst ssa.Instruction, objVal llvm.Value, key ssa.Value, keyStr string, val llvm.Value, ssaVal ssa.Value, id int64) {
	if key != nil && !c.memberKeyIsStaticString(key) {
		if keyVal, err := c.getValue(contextInst, key.GetId()); err == nil && !keyVal.IsNil() && !c.isZeroRuntimeKey(keyVal) {
			toCStrFn, toCStrType := c.getOrInsertRuntimeToCString()
			keyPtr := c.Builder.CreateCall(toCStrType, toCStrFn, []llvm.Value{c.coerceToInt64(keyVal)}, fmt.Sprintf("member_key_ptr_set_%d", id))
			fn, fnType := c.getOrInsertRuntimeSetField()
			intVal := c.coerceToInt64(val)
			flags := uint64(0)
			ssaVal = c.effectiveRuntimeFieldValue(ssaVal)
			if ssaVal != nil && c.ssaValueIsFunction(ssaVal) {
				if owner := ssaVal.GetFunc(); owner != nil {
					if ssaFn, ok := c.functionValueForArg(owner, ssaVal.GetId()); ok && ssaFn != nil && !ssaFn.IsExtern() {
						if closure, err := c.materializeCallableClosure(contextInst, ssaFn); err == nil {
							intVal = c.coerceToInt64(closure)
						}
					}
				}
			} else if ssaVal != nil && c.ssaValueIsPointer(ssaVal, ssaVal.GetFunc()) {
				tag := llvm.ConstInt(c.LLVMCtx.Int64Type(), yakTaggedPointerMask, false)
				intVal = c.Builder.CreateOr(intVal, tag, "yak_set_field_arg_tag")
			}
			if ssaVal != nil {
				if typ := ssaVal.GetType(); typ != nil {
					switch typ.GetTypeKind() {
					case ssa.BooleanTypeKind:
						flags |= abi.FlagFieldBool
					case ssa.StringTypeKind:
						flags |= abi.FlagFieldString
					case ssa.NullTypeKind:
						flags |= abi.FlagFieldNil
					}
				}
				if flags&abi.FlagFieldString == 0 && c.memberTargetFieldTypeKind(ssaVal) == ssa.StringTypeKind {
					flags |= abi.FlagFieldString
				}
			}
			flagVal := llvm.ConstInt(c.LLVMCtx.Int64Type(), flags, false)
			c.Builder.CreateCall(fnType, fn, []llvm.Value{c.coerceToI8Ptr(objVal), keyPtr, intVal, flagVal}, "")
			return
		}
	}
	if !c.memberKeyIsStaticString(key) {
		// Dynamic key that cannot be resolved: skip the write rather than
		// storing under the placeholder SSA name.
		return
	}
	c.emitRuntimeSetField(objVal, keyStr, val, ssaVal, id)
}

// isZeroRuntimeKey reports whether an SSA member key lowered to a runtime
// value is a compile-time zero. Cross-function references (front-end artifacts)
// resolve to zero constants; passing those to yak_runtime_to_cstring would
// produce a nil C string and a misleading runtime failure.
func (c *Compiler) isZeroRuntimeKey(keyVal llvm.Value) bool {
	if keyVal.IsNil() {
		return true
	}
	return llvmIsZeroValue(keyVal)
}

func (c *Compiler) markInitialMemberValue(id int64) {
	if c == nil || id <= 0 {
		return
	}
	if c.initialMemberValueIDs == nil {
		c.initialMemberValueIDs = make(map[int64]struct{})
	}
	c.initialMemberValueIDs[id] = struct{}{}
}

func (c *Compiler) isInitialMemberValue(id int64) bool {
	if c == nil || id <= 0 || c.initialMemberValueIDs == nil {
		return false
	}
	_, ok := c.initialMemberValueIDs[id]
	return ok
}

func (c *Compiler) isInitializingMemberValue(id int64) bool {
	if c == nil || id <= 0 || c.initializingMemberValueIDs == nil {
		return false
	}
	return c.initializingMemberValueIDs[id] > 0
}

func (c *Compiler) withInitializingMemberValue(id int64, fn func() error) error {
	if fn == nil {
		return nil
	}
	if c == nil || id <= 0 {
		return fn()
	}
	if c.initializingMemberValueIDs == nil {
		c.initializingMemberValueIDs = make(map[int64]int)
	}
	c.initializingMemberValueIDs[id]++
	c.initializingMemberDepth++
	defer func() {
		c.initializingMemberValueIDs[id]--
		if c.initializingMemberValueIDs[id] <= 0 {
			delete(c.initializingMemberValueIDs, id)
		}
		c.initializingMemberDepth--
	}()
	return fn()
}

func (c *Compiler) effectiveRuntimeFieldValue(ssaVal ssa.Value) ssa.Value {
	if sideEffect, ok := ssaVal.(*ssa.SideEffect); ok && sideEffect != nil {
		if actual := c.resolveSideEffectActualValue(sideEffect); actual != nil {
			return actual
		}
	}
	if phi, ok := ssaVal.(*ssa.Phi); ok && phi != nil {
		if hint := c.phiRuntimeFieldValueHint(phi); hint != nil {
			return hint
		}
	}
	return ssaVal
}

func (c *Compiler) phiRuntimeFieldValueHint(phi *ssa.Phi) ssa.Value {
	if phi == nil || phi.GetFunc() == nil {
		return nil
	}
	for _, edgeID := range phi.Edge {
		if edgeID <= 0 {
			continue
		}
		edge, ok := phi.GetFunc().GetValueById(edgeID)
		if !ok || edge == nil {
			continue
		}
		if inst, ok := edge.(ssa.Instruction); ok && inst.IsLazy() {
			if self, ok := inst.Self().(ssa.Value); ok && self != nil {
				edge = self
			}
		}
		if sideEffect, ok := edge.(*ssa.SideEffect); ok && sideEffect != nil {
			if actual := c.resolveSideEffectActualValue(sideEffect); actual != nil {
				edge = actual
			}
		}
		if typ := edge.GetType(); typ != nil {
			switch typ.GetTypeKind() {
			case ssa.StringTypeKind, ssa.BooleanTypeKind:
				return edge
			}
		}
		if constInst, ok := edge.(*ssa.ConstInst); ok && constInst != nil {
			if constInst.IsString() || constInst.IsBoolean() {
				return edge
			}
		}
	}
	return nil
}

func (c *Compiler) memberTargetFieldTypeKind(ssaVal ssa.Value) ssa.TypeKind {
	if ssaVal == nil || !ssaVal.IsMember() || ssaVal.GetObject() == nil {
		return ssa.AnyTypeKind
	}
	objType, ok := ssaVal.GetObject().GetType().(*ssa.ObjectType)
	if !ok || objType == nil || objType.FieldType == nil {
		return ssa.AnyTypeKind
	}
	return objType.FieldType.GetTypeKind()
}

func (c *Compiler) maybeEmitMemberSet(contextInst ssa.Instruction, val ssa.Value, resultID int64) error {
	if val == nil {
		return nil
	}
	initialMemberValue := c.isInitialMemberValue(resultID)
	if initialMemberValue && c.isInitializingMemberValue(resultID) {
		return nil
	}
	if val.IsMember() {
		switch val.(type) {
		case *ssa.ParameterMember, *ssa.Undefined, *ssa.Phi:
			// Phis are loop-carried member *reads* merged from side effects;
			// writing the phi back would overwrite the freshly assigned value
			// with the pre-loop value.
		default:
			obj := val.GetObject()
			key := val.GetKey()
			if obj != nil && key != nil {
				if !c.memberAssignmentObjectAvailable(contextInst, obj) {
					c.queuePendingMemberSet(val, resultID, obj, key, true)
					return c.emitAssignedMemberVariableSets(contextInst, val, resultID)
				}
				objVal, err := c.getValue(contextInst, obj.GetId())
				if err != nil {
					return err
				}
				keyStr := c.resolveMemberKeyString(key)
				if keyStr != "" && c.memberVariableSetEmitted(resultID, obj, keyStr) {
					return c.emitAssignedMemberVariableSets(contextInst, val, resultID)
				}
				if keyStr != "" && !c.shouldSkipOutdatedMemberSet(val, keyStr) {
					llvmVal, err := c.valueForMemberSet(contextInst, val, resultID, false)
					if err != nil {
						return err
					}
					c.emitRuntimeSetFieldByKey(contextInst, objVal, key, keyStr, llvmVal, c.assignedSSAValue(contextInst, resultID), val.GetId())
					c.markMemberVariableSetEmitted(resultID, obj, keyStr)
				}
			}
		}
	}
	return c.emitAssignedMemberVariableSets(contextInst, val, resultID)
}

func (c *Compiler) shouldSkipOutdatedMemberSet(val ssa.Value, keyStr string) bool {
	if val == nil || keyStr == "" || val.GetObject() == nil {
		return false
	}
	switch val.(type) {
	case *ssa.ConstInst, *ssa.Make:
	default:
		return false
	}
	currentID := val.GetId()
	if currentID <= 0 {
		return false
	}
	skip := false
	for _, pair := range ssa.GetMemberPairs(val.GetObject()) {
		key, member := pair.Key, pair.Member
		if key == nil || member == nil || member.GetId() == currentID {
			continue
		}
		if c.resolveMemberKeyString(key) == keyStr && member.GetId() > currentID {
			if c.memberValueOverridesInSameBlock(val, member) {
				skip = true
				break
			}
		}
		continue
	}
	return skip
}

func (c *Compiler) memberValueOverridesInSameBlock(current, candidate ssa.Value) bool {
	currentInst, ok := current.(ssa.Instruction)
	if ok && currentInst != nil && currentInst.IsLazy() {
		currentInst = currentInst.Self()
	}
	if !ok || currentInst == nil || currentInst.GetBlock() == nil {
		return false
	}
	candidateInst, ok := candidate.(ssa.Instruction)
	if !ok || candidateInst == nil {
		return false
	}
	if candidateInst.IsLazy() {
		candidateInst = candidateInst.Self()
	}
	if candidateInst == nil {
		return false
	}
	// A side-effect or merged Phi is the front end's deferred update of a
	// captured/mutated field, not a later literal initializer in the same
	// expression. Treating it as an override drops the initial field write
	// (e.g. `params = {"trace": []}` followed by a call whose exit side effect
	// owns `params.trace`), leaving the runtime field unset.
	switch candidateInst.(type) {
	case *ssa.SideEffect, *ssa.Phi:
		return false
	}
	if candidateInst.GetBlock() == nil {
		return false
	}
	currentBlock := currentInst.GetBlock()
	candidateBlock := candidateInst.GetBlock()
	if currentBlock.GetId() != candidateBlock.GetId() {
		return false
	}
	return instructionIndex(candidateBlock, candidateInst.GetId()) > instructionIndex(currentBlock, currentInst.GetId())
}

func (c *Compiler) shouldReadMemberValueDynamically(val ssa.Value, id int64) bool {
	if val == nil || id <= 0 || c.isInitializingMemberValue(id) || !val.IsMember() {
		return false
	}
	if _, isConst := val.(*ssa.ConstInst); isConst {
		return false
	}
	// A value produced by an instruction that computes a word is not a member
	// read, even when the front end also recorded it as a field of some object.
	// `params.info.url = target` adds an owner pair to the `target` value; a
	// later read of `target` must load that word, not re-read the field (which
	// is still empty at that point).
	if !valueIsMemberRead(val) {
		return false
	}
	if current := c.currentFunction(); current != nil && val.GetFunc() != nil && val.GetFunc() != current {
		return false
	}

	// A function value stored as an object member is a closure/function pointer,
	// not a dynamic field read: materialize it directly instead of reading the
	// member back through the object.
	if ssaFn, ok := ssa.ToFunction(val); ok && ssaFn != nil {
		return false
	}
	// A value whose latest owner object lives in another function is a shared
	// definition (e.g. a constant reused by two object literals), not a member
	// read of the current function's object. Reading it through that foreign
	// object would compile a call into the other function (infinite recursion
	// for self-referential factories).
	if current := c.currentFunction(); current != nil {
		if obj := val.GetObject(); obj != nil && obj.GetFunc() != nil && obj.GetFunc() != current {
			if c.resolveForeignAliasInFunction(current, obj) == nil {
				return false
			}
		}
	}

	if current := c.currentFunction(); current != nil {
		if obj, _ := c.firstOwnerObjectKey(val); obj != nil && obj.GetFunc() != nil && obj.GetFunc() != current {
			if c.resolveForeignAliasInFunction(current, obj) == nil {
				return false
			}
		}
	}
	switch val.(type) {
	case *ssa.Parameter, *ssa.ParameterMember, *ssa.SideEffect, *ssa.Phi, *ssa.Make:
		// A Make's word is the object it just allocated. Re-reading it through
		// a parent field overwrites that slot with the field's current word,
		// which is still empty while the literal's own elements are stored.
		return false
	case *ssa.Undefined:
		obj, key := c.firstOwnerObjectKey(val)
		return !val.IsExtern() && obj != nil && key != nil
	}
	obj, key := c.firstOwnerObjectKey(val)
	return obj != nil && key != nil
}

func (c *Compiler) assignedSSAValue(contextInst ssa.Instruction, resultID int64) ssa.Value {
	var fn *ssa.Function
	if contextInst != nil {
		fn = contextInst.GetFunc()
	} else {
		fn = c.currentFunction()
	}
	if fn == nil {
		return nil
	}
	got, ok := fn.GetValueById(resultID)
	if !ok || got == nil {
		return nil
	}
	assigned, _ := got.(ssa.Value)
	return assigned
}

func (c *Compiler) hasAssignedMemberCallVariable(val ssa.Value) bool {
	if val == nil {
		return false
	}
	for _, variable := range val.GetAllVariables() {
		if variable != nil && variable.IsMemberCall() {
			return true
		}
	}
	return false
}

func (c *Compiler) emitAssignedMemberVariableSets(contextInst ssa.Instruction, val ssa.Value, resultID int64) error {
	if val == nil || resultID <= 0 {
		return nil
	}
	vars := val.GetAllVariables()
	if len(vars) == 0 {
		return nil
	}
	names := make([]string, 0, len(vars))
	for name := range vars {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := c.emitAssignedMemberVariableSet(contextInst, val, resultID, vars[name]); err != nil {
			return err
		}
	}
	return nil
}

func (c *Compiler) emitAssignedMemberVariableSet(contextInst ssa.Instruction, val ssa.Value, resultID int64, variable *ssa.Variable) error {
	if variable == nil || !variable.IsMemberCall() {
		return nil
	}
	// Loop-carried phis are member *reads* merged from side effects; their
	// member-call variables must not be re-written at every merge point.
	if _, isPhi := val.(*ssa.Phi); isPhi {
		return nil
	}
	if _, isUndef := val.(*ssa.Undefined); isUndef && contextInst != nil && contextInst.GetBlock() != nil {
		if scopeBlock := ssa.GetBlockByScope(variable.GetScope()); scopeBlock != nil && scopeBlock.GetId() != contextInst.GetBlock().GetId() {
			// The folded write belongs to the block that owns the assignment's
			// scope; emit it there (see emitFoldedMemberWritesForBlock), not at
			// an unrelated use site that happens to resolve the placeholder.
			return nil
		}
	}
	obj, key := variable.GetMemberCall()
	if obj == nil || key == nil {
		return nil
	}
	if !c.memberAssignmentValueExists(contextInst, obj) {
		return nil
	}
	keyStr := c.resolveMemberKeyString(key)
	if keyStr == "" {
		return nil
	}
	// An Undefined value with member-call variables is a write placeholder
	// (e.g. a computed value assigned to captured members): its variables
	// are the writes, and the direct maybeEmitMemberSet path skips Undefined,
	// so sameMemberTarget must not suppress them.
	if _, isUndef := val.(*ssa.Undefined); !isUndef && c.sameMemberTarget(val, obj, keyStr) {
		return nil
	}
	if !c.memberAssignmentObjectAvailable(contextInst, obj) {
		c.queuePendingMemberSet(val, resultID, obj, key, false)
		return nil
	}
	if c.memberVariableSetEmitted(resultID, obj, keyStr) {
		return nil
	}
	objectWasStored := c.isSSAValueStored(obj.GetId())
	objVal, err := c.getValue(contextInst, obj.GetId())
	if err != nil {
		return err
	}
	emitSet := func() error {
		currentObjVal := objVal
		if c.isSSAValueStored(obj.GetId()) {
			currentObjVal = c.loadSSAValue(obj.GetId())
		}
		llvmVal, err := c.valueForMemberSet(contextInst, val, resultID, true)
		if err != nil {
			return err
		}
		// Mark before emitting: resolving a self-referential key (m[x]=x after
		// the value folded into the member placeholder) re-enters member-set
		// emission through maybeEmitMemberSet.
		c.markMemberVariableSetEmitted(resultID, obj, keyStr)
		c.emitRuntimeSetFieldByKey(contextInst, currentObjVal, key, keyStr, llvmVal, c.assignedSSAValue(contextInst, resultID), resultID)
		return nil
	}
	if !objectWasStored && c.isSSAValueStored(obj.GetId()) {
		if objInst, ok := obj.(ssa.Instruction); ok && objInst != nil {
			return c.withInstructionInsertPoint(objInst, emitSet)
		}
	}
	return emitSet()
}

// buildFoldedMemberWrites indexes #5720 folded placeholder writes by the
// SSA block that owns the assignment's member-call variable scope.
func (c *Compiler) buildFoldedMemberWrites(fn *ssa.Function) {
	if c == nil || c.function == nil || fn == nil {
		return
	}
	c.function.foldedMemberWrites = make(map[int64][]foldedMemberWrite)
	c.function.foldedMemberWritesDone = true
	for _, blockID := range collectFunctionBlockIDs(fn) {
		val, ok := fn.GetValueById(blockID)
		if !ok {
			continue
		}
		block, ok := ssa.ToBasicBlock(val)
		if !ok || block == nil {
			continue
		}
		ids := append([]int64(nil), block.Insts...)
		ids = append(ids, block.Phis...)
		seen := make(map[string]struct{})
		for _, instID := range ids {
			instVal, ok := fn.GetValueById(instID)
			if !ok || instVal == nil {
				continue
			}
			inst := instVal
			if instr, ok := inst.(ssa.Instruction); ok && instr.IsLazy() {
				if self := instr.Self(); self != nil {
					if materialized, ok := self.(ssa.Value); ok && materialized != nil {
						inst = materialized
					}
				}
			}
			valObj, ok := inst.(ssa.Value)
			if !ok {
				continue
			}
			u, ok := valObj.(*ssa.Undefined)
			if !ok || u == nil {
				continue
			}
			for _, variable := range u.GetAllVariables() {
				if variable == nil || !variable.IsMemberCall() {
					continue
				}
				scopeBlock := ssa.GetBlockByScope(variable.GetScope())
				if scopeBlock == nil || scopeBlock.GetId() <= 0 {
					continue
				}
				if scopeBlock.GetFunc() != nil && fn.GetId() != 0 && scopeBlock.GetFunc().GetId() != fn.GetId() {
					continue
				}
				key := fmt.Sprintf("%d:%d:%s", u.GetId(), scopeBlock.GetId(), variable.GetName())
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				targetID := scopeBlock.GetId()
				c.function.foldedMemberWrites[targetID] = append(c.function.foldedMemberWrites[targetID], foldedMemberWrite{
					value:    u,
					resultID: u.GetId(),
					variable: variable,
				})
			}
		}
	}
	for _, writes := range c.function.foldedMemberWrites {
		sort.SliceStable(writes, func(i, j int) bool {
			if writes[i].resultID != writes[j].resultID {
				return writes[i].resultID < writes[j].resultID
			}
			return writes[i].variable.GetName() < writes[j].variable.GetName()
		})
	}
}

// emitFoldedMemberWritesForBlock flushes folded loop-variable member writes
// in the block that actually executes the assignment.
func (c *Compiler) emitFoldedMemberWritesForBlock(fn *ssa.Function, blockID int64, contextInst ssa.Instruction) error {
	if c == nil || c.function == nil || fn == nil || blockID <= 0 {
		return nil
	}
	if !c.function.foldedMemberWritesDone {
		c.buildFoldedMemberWrites(fn)
	}
	writes := c.function.foldedMemberWrites[blockID]
	if len(writes) == 0 {
		return nil
	}
	for _, write := range writes {
		if err := c.emitAssignedMemberVariableSet(contextInst, write.value, write.resultID, write.variable); err != nil {
			return err
		}
	}
	return nil
}

func (c *Compiler) finishConstValue(inst *ssa.ConstInst, resultID int64) error {
	if inst == nil {
		return nil
	}
	if err := c.maybeEmitMemberSet(inst, inst, resultID); err != nil {
		return err
	}
	return c.emitMemberVariableSetsForCompiledKey(inst, inst)
}

func (c *Compiler) emitMemberVariableSetsForCompiledKey(contextInst ssa.Instruction, key ssa.Value) error {
	if c == nil || key == nil || key.GetId() <= 0 {
		return nil
	}
	return c.flushPendingMemberSets(contextInst, nil, key)
}

func (c *Compiler) emitMemberVariableSetsForCompiledObject(contextInst ssa.Instruction, obj ssa.Value) error {
	if c == nil || obj == nil || obj.GetId() <= 0 {
		return nil
	}
	return c.flushPendingMemberSets(contextInst, obj, nil)
}

func (c *Compiler) emitDirectMemberValueSetIfReady(contextInst ssa.Instruction, source ssa.Value, resultID int64) bool {
	if source == nil || resultID <= 0 || !source.IsMember() || source.GetObject() == nil || source.GetKey() == nil {
		return false
	}
	obj := source.GetObject()
	keyStr := c.resolveMemberKeyString(source.GetKey())
	if keyStr == "" || c.memberVariableSetEmitted(resultID, obj, keyStr) {
		return false
	}
	if !c.memberAssignmentObjectAvailable(contextInst, obj) {
		return false
	}
	objVal, ok := c.getCachedValue(contextInst, obj.GetId())
	if !ok || objVal.IsNil() {
		if c.isSSAValueStored(obj.GetId()) || c.hasValueSlot(obj.GetId()) {
			objVal = c.loadSSAValue(obj.GetId())
		}
	}
	if objVal.IsNil() {
		return false
	}
	llvmVal, err := c.valueForMemberSet(contextInst, source, resultID, false)
	if err != nil || llvmVal.IsNil() {
		return false
	}
	c.emitRuntimeSetFieldByKey(contextInst, objVal, source.GetKey(), keyStr, llvmVal, source, resultID)
	c.markMemberVariableSetEmitted(resultID, obj, keyStr)
	return true
}

func (c *Compiler) valueAvailableAtInstruction(value ssa.Value, contextInst ssa.Instruction) bool {
	if value == nil {
		return false
	}
	if _, ok := c.getCachedValue(contextInst, value.GetId()); ok {
		return true
	}
	if contextInst == nil && c.hasValueSlot(value.GetId()) {
		return true
	}
	if phi, ok := value.(*ssa.Phi); ok && phi != nil && contextInst != nil && contextInst.GetBlock() != nil {
		if c.hasValueSlot(value.GetId()) {
			if phi.GetBlock() == nil {
				return true
			}
			return c.blockDominates(contextInst.GetFunc(), phi.GetBlock().GetId(), contextInst.GetBlock().GetId())
		}
	}
	valueInst, ok := value.(ssa.Instruction)
	if !ok || valueInst == nil {
		return true
	}
	if contextInst == nil || valueInst.GetBlock() == nil || contextInst.GetBlock() == nil {
		return false
	}
	if valueInst.GetBlock().GetId() != contextInst.GetBlock().GetId() {
		return c.blockDominates(contextInst.GetFunc(), valueInst.GetBlock().GetId(), contextInst.GetBlock().GetId())
	}
	return instructionIndex(valueInst.GetBlock(), valueInst.GetId()) <= instructionIndex(contextInst.GetBlock(), contextInst.GetId())
}

func (c *Compiler) queuePendingMemberSet(source ssa.Value, resultID int64, obj, key ssa.Value, direct bool) {
	if c == nil || c.function == nil || source == nil || resultID <= 0 || obj == nil || key == nil {
		return
	}
	// Loop-carried member phis are reads merged by the front end, not writes
	// to queue: flushing them writes stale/uninitialized keys into the map.
	if phi, ok := source.(*ssa.Phi); ok && phi != nil && c.phiMemberIsLoopCarriedMapRead(phi) {
		return
	}
	keyStr := c.resolveMemberKeyString(key)
	if keyStr == "" {
		return
	}
	pendingKey := c.memberVariableSetKey(resultID, obj, keyStr)
	if _, ok := c.function.pendingMemberSets[pendingKey]; !ok {
		c.function.pendingMemberSetKeys = append(c.function.pendingMemberSetKeys, pendingKey)
	}
	c.function.pendingMemberSets[pendingKey] = pendingMemberSet{
		source:   source,
		resultID: resultID,
		obj:      obj,
		key:      key,
		direct:   direct,
	}
}

func (c *Compiler) flushPendingMemberSets(contextInst ssa.Instruction, obj, key ssa.Value) error {
	if c == nil || c.function == nil || len(c.function.pendingMemberSets) == 0 {
		return nil
	}
	for _, pendingKey := range append([]string{}, c.function.pendingMemberSetKeys...) {
		pending, ok := c.function.pendingMemberSets[pendingKey]
		if !ok {
			continue
		}
		if obj != nil && (pending.obj == nil || pending.obj.GetId() != obj.GetId()) {
			continue
		}
		pendingKeyStr := c.resolveMemberKeyString(pending.key)
		if key != nil && (pending.key == nil || pendingKeyStr != c.resolveMemberKeyString(key)) {
			continue
		}
		if !c.pendingMemberSetInContext(pending, contextInst) {
			continue
		}
		if !c.valueAvailableAtInstruction(pending.source, contextInst) {
			continue
		}
		var emitted bool
		if pending.direct {
			emitted = c.emitDirectMemberValueSetIfReady(contextInst, pending.source, pending.resultID)
		} else {
			emitted = c.emitMemberVariableSetIfReady(contextInst, pending.source, pending.resultID, pending.obj, pending.key)
		}
		if emitted {
			delete(c.function.pendingMemberSets, pendingKey)
		}
	}
	return nil
}

func (c *Compiler) pendingMemberSetInContext(pending pendingMemberSet, contextInst ssa.Instruction) bool {
	if contextInst == nil {
		return true
	}
	fn := contextInst.GetFunc()
	if fn == nil {
		return true
	}
	for _, value := range []ssa.Value{pending.source, pending.obj, pending.key} {
		if value == nil {
			continue
		}
		if valueFn := value.GetFunc(); valueFn != nil && valueFn != fn {
			return false
		}
	}
	return true
}

func instructionIndex(block *ssa.BasicBlock, id int64) int {
	if block == nil {
		return -1
	}
	for index, instID := range block.Insts {
		if instID == id {
			return index
		}
	}
	return -1
}

func (c *Compiler) emitMemberVariableSetIfReady(contextInst ssa.Instruction, source ssa.Value, resultID int64, obj, key ssa.Value) bool {
	if source == nil || resultID <= 0 || obj == nil || key == nil {
		return false
	}
	if !c.memberAssignmentObjectAvailable(contextInst, obj) {
		return false
	}
	keyStr := c.resolveMemberKeyString(key)
	if keyStr == "" || c.sameMemberTarget(source, obj, keyStr) {
		return false
	}
	if c.memberVariableSetEmitted(resultID, obj, keyStr) {
		return false
	}

	objVal, ok := c.getCachedValue(contextInst, obj.GetId())
	if !ok || objVal.IsNil() {
		if c.isSSAValueStored(obj.GetId()) || c.hasValueSlot(obj.GetId()) {
			objVal = c.loadSSAValue(obj.GetId())
		}
	}
	if objVal.IsNil() {
		return false
	}
	llvmVal, err := c.valueForMemberSet(contextInst, source, resultID, true)
	if err != nil || llvmVal.IsNil() {
		return false
	}
	if c.memberVariableSetEmitted(resultID, obj, keyStr) {
		return true
	}
	c.emitRuntimeSetFieldByKey(contextInst, objVal, source.GetKey(), keyStr, llvmVal, c.assignedSSAValue(contextInst, resultID), resultID)
	c.markMemberVariableSetEmitted(resultID, obj, keyStr)
	return true
}

func (c *Compiler) valueForMemberSet(contextInst ssa.Instruction, source ssa.Value, resultID int64, dynamicMemberRead bool) (llvm.Value, error) {
	if source != nil {
		// Assignment placeholders keep the original member's owner and point
		// at the assigned value. Read that value; reading the placeholder
		// would fetch the slot being written.
		if u, ok := source.(*ssa.Undefined); ok && u != nil {
			if ref := u.GetReference(); ref != nil && ref.GetId() != u.GetId() {
				return c.getValue(contextInst, ref.GetId())
			}
		}
		if _, isConst := source.(*ssa.ConstInst); isConst {
			return c.finishGetValue(contextInst, resultID)
		}
		if phi, ok := source.(*ssa.Phi); ok && c.hasValueSlot(resultID) {
			// A member phi assigned to another object reads its field from the
			// original container (e.g. `result["file_count"] = params.file_count`).
			// resolvePhi skips its predecessor stores, so this path must use the
			// same use-site container read as getValue instead of loading an
			// uninitialised phi slot.
			if sameFunctionAsContext(contextInst, phi) && c.memberPhiReadsContainer(phi) {
				if val, err := c.dynamicMemberReadValue(contextInst, phi, resultID); err == nil && !val.IsNil() {
					c.storeSSAValue(resultID, val)
					return val, nil
				}
			}
			return c.loadSSAValue(resultID), nil
		}
		// A closure value stored as a field is a function pointer, not a field
		// read. Materialize it through getValue; the dynamic member path would
		// leave the slot unmaterialized.
		if _, isFn := ssa.ToFunction(source); isFn {
			return c.getValue(contextInst, source.GetId())
		}
		if dynamicMemberRead {
			if memberSource := c.memberSourceForMemberSetDynamicRead(source); memberSource != nil {
				return c.dynamicMemberReadValue(contextInst, memberSource, resultID)
			}
		}
		if c.shouldReadInitialMemberValueForMemberSet(source) {
			// The field was already stored from the value's own word. Reading it
			// back and storing that result replaces the word: a bool 0 read back
			// through the runtime becomes true.
			if c.hasValueSlot(resultID) {
				return c.loadSSAValue(resultID), nil
			}
			return c.dynamicMemberReadValue(contextInst, source, resultID)
		}
		// The value to store is the source's own word. The result slot is not
		// materialized when the source is a closure parameter read from the
		// enclosing frame, so compile the source instead of probing the slot.
		if source.GetId() != resultID && c.canReadSourceDirectly(source) {
			return c.getValue(contextInst, source.GetId())
		}
	}
	return c.finishGetValue(contextInst, resultID)
}

// canReadSourceDirectly reports whether the source value's own word is the
// word to store. Member reads and phis keep their dedicated lowering because
// reading them back through the object is what makes updates visible.
func (c *Compiler) canReadSourceDirectly(source ssa.Value) bool {
	if source == nil {
		return false
	}
	switch source.(type) {
	case *ssa.Phi, *ssa.ParameterMember, *ssa.Undefined, *ssa.SideEffect:
		return false
	}
	return true
}

func (c *Compiler) shouldReadInitialMemberValueForMemberSet(source ssa.Value) bool {
	if _, isMake := source.(*ssa.Make); isMake {
		return false
	}
	return source != nil &&
		source.IsMember() &&
		source.GetObject() != nil &&
		source.GetKey() != nil &&
		c.isInitialMemberValue(source.GetId()) &&
		!c.isInitializingMemberValue(source.GetId()) &&
		c.initialMemberValueObjectInCurrentFunction(source) &&
		!c.initialMemberValueIsFunction(source)
}

// A function value stored as an object member is a closure/function pointer;
// syncing its member variables must not re-read it through the object.
func (c *Compiler) initialMemberValueIsFunction(source ssa.Value) bool {
	if source == nil {
		return false
	}
	_, ok := ssa.ToFunction(source)
	return ok
}

// A shared initial member value whose latest owner object lives in another
// function must not be re-read through that foreign object: the value was
// already materialized at its definition site (e.g. a constant reused by two
// object literals), and reading it back would compile a call into the other
// function.
func (c *Compiler) initialMemberValueObjectInCurrentFunction(source ssa.Value) bool {
	if source == nil || source.GetObject() == nil {
		return true
	}
	current := c.currentFunction()
	if current == nil {
		return true
	}
	objFn := source.GetObject().GetFunc()
	return objFn == nil || objFn == current
}

func (c *Compiler) memberSourceForMemberSetDynamicRead(source ssa.Value) ssa.Value {
	if source == nil {
		return nil
	}
	if _, isConst := source.(*ssa.ConstInst); isConst {
		return nil
	}
	memberSource := c.effectiveRuntimeFieldValue(source)
	if memberSource == nil || memberSource.GetId() <= 0 || c.isInitializingMemberValue(memberSource.GetId()) {
		return nil
	}
	if !c.shouldReadMemberValueDynamically(memberSource, memberSource.GetId()) {
		return nil
	}
	return memberSource
}

func (c *Compiler) memberVariableSetKey(resultID int64, obj ssa.Value, keyStr string) string {
	objID := int64(0)
	if obj != nil {
		objID = obj.GetId()
	}
	return fmt.Sprintf("%d:%d:%s", resultID, objID, keyStr)
}

func (c *Compiler) memberVariableSetEmitted(resultID int64, obj ssa.Value, keyStr string) bool {
	if c == nil || resultID <= 0 || obj == nil || keyStr == "" {
		return false
	}
	if c.emittedMemberVariableSets == nil {
		return false
	}
	_, ok := c.emittedMemberVariableSets[c.memberVariableSetKey(resultID, obj, keyStr)]
	return ok
}

func (c *Compiler) markMemberVariableSetEmitted(resultID int64, obj ssa.Value, keyStr string) {
	if c == nil || resultID <= 0 || obj == nil || keyStr == "" {
		return
	}
	if c.emittedMemberVariableSets == nil {
		c.emittedMemberVariableSets = make(map[string]struct{})
	}
	c.emittedMemberVariableSets[c.memberVariableSetKey(resultID, obj, keyStr)] = struct{}{}
}

// memberDynamicReadReady reports whether a member read at contextInst is
// dominated by the member's object and key. Default member placeholders are
// parked on the object's block even when the key is created later
// (result[kv[0]] inside a loop). Reading them at the placeholder evaluates
// the key early and indexes a value that does not exist yet.
func (c *Compiler) memberDynamicReadReady(contextInst ssa.Instruction, member ssa.Value) bool {
	if c == nil || contextInst == nil || contextInst.GetBlock() == nil || member == nil || !member.IsMember() {
		return true
	}
	fn := contextInst.GetFunc()
	obj, key := c.firstOwnerObjectKey(member)
	if nameObj := c.memberObjectFromValueName(member); nameObj != nil && (obj == nil || nameObj.GetId() != obj.GetId()) {
		obj = nameObj
	}
	obj = c.memberObjectForContext(contextInst, obj)
	if c.memberValueAvailableAt(fn, contextInst, obj) && c.memberValueAvailableAt(fn, contextInst, key) {
		return true
	}
	// A phi edge is materialized at the end of its predecessor block, not in
	// the phi's own block. When the edge value is defined in that predecessor
	// (the `config, err = ssa.NewConfig()` unpack inside the branch), the read
	// is available at the emit point even though the phi block is not
	// dominated by the definition.
	if c.function != nil && c.function.activeBlockID > 0 {
		activeID := c.function.activeBlockID
		return c.memberValueAvailableAtBlock(fn, activeID, obj) && c.memberValueAvailableAtBlock(fn, activeID, key)
	}
	return false
}

// isTupleElementPlaceholder reports whether an Undefined member placeholder is
// a multi-return unpack element: its first owner must be the producing call and
// its first key must be that call's numeric result index.
func (c *Compiler) isTupleElementPlaceholder(u *ssa.Undefined) bool {
	if c == nil || u == nil || !u.IsMember() {
		return false
	}
	obj, key := c.firstOwnerObjectKey(u)
	if obj == nil || key == nil {
		return false
	}
	if _, isCall := obj.(*ssa.Call); !isCall {
		return false
	}
	index := c.resolveMemberKeyString(key)
	if index == "" {
		return false
	}
	for _, r := range index {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// memberValueAvailableAtBlock reports whether val is available at the end of
// blockID. It is the block-positional form of memberValueAvailableAt.
func (c *Compiler) memberValueAvailableAtBlock(fn *ssa.Function, blockID int64, val ssa.Value) bool {
	if val == nil || blockID <= 0 {
		return true
	}
	switch val.(type) {
	case *ssa.ConstInst, *ssa.Parameter, *ssa.ParameterMember:
		return true
	}
	if _, ok := ssa.ToExternLib(val); ok {
		return true
	}
	inst, ok := val.(ssa.Instruction)
	if !ok || inst == nil || inst.GetBlock() == nil {
		return true
	}
	if inst.GetBlock().GetId() == blockID {
		return true
	}
	if fn == nil {
		return false
	}
	return c.blockDominates(fn, inst.GetBlock().GetId(), blockID)
}

func (c *Compiler) memberValueAvailableAt(fn *ssa.Function, contextInst ssa.Instruction, val ssa.Value) bool {
	if val == nil || contextInst == nil || contextInst.GetBlock() == nil {
		return true
	}
	switch val.(type) {
	case *ssa.ConstInst, *ssa.Parameter, *ssa.ParameterMember:
		return true
	}
	if _, ok := ssa.ToExternLib(val); ok {
		return true
	}
	inst, ok := val.(ssa.Instruction)
	if !ok || inst == nil || inst.GetBlock() == nil {
		return true
	}
	if inst.GetBlock().GetId() == contextInst.GetBlock().GetId() {
		return true
	}
	if fn == nil {
		fn = contextInst.GetFunc()
	}
	return c.blockDominates(fn, inst.GetBlock().GetId(), contextInst.GetBlock().GetId())
}

func (c *Compiler) memberAssignmentObjectAvailable(contextInst ssa.Instruction, obj ssa.Value) bool {
	if obj == nil {
		return false
	}
	if !c.memberAssignmentValueExists(contextInst, obj) {
		return false
	}
	var fn *ssa.Function
	if contextInst != nil {
		fn = contextInst.GetFunc()
	} else {
		fn = c.currentFunction()
	}
	if fn == nil {
		return true
	}
	switch obj.(type) {
	case *ssa.Parameter, *ssa.ParameterMember:
		return obj.GetFunc() == fn
	}
	objInst, ok := obj.(ssa.Instruction)
	if !ok || objInst == nil || contextInst == nil || objInst.GetBlock() == nil || contextInst.GetBlock() == nil {
		return false
	}
	if objInst.GetBlock().GetId() != contextInst.GetBlock().GetId() {
		return c.blockDominates(fn, objInst.GetBlock().GetId(), contextInst.GetBlock().GetId())
	}
	return instructionIndex(objInst.GetBlock(), objInst.GetId()) <= instructionIndex(contextInst.GetBlock(), contextInst.GetId())
}

func (c *Compiler) memberAssignmentValueExists(contextInst ssa.Instruction, val ssa.Value) bool {
	if val == nil || val.GetId() <= 0 {
		return false
	}
	var fn *ssa.Function
	if contextInst != nil {
		fn = contextInst.GetFunc()
	} else {
		fn = c.currentFunction()
	}
	if fn == nil {
		return true
	}
	_, ok := fn.GetValueById(val.GetId())
	return ok
}

func (c *Compiler) blockDominates(fn *ssa.Function, dominatorID, blockID int64) bool {
	if fn == nil || dominatorID <= 0 || blockID <= 0 {
		return false
	}
	if dominatorID == blockID || dominatorID == fn.EnterBlock {
		return true
	}

	blockIDs := collectFunctionBlockIDs(fn)
	if len(blockIDs) == 0 {
		return false
	}
	all := make(map[int64]struct{}, len(blockIDs))
	for _, id := range blockIDs {
		all[id] = struct{}{}
	}
	if _, ok := all[dominatorID]; !ok {
		return false
	}
	if _, ok := all[blockID]; !ok {
		return false
	}

	doms := make(map[int64]map[int64]struct{}, len(blockIDs))
	for _, id := range blockIDs {
		if id == fn.EnterBlock {
			doms[id] = map[int64]struct{}{id: {}}
			continue
		}
		doms[id] = cloneIDSet(all)
	}

	changed := true
	for changed {
		changed = false
		for _, id := range blockIDs {
			if id == fn.EnterBlock {
				continue
			}
			preds := predecessorBlockIDs(fn, id)
			if len(preds) == 0 {
				preds = blockPreds(fn, id)
			}
			next := cloneIDSet(all)
			seenPred := false
			for _, predID := range preds {
				predDom, ok := doms[predID]
				if !ok {
					continue
				}
				if !seenPred {
					next = cloneIDSet(predDom)
					seenPred = true
				} else {
					next = intersectIDSets(next, predDom)
				}
			}
			if !seenPred {
				next = map[int64]struct{}{}
			}
			next[id] = struct{}{}
			if !sameIDSet(doms[id], next) {
				doms[id] = next
				changed = true
			}
		}
	}
	_, ok := doms[blockID][dominatorID]
	return ok
}

func blockPreds(fn *ssa.Function, blockID int64) []int64 {
	if fn == nil || blockID <= 0 {
		return nil
	}
	blockVal, ok := fn.GetValueById(blockID)
	if !ok || blockVal == nil {
		return nil
	}
	block, ok := ssa.ToBasicBlock(blockVal)
	if !ok || block == nil {
		return nil
	}
	return append([]int64{}, block.Preds...)
}

func cloneIDSet(in map[int64]struct{}) map[int64]struct{} {
	out := make(map[int64]struct{}, len(in))
	for id := range in {
		out[id] = struct{}{}
	}
	return out
}

func intersectIDSets(left, right map[int64]struct{}) map[int64]struct{} {
	out := make(map[int64]struct{}, len(left))
	for id := range left {
		if _, ok := right[id]; ok {
			out[id] = struct{}{}
		}
	}
	return out
}

func sameIDSet(left, right map[int64]struct{}) bool {
	if len(left) != len(right) {
		return false
	}
	for id := range left {
		if _, ok := right[id]; !ok {
			return false
		}
	}
	return true
}

func (c *Compiler) withInstructionInsertPoint(inst ssa.Instruction, fn func() error) error {
	if c == nil || inst == nil || inst.GetBlock() == nil || fn == nil {
		return nil
	}
	targetBB, ok := c.Blocks[inst.GetBlock().GetId()]
	if !ok || targetBB.IsNil() {
		return fn()
	}
	restoreBB := c.restoreInsertBlock(nil)
	prevActive := int64(0)
	if c.function != nil {
		prevActive = c.function.activeBlockID
		c.function.activeBlockID = inst.GetBlock().GetId()
	}
	c.setInsertPointBeforeTerminator(targetBB)
	err := fn()
	if !restoreBB.IsNil() {
		c.restoreInsertPoint(restoreBB)
	}
	if c.function != nil {
		c.function.activeBlockID = prevActive
	}
	return err
}

func (c *Compiler) sameMemberTarget(val ssa.Value, obj ssa.Value, keyStr string) bool {
	if val == nil || obj == nil || keyStr == "" || !val.IsMember() || val.GetObject() == nil {
		return false
	}
	return val.GetObject().GetId() == obj.GetId() && c.memberKeyText(val.GetKey()) == keyStr
}

// memberKeyText is the runtime key of a member, using the constant's own
// text. ConstInst.GetName() is empty for string literal keys, so comparing
// through GetName() treats the key as a different member and re-writes the
// field with a value read back from it.
func (c *Compiler) memberKeyText(key ssa.Value) string {
	if key == nil {
		return ""
	}
	if cinst, ok := ssa.ToConstInst(key); ok {
		return strings.Trim(cinst.String(), "\"")
	}
	return strings.Trim(key.GetName(), "\"")
}

func (c *Compiler) emitInitialMakeMemberAssignments(inst *ssa.Make, objVal llvm.Value) error {
	if inst == nil || objVal.IsNil() {
		return nil
	}

	seen := make(map[string]struct{})
	makeBB := c.restoreInsertBlock(inst)
	makeIndex := -1
	if inst.GetBlock() != nil {
		for i, id := range inst.GetBlock().Insts {
			if id == inst.GetId() {
				makeIndex = i
				break
			}
		}
	}
	var emitErr error
	for _, pair := range ssa.GetMemberPairs(inst) {
		key, member := pair.Key, pair.Member
		if key == nil || member == nil || member.GetId() <= 0 || member.GetId() == inst.GetId() {
			continue
		}
		source, isInitial := c.initialMakeMemberSource(key, member, inst.GetId())
		if !isInitial {
			continue
		}
		memberInst, memberIsInst := member.(ssa.Instruction)
		if memberIsInst && memberInst.GetBlock() != nil && inst.GetBlock() != nil {
			if memberInst.GetBlock().GetId() != inst.GetBlock().GetId() {
				// A value defined in a dominating block is already materialized
				// when the literal is built, so it can be copied into the field.
				// Only a definition in an unrelated block (a sibling branch or a
				// later block) must be left to its own use site.
				if fn := inst.GetFunc(); fn == nil || !c.blockDominates(fn, memberInst.GetBlock().GetId(), inst.GetBlock().GetId()) {
					continue
				}
			}
			if makeIndex >= 0 {
				if idx := instructionIndex(memberInst.GetBlock(), memberInst.GetId()); idx > makeIndex {
					continue
				}
			}
		}
		if keyInst, keyIsInst := key.(ssa.Instruction); keyIsInst && keyInst.GetBlock() != nil && inst.GetBlock() != nil {
			if keyInst.GetBlock().GetId() != inst.GetBlock().GetId() {
				continue
			}
			// Constant literal keys (slice/array indices) are always valid
			// initial members even when they appear after the Make.
			if _, isConst := key.(*ssa.ConstInst); !isConst && makeIndex >= 0 {
				if idx := instructionIndex(keyInst.GetBlock(), keyInst.GetId()); idx > makeIndex {
					continue
				}
			}
		}
		keyStr := c.resolveMemberKeyString(key)
		if keyStr == "" {
			continue
		}
		if _, ok := seen[keyStr]; ok {
			continue
		}
		seen[keyStr] = struct{}{}
		c.markInitialMemberValue(member.GetId())
		var llvmVal llvm.Value
		err := c.withInitializingMemberValue(member.GetId(), func() error {
			var err error
			llvmVal, err = c.valueForInitialMakeMemberAssignment(inst, source, inst, keyStr)
			return err
		})
		if err != nil {
			emitErr = fmt.Errorf("emitInitialMakeMemberAssignments: field %q: %w", keyStr, err)
			break
		}
		// Member value compilation can leave the Builder in another block (a
		// lazily compiled call or a nested read anchored at its own def point).
		// Force the set_field back to the Make's block so the value dominates
		// the write.
		if !makeBB.IsNil() {
			c.restoreInsertPoint(makeBB)
		}
		c.emitRuntimeSetFieldByKey(inst, objVal, key, keyStr, llvmVal, member, member.GetId())
		if err := c.maybeEmitMemberSet(inst, member, member.GetId()); err != nil {
			emitErr = fmt.Errorf("emitInitialMakeMemberAssignments: field %q member variables: %w", keyStr, err)
			break
		}
	}
	return emitErr
}

func (c *Compiler) valueForInitialMakeMemberAssignment(contextInst ssa.Instruction, member ssa.Value, owner ssa.Value, keyStr string) (llvm.Value, error) {
	if c.shouldReadMemberValueForInitialMakeMember(member, owner, keyStr) {
		return c.dynamicMemberReadValue(contextInst, member, member.GetId())
	}
	return c.getValue(contextInst, member.GetId())
}

func (c *Compiler) shouldReadMemberValueForInitialMakeMember(member ssa.Value, owner ssa.Value, keyStr string) bool {
	if member == nil || !member.IsMember() || member.GetObject() == nil || member.GetKey() == nil {
		return false
	}
	// Only skip the dynamic read when the member's *definition* (first owner
	// pair) is the object being created; a shared value whose first owner is a
	// different object must still be read dynamically at the Make's position
	// (and re-emitted there even if an earlier use cached it in another block).
	if obj, key := c.firstOwnerObjectKey(member); obj != nil && key != nil {
		if obj.GetId() == owner.GetId() && c.resolveMemberKeyString(key) == keyStr {
			return false
		}
	}
	if current := c.currentFunction(); current != nil && member.GetFunc() != nil && member.GetFunc() != current {
		return false
	}
	switch v := member.(type) {
	case *ssa.Parameter, *ssa.ParameterMember, *ssa.SideEffect, *ssa.Make:
		return false
	case *ssa.Undefined:
		return !v.IsExtern()
	}
	return true
}

// emitReturnTuple packs a yak multi-return into a []any slice shadow.
// Callers read it back with member keys "0", "1", ...
func (c *Compiler) emitReturnTuple(inst *ssa.Return) (llvm.Value, error) {
	if inst == nil || len(inst.Results) == 0 {
		return llvm.ConstInt(c.LLVMCtx.Int64Type(), 0, false), nil
	}
	i64 := c.LLVMCtx.Int64Type()
	fn := inst.GetFunc()
	words := make([]llvm.Value, len(inst.Results))
	for i, id := range inst.Results {
		val, err := c.getValue(inst, id)
		if err != nil {
			return llvm.Value{}, err
		}
		val = c.coerceToInt64(val)
		if fn != nil {
			if ssaFn, ok := c.functionValueForArg(fn, id); ok && ssaFn != nil && !ssaFn.IsExtern() && c.closureNeedsFreeValues(ssaFn) {
				closure, err := c.materializeCallableClosure(inst, ssaFn)
				if err != nil {
					return llvm.Value{}, fmt.Errorf("emitReturnTuple: materialize returned closure: %w", err)
				}
				val = c.coerceToInt64(closure)
			}
		}
		words[i] = val
	}
	retBB := c.restoreInsertBlock(inst)
	if !retBB.IsNil() {
		c.restoreInsertPoint(retBB)
	}
	if c.function != nil && inst.GetBlock() != nil {
		c.function.activeBlockID = inst.GetBlock().GetId()
	}
	makeFn, makeType := c.getOrInsertRuntimeMakeSlice()
	n := llvm.ConstInt(i64, uint64(len(words)), false)
	slice := c.Builder.CreateCall(makeType, makeFn, []llvm.Value{
		llvm.ConstInt(i64, uint64(abi.SliceElemAny), false), n, n,
	}, "yak_return_tuple")
	setFn, setType := c.getOrInsertRuntimeSetField()
	objPtr := c.coerceToI8Ptr(slice)
	flags := llvm.ConstInt(i64, 0, false)
	for i, word := range words {
		intVal := word
		if fn != nil {
			if ssaVal, ok := fn.GetValueById(inst.Results[i]); ok && ssaVal != nil && c.ssaValueIsPointer(ssaVal, fn) {
				intVal = c.Builder.CreateOr(word, llvm.ConstInt(i64, yakTaggedPointerMask, false), "yak_ret_tuple_tag")
			}
		}
		keyPtr := c.Builder.CreateGlobalStringPtr(strconv.Itoa(i), fmt.Sprintf("yak_ret_key_%d_%d", inst.GetId(), i))
		c.Builder.CreateCall(setType, setFn, []llvm.Value{objPtr, keyPtr, intVal, flags}, "")
	}
	return c.coerceToInt64(slice), nil
}

// memberObjectFromValueName resolves the object id embedded in a member
// value's SSA name (e.g. "#1981.kind" -> value 1981). The front end can
// re-parent a member value to a different object/key without updating its
// name; when the name and the latest owner disagree, the name is the more
// reliable record of which object the read should go through.
func (c *Compiler) memberObjectFromValueName(val ssa.Value) ssa.Value {
	if val == nil || val.GetFunc() == nil {
		return nil
	}
	name := val.GetName()
	if len(name) < 3 || name[0] != '#' {
		return nil
	}
	dot := strings.IndexByte(name, '.')
	if dot <= 1 {
		return nil
	}
	id, err := strconv.ParseInt(name[1:dot], 10, 64)
	if err != nil {
		return nil
	}
	obj, ok := val.GetFunc().GetValueById(id)
	if !ok || obj == nil {
		return nil
	}
	return obj
}
