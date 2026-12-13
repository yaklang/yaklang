package ssa

import (
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/utils"
	"golang.org/x/exp/slices"
)

// ModeledResultBinding carries the complete value dependency of a modeled
// external call. Preserve the source callee and arguments for matching, but
// do not treat every receiver input as part of the return value. It must be
// omitted when the frontend only knows a partial dependency.
const ModeledResultBinding = "@ssa.result"

// VariadicArgsBinding names the call binding that carries the complete
// positional vector for the final variadic formal parameter.
//
// Most frontends pass one Arg per formal slot and bind a variadic member like
// fn(a, ...rest)[0] directly to Args[objectIndex+offset]. A shell call has no
// fixed arity: the callee owns one vector ($@) and $1, $#, $* are members of
// it. A shell frontend therefore sets this binding to the vector it already
// built, so member reads and top-def resolution share one value instead of
// reconstructing the vector from the flat Args list.
//
// Args still holds the source arguments, not a synthetic leading container.
// Leaving the binding unset keeps the ordinary Args ABI for every frontend.
const VariadicArgsBinding = "@variadic.args"

// VariadicDefaultBinding names the call binding used when the positional vector
// has no member for a requested key. Shells expand an omitted position to the
// empty string; without this binding the member would stay undefined.
const VariadicDefaultBinding = "@variadic.default"

// PackedVariadic returns the explicit positional vector attached to the call.
// It only applies to the final formal parameter of a variadic function. Calls
// without the binding keep the ordinary Args ABI, and a non-variadic call or a
// non-final formal index never reaches the packed vector.
func (c *Call) PackedVariadic(formalIndex int) (Value, bool) {
	id := c.Binding[VariadicArgsBinding]
	if id == 0 || formalIndex < 0 {
		return nil, false
	}
	method, ok := c.GetValueById(c.Method)
	if !ok {
		return nil, false
	}
	typ, ok := ToFunctionType(method.GetType())
	if ok && typ.IsVariadic && formalIndex == len(typ.Parameter)-1 {
		return c.GetValueById(id)
	}
	// A forward declaration can still have a provisional type after reload.
	// The function's persisted parameter list and ellipsis flag describe
	// its finished body independently of that type.
	if fn, ok := ToFunction(method); ok && fn.hasEllipsis && formalIndex == len(fn.Params)-1 {
		return c.GetValueById(id)
	}
	return nil, false
}

func NewCall(target Value, args Values, binding map[string]Value, block *BasicBlock) *Call {
	bind := make(map[string]int64, len(binding))
	for name, value := range binding {
		bind[name] = value.GetId()
	}

	c := &Call{
		Method:          target.GetId(),
		Args:            args.GetIds(),
		Binding:         bind,
		Async:           false,
		Unpack:          false,
		IsDropError:     false,
		IsEllipsis:      false,
		SideEffectValue: map[string]int64{},
	}
	c.initValue()
	if c.Method <= 0 {
		log.Errorf("NewCall: method id is %d, target: %s", c.Method, target.String())
	}
	return c
}

func (f *FunctionBuilder) NewCall(target Value, args []Value) *Call {
	// 创建 Call 指令
	call := NewCall(target, args, nil, f.CurrentBlock)
	return call
}

func (f *FunctionBuilder) EmitCall(c *Call) *Call {
	if f.CurrentBlock.finish {
		return nil
	}
	f.emit(c)
	c.handlerGeneric()
	c.handlerObjectMethod()
	c.handlerReturnType()
	c.handleCalleeFunction()
	c.handleMethod()
	fixupUseChain(c)
	return c
}

// handleMethod handle method for call,this call have more type,need handle this type
func (c *Call) handleMethod() {
	defer c.markPersistenceDirty()
	callMethod, ok := c.GetValueById(c.Method)
	if !ok || callMethod == nil {
		return
	}
	/*
		handle weakLanguage call
	*/
	builder := c.GetFunc().builder
	var check func(Value)
	weakLanguage := builder.IsSupportConstMethod()
	tmp := make(map[int64]struct{})
	PointFunc := func(fun Value, method Value) {
		Point(fun, method)
	}
	check = func(method Value) {
		_, exist := tmp[method.GetId()]
		if exist {
			return
		}
		tmp[method.GetId()] = struct{}{}
		switch ret := method.(type) {
		case *ConstInst:
			/*
				from <string> to getFunc
			*/
			if weakLanguage {
				if newMethod, ok := builder.GetFunc(method.String(), ""); ok {
					PointFunc(newMethod, callMethod)
				} else {
					log.Errorf("weakLanguage call %s not found", method.String())
					return
				}
			}
		case *SideEffect:
			/*
				from value to getFunc
			*/
			if value, ok := ret.GetValueById(ret.Value); ok && value != nil {
				check(value)
			}
		case *Phi:
			for _, value := range ret.GetValues() {
				check(value)
			}
		}
	}
	if !callMethod.IsExtern() && callMethod.GetOpcode() != SSAOpcodeFunction {
		check(callMethod)
	}
}

func (c *Call) handlerGeneric() {
	newMethod, ok := c.GetValueById(c.Method)
	if !ok || newMethod == nil || !newMethod.IsExtern() || newMethod.GetOpcode() != SSAOpcodeFunction {
		return
	}
	f := newMethod.(*Function)
	if !f.isGeneric {
		return
	}

	fType := f.Type
	genericTypes := make(map[Type]struct{}, 0) // for calculate cache name
	for _, typ := range fType.Parameter {
		types := GetGenericTypeFromType(typ)
		for _, typ := range types {
			if _, ok := genericTypes[typ]; !ok {
				genericTypes[typ] = struct{}{}
			}
		}
	}

	if len(genericTypes) == 0 {
		return
	}

	// binding generic type
	isVariadic := fType.IsVariadic
	instanceTypeMap := make(map[string]Type, len(genericTypes))
	paramsType := slices.Clone(fType.Parameter)
	returnType := fType.ReturnType
	// variadicType用于参与泛型cache的key计算
	var variadicType Type

	hasError := false
	for i, id := range c.Args {
		arg, ok := c.GetValueById(id)
		if !ok || arg == nil {
			continue
		}
		index := i
		argTyp := arg.GetType()

		switch {
		case isVariadic && i > fType.ParameterLen-1:
			// 有多个可变长参数
			index = fType.ParameterLen - 1
			variadicType = arg.GetType()
		case isVariadic && i == fType.ParameterLen-1:
			// 可变参数只有一个
			argType := arg.GetType()
			if argType.GetTypeKind() != SliceTypeKind {
				argType = NewSliceType(argType)
			}
			paramsType[i] = argType
			variadicType = argType
		default:
			paramsType[i] = arg.GetType()
		}

		// unpack T...([]T) to T
		if i >= fType.ParameterLen-1 && c.IsEllipsis {
			if argTyp.GetTypeKind() == SliceTypeKind {
				argTyp = argTyp.(*ObjectType).FieldType
			} else if argTyp.GetTypeKind() == BytesTypeKind {
				argTyp = CreateByteType()
			} else {
				// todo: should error
			}
		}

		errMsg := BindingGenericTypeWithRealType(argTyp, fType.Parameter[index], instanceTypeMap)
		if errMsg != "" && !hasError {
			hasError = true
			c.NewError(Error, SSATAG, errMsg)
		}
	}
	// fallback
	for typ := range genericTypes {
		if _, ok := instanceTypeMap[typ.String()]; !ok {
			instanceTypeMap[typ.String()] = CreateAnyType()
		}
	}

	// if not enough parameter, apply generic type as any type
	if len(c.Args) < fType.ParameterLen {
		for i := len(c.Args); i < fType.ParameterLen; i++ {
			paramsType[i] = ApplyGenericType(paramsType[i], instanceTypeMap)
		}
	}

	// calculate cache name
	var nameBuilder strings.Builder
	nameBuilder.WriteString(newMethod.GetName())
	keys := lo.Keys(instanceTypeMap)
	sort.Strings(keys)
	for _, k := range keys {
		nameBuilder.WriteRune('-')
		nameBuilder.WriteString(instanceTypeMap[k].String())
	}
	// for variadic function, we need to include the argument types of the variadic parameter
	if isVariadic && variadicType != nil {
		nameBuilder.WriteRune('-')
		nameBuilder.WriteString(variadicType.String())
	}
	name := nameBuilder.String()

	prog := c.GetProgram()
	if prog == nil {
		log.Errorf("[ssa.Call.handlerGeneric] Can't found ssa program")
		return
	}

	if value, ok := prog.GetCacheExternInstance(name); !ok {
		// apply generic type
		returnType = ApplyGenericType(returnType, instanceTypeMap)
		// create new function type and set cache

		newFuncTyp := NewFunctionType(newMethod.GetName(), paramsType, returnType, fType.IsVariadic)
		newMethod = prog.NewFunction(newMethod.GetName())
		newMethod.SetType(newFuncTyp)
		prog.SetCacheExternInstance(name, newMethod)
	} else {
		newMethod = value
	}

	c.Method = newMethod.GetId()
	if c.Method <= 0 {
		log.Errorf("method id is %d, target: %s", c.Method, newMethod.String())
	}
}
func (c *Call) handlerObjectMethod() {
	defer c.markPersistenceDirty()
	args := c.Args
	target, ok := c.GetValueById(c.Method)
	if !ok || target == nil {
		return
	}
	// handler "this" in parameter
	AddThis := func(this Value) {
		if len(args) == 0 {
			args = append(args, this.GetId())
		} else {
			args = utils.InsertSliceItem(args, this.GetId(), 0)
		}
		this.AddUser(c)
	}
	if target == nil {
		log.Errorf("target is nil")
	}
	if target.GetType() == nil {
		log.Errorf("target type is nil")
	}
	switch t := target.GetType().(type) {
	case *FunctionType:
		if t.IsMethod {
			if obj := GetLatestObject(target); obj != nil {
				AddThis(obj)
			} else {
				//  is method but not object
				log.Errorf("method call, but object is nil")
			}
		}
	default:
		_ = t
	}
	c.Args = args
}

// handler Return type, and handle drop error
func (c *Call) handlerReturnType() {
	// get function type
	method, ok := c.GetValueById(c.Method)
	if !ok || method == nil {
		return
	}
	// For lazy-built functions (like TypeScript arrow functions), we need to build them first
	// to ensure their Type is set before we try to get the return type
	if fun, isFunc := ToFunction(method); isFunc {
		fun.typeMu.RLock()
		untyped := fun.Type == nil
		fun.typeMu.RUnlock()
		if untyped {
			fun.buildOnLookup()
		}
	}
	funcTyp, ok := ToFunctionType(method.GetType())
	if !ok {
		// For FreeValue Parameter, try to get FunctionType from its Default value
		// This handles cases like mutual recursion where the method is a captured variable
		// Note: Due to circular dependencies in mutual recursion, the Default function
		// may still be building and its Type may not be set yet.
		if param, ok := ToParameter(method); ok && param.IsFreeValue {
			if defVal := param.GetDefault(); defVal != nil {
				if defFunc, isFunc := ToFunction(defVal); isFunc && defFunc.Type != nil {
					funcTyp = defFunc.Type
					ok = true
				}
			}
		}
		if !ok {
			return
		}
	}
	// Finish publishes ReturnType under typeMu. Copy it out under the same
	// lock; the pointer above can be observed while that field is written.
	returnType := funcTyp.ReturnType
	freeValue := funcTyp.FreeValue
	if fun, isFunc := ToFunction(method); isFunc {
		fun.typeMu.RLock()
		if fun.Type != nil {
			funcTyp = fun.Type
			returnType = fun.Type.ReturnType
			freeValue = fun.Type.FreeValue
		}
		fun.typeMu.RUnlock()
	}
	if utils.IsNil(returnType) {
		log.Debugf("[ssa.Call.handlerReturnType] skip setting type for call %s: return type is nil", method.GetName())
		return
	}
	// inference call instruction type
	if c.IsDropError {
		if retType, ok := returnType.(*ObjectType); ok {
			if retType.Combination && retType.FieldTypes[len(retType.FieldTypes)-1].GetTypeKind() == ErrorTypeKind {
				if len(retType.FieldTypes) == 1 {
					c.SetType(CreateNullType())
				} else if len(retType.FieldTypes) == 2 {
					// if len(t.FieldTypes) == 2 {
					c.SetType(retType.FieldTypes[0])
				} else {
					ret := NewStructType()
					ret.FieldTypes = retType.FieldTypes[:len(retType.FieldTypes)-1]
					ret.Keys = retType.Keys[:len(retType.Keys)-1]
					ret.rebuildKeyIndex()
					ret.KeyTyp = retType.KeyTyp
					ret.Combination = true
					ret.Len = len(ret.FieldTypes)
					ret.Kind = TupleTypeKind
					c.SetType(ret)
				}
				return
			}
		} else if t, ok := returnType.(*BasicType); ok && t.Kind == ErrorTypeKind {
			// pass
			c.SetType(CreateNullType())
			for _, variable := range c.GetAllVariables() {
				variable.NewError(Error, SSATAG, ValueIsNull())
			}
			return
		}
		c.NewError(Warn, SSATAG, FunctionContReturnError())
	} else {
		c.SetType(returnType)
	}
	// handler free value
	c.HandleFreeValue(freeValue)
}

// handler if method, set object for first argument
// parameterMemberBudgetExhausted reports whether synthesizing one more member
// hop would exceed the depth or per-function quota.
func parameterMemberBudgetExhausted(object Value, function *Function) bool {
	if function != nil && len(function.ParameterMembers) >= maxFunctionParameterMembers {
		return true
	}
	if member, ok := ToParameterMember(object); ok && member.depth >= maxParameterMemberDepth {
		return true
	}
	return false
}

func (c *Call) handleCalleeFunction() {
	defer c.markPersistenceDirty()
	function := c.GetFunc()
	builder := function.builder

	// get function type
	method, ok := c.GetValueById(c.Method)
	if !ok || method == nil {
		return
	}
	funcTyp, ok := ToFunctionType(method.GetType())
	if !ok { // for Test_SideEffect_Double_more
		// Handle Parameter side effects
		if param, ok := ToParameter(method); ok {
			if caller := param.GetFunc(); caller != nil {
				if callee := caller.anValue.GetFunc(); callee != nil {
					caller.SideEffects = append(caller.SideEffects, callee.SideEffects...)
					caller.markPersistenceDirty()
				}
			}
		}

		// Handle case where method is a Call instruction (e.g., f1() where f1 = f())
		// Try to get the FunctionType from the call's return value
		funcTyp = c.tryGetFunctionTypeFromCallReturn(method)
		if funcTyp == nil {
			// Extern/yaklib callees (e.g. retry) have no SSA body or typed
			// signature, but callback arguments with side effects still need
			// propagation to the call site. handleArgumentFunctionSideEffect
			// handles nil callee types by treating every function-typed
			// argument as potentially invoked.
			handleArgumentFunctionSideEffect(c, nil)
			return
		}
	}

	// Functions rebuilt from DB (compile-unit spill + lazy reload) have no
	// builder; their side effects were already handled at compile time and
	// cannot be re-emitted here (SetCurrent/parent-scope walks need a builder).
	if builder == nil {
		return
	}

	for _, argID := range c.Args {
		if arg, ok := c.GetValueById(argID); ok && arg != nil {
			markValueEscape(builder.GetProgram(), arg, ssadb.MemObjFlagEscapedArg)
		}
	}

	// Handle side effects
	recoverBuilder := builder.SetCurrent(c)
	defer func() {
		recoverBuilder()
	}()

	// A self-recursive callee grows its own ParameterMembers every recursion:
	// Walk(v, n.left) inside Walk(v, n) turns the members produced by the
	// previous recursion into new ones. common/javascript/walk.go:Walk reached
	// 3.88M members and 6.4GB before the OOM killer, and ir_offsets grew to
	// 8.2M rows from that one 400-byte function. Stop synthesizing hops for a
	// self-recursive callee and for chains past the depth/quota caps.
	selfRecursive := funcTyp.This != nil && funcTyp.This == function

	members := funcTyp.LiveParameterMembers()
	for true {
		if len(c.ArgMember) == len(members) {
			break
		}
		for _, p := range members {
			wantFunction := false
			if typ := p.GetType(); typ != nil {
				if typ.GetTypeKind() == FunctionTypeKind {
					wantFunction = true
				}
				if _, ok := ToFunctionType(typ); ok {
					wantFunction = true
				}
			}

			objectName := p.ObjectName
			key, ok := p.GetValueById(p.MemberCallKey)
			if !ok || utils.IsNil(key) {
				continue
			}

			// 如果 key 是一个 Parameter，尝试从调用参数中获取实际值
			// 这处理了 handlers[event] 这样的场景，其中 event 是函数参数
			actualKey := key
			if param, ok := ToParameter(key); ok && !param.IsFreeValue {
				// 从 c.Args 中获取实际的参数值
				if param.FormalParameterIndex < len(c.Args) {
					if argVal, ok := c.GetValueById(c.Args[param.FormalParameterIndex]); ok && argVal != nil {
						actualKey = argVal
					}
				}
			}

			if p.MemberCallKind == ParameterMemberCall {
				if vec, ok := c.PackedVariadic(p.MemberCallObjectIndex); ok {
					var member Value
					if _, concrete := ToMake(vec); concrete {
						member, _ = vec.GetStringMember(actualKey.String())
						if member == nil {
							member, _ = c.GetValueById(c.Binding[VariadicDefaultBinding])
						}
					}
					if member == nil {
						member = builder.ReadMemberCallValue(vec, actualKey)
					}
					if !utils.IsNil(member) {
						member.AddUser(c)
						c.ArgMember = append(c.ArgMember, member.GetId())
						continue
					}
				}
			}
			object, ok := p.GetActualParam(c)
			if !ok {
				continue
			}
			if utils.IsNil(object) {
				continue
			}

			// Variadic parameter member access:
			// for `fn(a, ...vals)` and `vals[0]`, map directly to the first variadic
			// call argument when key is a constant index.
			if funcTyp.IsVariadic && p.MemberCallKind == ParameterMemberCall {
				if argIndex, ok := variadicArgumentIndex(actualKey, p.MemberCallObjectIndex, len(c.Args)); ok {
					if variadicArg, ok := c.GetValueById(c.Args[argIndex]); ok && !utils.IsNil(variadicArg) {
						variadicArg.AddUser(c)
						c.ArgMember = append(c.ArgMember, variadicArg.GetId())
						continue
					}
				}
			}

			if res := checkCanMemberCallExist(object, actualKey); !res.exist {
				builder.NewErrorWithPos(Error, SSATAG,
					p.GetRange(),
					ValueNotMember(
						object.GetOpcode(),
						objectName,
						actualKey.String(),
						c.GetRange(),
					),
				)
				c.NewError(Error, SSATAG,
					ValueNotMemberInCall(
						objectName,
						actualKey.String(),
					),
				)
				continue
			}

			var val Value
			if val = builder.ReadMemberCallValueByName(object, actualKey.String()); val == nil {
				if o, ok := object.GetType().(*ObjectType); ok {
					for n, a := range o.AnonymousField {
						if k := a.GetKeybyName(actualKey.String()); k != nil {
							objectt := builder.ReadMemberCallValueByName(object, n)
							if objectt == nil {
								log.Warnf("anonymous object %v not find", n)
								continue
							}
							val = builder.ReadMemberCallValueByName(objectt, k.String())
						}
					}
				}
			}

			if _, ok := ToExternLib(object); ok {
				continue
			}

			if utils.IsNil(val) {
				if selfRecursive || parameterMemberBudgetExhausted(object, function) {
					// Stop here: ArgMember[0..k-1] stays aligned with the callee's
					// existing ParameterMembers[0..k-1], and the deeper hops only
					// exist because the callee keeps appending to its own list.
					break
				}
				if wantFunction {
					val = builder.ReadMemberCallMethod(object, actualKey)
				} else {
					val = builder.ReadMemberCallValue(object, actualKey)
				}
			}
			if utils.IsNil(val) && wantFunction {
				// Fallback for weakly typed objects where method/value boundaries are blurred.
				val = builder.ReadMemberCallValue(object, actualKey)
			}
			if utils.IsNil(val) {
				continue
			}
			val.AddUser(c)
			c.ArgMember = append(c.ArgMember, val.GetId())
		}
		break
	}

	if builder.isBindLanguage() {
		handleSideEffectBind(c, funcTyp)
	} else {
		handleSideEffect(c, funcTyp, false)
	}
	handleSideEffect(c, funcTyp, true)

	// Handle side effects from function arguments
	// When a function with side effects is passed as an argument and will be called
	// inside the callee, we need to propagate its side effects to the call site
	handleArgumentFunctionSideEffect(c, funcTyp)

	// only handler in method call
	if !funcTyp.IsMethod {
		return
	}

	if !method.IsMember() {
		// this function is method Function, but no member call get this.
		// error
		return
	}
}

func variadicArgumentIndex(key Value, start, count int) (int, bool) {
	constant, ok := ToConstInst(key)
	if !ok || start < 0 || start >= count {
		return 0, false
	}
	remaining := count - start
	if offset, ok := constant.Index(remaining); ok {
		return start + offset, true
	}
	text, ok := constant.GetRawValue().(string)
	if !ok {
		return 0, false
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil || parsed < 0 || parsed >= int64(remaining) {
		return 0, false
	}
	return start + int(parsed), true
}

func (c *Call) HandleFreeValue(fvs []*Parameter) {
	defer c.markPersistenceDirty()
	builder := c.GetFunc().builder

	// Functions rebuilt from DB have no builder; free-value binding needs the
	// live scope tables only a builder owns, so skip re-binding for them.
	if builder == nil {
		return
	}
	recoverBuilder := builder.SetCurrent(c)
	defer recoverBuilder()

	bindAndHandler := func(name string, val Value) {
		val.AddUser(c)
		if c.Binding == nil {
			c.Binding = make(map[string]int64)
		}
		c.Binding[name] = val.GetId()
	}

	for _, fv := range fvs {
		// The frontend may already have resolved a dynamically scoped input
		// at the call site. Do not replace an explicit binding with the
		// lexical declaration's default.
		if c.Binding[fv.GetName()] != 0 {
			continue
		}
		handleError := func() {
			// mark error in freeValue.Variable
			// get freeValue
			if variable := fv.GetVariable(fv.GetName()); variable != nil {
				variable.NewError(Error, SSATAG, BindingNotFound(fv.GetName(), c.GetRange()))
			}
			// skip instance function, or `go` with instance function,
			// this function no variable, and code-range of call-site same as function.
			// we don't mark error in call-site.
			method, ok := c.GetValueById(c.Method)
			if ok && method != nil {
				if fun, ok := ToFunction(method); ok {
					if len(fun.GetAllVariables()) == 0 {
						return
					}
				}
			}
			// other code will mark error in function call-site
			c.NewError(Error, SSATAG, BindingNotFoundInCall(fv.GetName()))
		}

		/*
			在call的时候，从call scope中读取freeValue，然后绑定ud关系
		*/
		value := builder.PeekValue(fv.GetName())
		if fv.GetDefault() == nil && value != nil {
			bindAndHandler(fv.GetName(), value)
			continue
		} else if fv.GetDefault() == nil && value == nil {
			handleError()
			continue
		}

		var findVariableCaptured, bindVariableCaptured ssautil.VersionedIF[Value]
		if value != nil {
			if findVariable := value.GetLastVariable(); findVariable != nil {
				findVariableCaptured = findVariable.GetCaptured()
			}
		}
		if fv.GetDefault() != nil {
			if bindVariable := fv.GetDefault().GetLastVariable(); bindVariable != nil {
				bindVariableCaptured = bindVariable.GetCaptured()
			}
		}

		if value != nil && findVariableCaptured == bindVariableCaptured {
			bindAndHandler(fv.GetName(), value)
		} else {
			bindAndHandler(fv.GetName(), fv.GetDefault())
		}

		if _, ok := c.Binding[fv.GetName()]; !ok {
			handleError()
		}
	}
}

// tryGetFunctionTypeFromCallReturn attempts to extract FunctionType from a Call instruction's return value.
// This handles cases like: f1() where f1 = f(), and f() returns a function.
func (c *Call) tryGetFunctionTypeFromCallReturn(method Value) *FunctionType {
	// Check if method is a Call instruction
	callMethod, ok := ToCall(method)
	if !ok || utils.IsNil(callMethod) {
		return nil
	}

	// Get the inner callee (e.g., f in f())
	innerCallee, ok := c.GetValueById(callMethod.Method)
	if !ok || utils.IsNil(innerCallee) {
		return nil
	}

	innerFunc, ok := ToFunction(innerCallee)
	if !ok || utils.IsNil(innerFunc) {
		return nil
	}

	// Build the function if not yet built (for lazy-built functions like TypeScript arrow functions)
	if innerFunc.Type == nil {
		innerFunc.buildOnLookup()
	}

	// Try to get return type from innerFunc.Type first
	if innerFunc.Type != nil {
		if retFuncTyp, ok := ToFunctionType(innerFunc.Type.ReturnType); ok {
			return retFuncTyp
		}
	}

	// Handle identity-like wrappers, e.g.:
	//   const register = (cb) => cb
	//   const f = register(update)
	// where return value is a formal parameter that should map to call args.
	if retFuncTyp := c.extractFunctionTypeFromReturnedArgument(innerFunc, callMethod); retFuncTyp != nil {
		return retFuncTyp
	}

	// Fallback: check the Return statements directly
	// This handles cases where the function type hasn't been fully resolved like a function return is a closure function
	return c.extractFunctionTypeFromReturns(innerFunc)
}

// extractFunctionTypeFromReturns extracts FunctionType from a function's return statements.
// It looks for return values that are functions with side effects.
func (c *Call) extractFunctionTypeFromReturns(fn *Function) *FunctionType {
	for _, retId := range fn.Return {
		retInst, ok := fn.GetValueById(retId)
		if !ok || utils.IsNil(retInst) {
			continue
		}

		ret, ok := ToReturn(retInst)
		if !ok {
			continue
		}

		for _, resId := range ret.Results {
			res, ok := fn.GetValueById(resId)
			if !ok || utils.IsNil(res) {
				continue
			}

			// Check if the return value is a function with side effects
			retFuncTyp, ok := ToFunctionType(res.GetType())
			if !ok || utils.IsNil(retFuncTyp) {
				continue
			}

			if len(retFuncTyp.SideEffects) > 0 {
				return retFuncTyp
			}
		}
	}
	return nil
}

// extractFunctionTypeFromReturnedArgument resolves function type when callee returns
// one of its formal parameters and the actual argument is a function value.
func (c *Call) extractFunctionTypeFromReturnedArgument(fn *Function, call *Call) *FunctionType {
	for _, retID := range fn.Return {
		retInst, ok := fn.GetValueById(retID)
		if !ok || utils.IsNil(retInst) {
			continue
		}
		ret, ok := ToReturn(retInst)
		if !ok {
			continue
		}
		for _, resultID := range ret.Results {
			result, ok := fn.GetValueById(resultID)
			if !ok || utils.IsNil(result) {
				continue
			}
			param, isParam := ToParameter(result)
			if !isParam || param.IsFreeValue {
				continue
			}
			idx := param.FormalParameterIndex
			if idx < 0 || idx >= len(call.Args) {
				continue
			}
			arg, ok := c.GetValueById(call.Args[idx])
			if !ok || utils.IsNil(arg) {
				continue
			}
			if fnType, ok := ToFunctionType(arg.GetType()); ok {
				return fnType
			}
			if fnValue, ok := ToFunction(arg); ok {
				if fnValue.Type == nil {
					fnValue.Build()
				}
				if fnType, ok := ToFunctionType(fnValue.GetType()); ok {
					return fnType
				}
			}
			// Support one more level, e.g. return param that itself is a call returning a function.
			if fnType := c.tryGetFunctionTypeFromCallReturn(arg); fnType != nil {
				return fnType
			}
		}
	}
	return nil
}
