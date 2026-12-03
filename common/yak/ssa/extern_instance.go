package ssa

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/yakdoc"
)

const (
	MAXTYPELEVEL = 15
)

func (b *FunctionBuilder) WithExternSideEffect(es map[string][]uint) {
	m := make(map[string]func(b *FunctionBuilder, id string, v any) (value Value))

	b.GetProgram().ExternSideEffect = es
	for n, _ := range es {
		m[n] = BuildFunctionWithSideEffect
	}
	b.WithExternBuildValueHandler(m)
}

func (b *FunctionBuilder) WithExternValue(vs map[string]any) {
	b.GetProgram().ExternInstance = vs
}

func (b *FunctionBuilder) WithExternLib(lib map[string]map[string]any) {
	b.GetProgram().ExternLib = lib
}

func (b *FunctionBuilder) WithExternBuildValueHandler(m map[string]func(b *FunctionBuilder, id string, v any) (value Value)) {
	b.GetProgram().externBuildValueHandler = m
}

// InitDefaultExterns installs language-builtin extern tables once during
// InitHandler (before parallel file/unit prehandling starts). User-provided
// entries on prog take precedence over defaults.
func (b *FunctionBuilder) InitDefaultExterns(
	values map[string]any,
	sideEffects map[string][]uint,
	handlers map[string]func(b *FunctionBuilder, id string, v any) Value,
) {
	if b == nil {
		return
	}
	prog := b.GetProgram()
	if prog == nil {
		return
	}
	if len(values) > 0 {
		if len(prog.ExternInstance) == 0 {
			prog.ExternInstance = values
		} else {
			merged := make(map[string]any, len(values)+len(prog.ExternInstance))
			for k, v := range values {
				merged[k] = v
			}
			for k, v := range prog.ExternInstance {
				merged[k] = v
			}
			prog.ExternInstance = merged
		}
	}
	if len(sideEffects) > 0 {
		if len(prog.ExternSideEffect) == 0 {
			prog.ExternSideEffect = sideEffects
		} else {
			merged := make(map[string][]uint, len(sideEffects)+len(prog.ExternSideEffect))
			for k, v := range sideEffects {
				merged[k] = v
			}
			for k, v := range prog.ExternSideEffect {
				merged[k] = v
			}
			prog.ExternSideEffect = merged
		}
	}
	if len(handlers) > 0 {
		if len(prog.externBuildValueHandler) == 0 {
			prog.externBuildValueHandler = handlers
		} else {
			merged := make(map[string]func(b *FunctionBuilder, id string, v any) Value, len(handlers)+len(prog.externBuildValueHandler))
			for k, v := range handlers {
				merged[k] = v
			}
			for k, v := range prog.externBuildValueHandler {
				merged[k] = v
			}
			prog.externBuildValueHandler = merged
		}
	}
}

// EnsureDefaultExterns populates builtin extern tables when BuildFromAST is
// called directly without InitHandler (e.g. standalone unit tests). When
// InitDefaultExterns already ran, all fields are non-empty so this only
// performs lock-free reads and avoids parallel prehandler write races.
func (b *FunctionBuilder) EnsureDefaultExterns(
	values map[string]any,
	sideEffects map[string][]uint,
	handlers map[string]func(b *FunctionBuilder, id string, v any) Value,
) {
	if b == nil {
		return
	}
	prog := b.GetProgram()
	if prog == nil {
		return
	}
	if len(values) > 0 && len(prog.ExternInstance) == 0 {
		prog.ExternInstance = values
	}
	if len(sideEffects) > 0 && len(prog.ExternSideEffect) == 0 {
		prog.ExternSideEffect = sideEffects
	}
	if len(handlers) > 0 && len(prog.externBuildValueHandler) == 0 {
		prog.externBuildValueHandler = handlers
	}
}

func (b *FunctionBuilder) WithExternMethod(builder MethodBuilder) {
	if b == nil || b.Function == nil {
		return
	}
	if prog := b.GetProgram(); prog != nil {
		prog.externMethodBuilder = builder
	}
}

func (b *FunctionBuilder) WithDefineFunction(defineFunc map[string]any) {
	b.DefineFunc = defineFunc
}

func TryGetSimilarityKey(table []string, name string) string {
	var score float64
	var ret string
	for _, libKey := range table {
		if strings.EqualFold(libKey, name) {
			// if strings.ToLower(libKey) == strings.ToLower(name) {
			return libKey
		}
		s := utils.CalcSimilarity([]byte(name), []byte(libKey))
		if score < s {
			score = s
			ret = libKey
		}
	}
	return ret
}

func (ex *ExternLib) BuildField(key string) Value {
	if value, ok := GetLatestMemberByKeyString(ex, key); ok {
		return value
	}
	b := ex.builder
	if v, ok := ex.table[key]; ok {
		v := b.BuildValueFromAny(ex.GetName()+"."+key, v)
		setMemberCallRelationship(ex, b.EmitConstInstPlaceholder(key), v)
		return v
	}
	return nil
}

func (prog *Program) TryGetSimilarityKey(name, key string) string {
	if prog.ExternLib == nil {
		return ""
	}
	var ret string
	if table, ok := prog.ExternLib[name]; ok {
		ret = TryGetSimilarityKey(lo.Keys(table), key)
	}
	return ret
}

// externLibFieldWithLazyExports resolves import.member after MemberMap/table, binding from
// the target library's ExportValue when the dependency package was compiled later than the importer.
func (b *FunctionBuilder) externLibFieldWithLazyExports(extern *ExternLib, memberName string) Value {
	if ret := extern.BuildField(memberName); ret != nil {
		return ret
	}
	libKey := extern.LibraryName
	if libKey == "" {
		libKey = extern.GetName()
	}
	lib, _ := b.GetProgram().GetLibrary(libKey)
	if utils.IsNil(lib) {
		return nil
	}
	if g := lib.GetExportValue(memberName); !utils.IsNil(g) {
		if _, exists := GetLatestMemberByKeyString(extern, memberName); !exists {
			setMemberCallRelationship(extern, b.EmitConstInstPlaceholder(memberName), g)
		}
		return g
	}
	// An unexported package function is not part of the import namespace's
	// published member set, but a call that names it still has to reach the
	// function declared in this compilation. Methods stay on the receiver.
	if lib.Funcs != nil {
		if fun, ok := lib.Funcs.Get(memberName); ok && fun != nil && !fun.IsMethod() {
			if _, exists := GetLatestMemberByKeyString(extern, memberName); !exists {
				setMemberCallRelationship(extern, b.EmitConstInstPlaceholder(memberName), fun)
			}
			return fun
		}
	}
	if g, ok := lib.GetGlobalVariable(memberName); ok {
		return g
	}
	return nil
}

func (b *FunctionBuilder) TryBuildExternLibValue(extern *ExternLib, key Value) Value {
	// write to extern Lib
	name := getExternLibMemberCall(extern, key)
	// read from scope, if assign to this library-value, return this value
	if ret := ReadVariableFromScopeAndParent(b.CurrentBlock.ScopeTable, name); !utils.IsNil(ret) {
		return ret.Value
	}
	// try build field (including lazy bind when imported lib compiled after this file)
	if ret := b.externLibFieldWithLazyExports(extern, key.String()); ret != nil {
		// set program offsetMap for extern value
		b.GetProgram().SetOffsetValue(ret, b.CurrentRange)

		// create variable for extern value
		variable := ret.GetVariable(name)
		if variable == nil {
			ret.AddVariable(b.CreateMemberCallVariable(extern, key))
		} else {
			variable.AddRange(b.CurrentRange, true)
		}

		// set member call
		setMemberCallRelationship(extern, key, ret)
		return ret
	}

	// try build field for phi
	if phiIns, ok := ToPhi(key); ok {
		if ret := b.tryBuildExternFieldForPhi(extern, phiIns, make(map[int64]struct{})); ret != nil {
			return ret
		} else if m, ok := GetLatestMemberByKey(extern, key); ok {
			return m
		}
	} else {
		want := b.TryGetSimilarityKey(extern.GetName(), key.String())
		b.NewErrorWithPos(Error, SSATAG, b.CurrentRange, ExternFieldError("Lib", extern.GetName(), key.String(), want))
	}
	un := b.EmitUndefined(name)
	un.Kind = UndefinedMemberInValid
	un.SetExtern(true)
	setMemberCallRelationship(extern, key, un)
	return un
}

func (b *FunctionBuilder) tryBuildExternFieldForPhi(extern *ExternLib, phiIns *Phi, m map[int64]struct{}) Value {
	errorNotice := func(v Value) {
		want := b.TryGetSimilarityKey(extern.GetName(), v.String())
		b.NewErrorWithPos(Error, SSATAG, b.CurrentRange, ExternFieldError("Lib", extern.GetName(), v.String(), want))
		b.NewErrorWithPos(Error, SSATAG, v.GetRange(), ExternFieldError("Lib", extern.GetName(), v.String(), want))
	}

	if _, ok := m[phiIns.GetId()]; ok {
		return nil
	} else {
		m[phiIns.GetId()] = struct{}{}
	}

	var possibleRet Value // use last possibleRet as return value
	for _, possibleKey := range phiIns.GetValues() {
		// skip empty phi
		if possibleKey.GetId() == -1 && len(possibleKey.GetValues()) == 0 {
			continue
		}
		// recursive check phi
		if phiKey, ok := ToPhi(possibleKey); ok {
			if len(phiKey.Edge) == 0 {
				continue
			}
			if ret := b.tryBuildExternFieldForPhi(extern, phiKey, m); ret == nil {
				errorNotice(possibleKey)
				return possibleRet
			} else {
				possibleRet = ret
			}
		} else {
			if ret := b.externLibFieldWithLazyExports(extern, possibleKey.String()); ret == nil {
				errorNotice(possibleKey)
				return possibleRet
			} else {
				possibleRet = ret
			}
		}
	}
	// all possibleKey exist
	return possibleRet
}

func (prog *Program) TryBuildExternValue(b *FunctionBuilder, id string) Value {
	getExternValue := func(id string) Value {
		if v, ok := prog.cacheExternInstance[id]; ok {
			return v
		}

		if prog.ExternInstance == nil {
			return nil
		}
		v, ok := prog.ExternInstance[id]
		if !ok {
			return nil
		}
		ret := prog.BuildValueFromAny(b, id, v)
		prog.cacheExternInstance[id] = ret
		return ret
	}

	getExternLib := func(id string) *ExternLib {
		if v, ok := prog.cacheExternInstance[id]; ok {
			if ex, ok := v.(*ExternLib); ok {
				return ex
			}
			return nil
		}

		if prog.ExternLib == nil {
			return nil
		}
		table, ok := prog.ExternLib[id]
		if !ok {
			return nil
		}
		ex := NewExternLib(id, b, table)
		ex.SetExtern(true)
		prog.cacheExternInstance[id] = ex
		return ex
	}

	getExternInstance := func(id string) Value {
		if ret := getExternValue(id); ret != nil {
			return ret
		}
		if ret := getExternLib(id); ret != nil {
			return ret
		}
		return nil
	}

	getExternField := func(lib string, key string) Value {
		if v, ok := prog.cacheExternInstance[id]; ok {
			return v
		}

		extern := getExternLib(lib)
		if extern == nil {
			return nil
		}
		ret := extern.BuildField(key)
		if ret != nil {
			prog.cacheExternInstance[id] = ret
		}
		return ret
	}

	if str := strings.Split(id, "."); len(str) == 1 {
		return getExternInstance(id)
	} else if len(str) == 2 {
		return getExternField(str[0], str[1])
	} else {
		return nil
	}
}

func (prog *Program) BuildValueFromAny(b *FunctionBuilder, id string, v any) (value Value) {
	itype := reflect.TypeOf(v)
	if itype == nil {
		return nil
	}
	str := id
	if handler, ok := prog.externBuildValueHandler[id]; ok && b != nil {
		value = handler(b, id, v)
	} else {
		switch itype.Kind() {
		case reflect.Func:
			funcType := prog.CoverReflectFunctionType(itype, 0)
			value = NewFunctionWithType(str, funcType)
		default:
			value = NewUndefined(str)
			value.SetType(prog.handlerType(itype, 0))
		}
		if b != nil {
			value.SetRange(b.CurrentRange)
		}
	}
	value.SetExtern(true)
	value.SetProgram(prog)
	prog.SetVirtualRegister(value)
	prog.SetInstructionWithName(str, value)
	return
}

func (prog *Program) CoverReflectFunctionType(itype reflect.Type, level int) *FunctionType {
	params := make([]Type, 0)
	returns := make([]Type, 0)
	isVariadic := itype.IsVariadic()
	// parameter
	for i := 0; i < itype.NumIn(); i++ {
		params = append(params, prog.handlerType(itype.In(i), level))
	}
	// return
	for i := 0; i < itype.NumOut(); i++ {
		returns = append(returns, prog.handlerType(itype.Out(i), level))
	}
	return NewFunctionTypeDefine(itype.String(), params, returns, isVariadic)
}

// getExternType reads one lazy-built extern type. Type creation is recursive,
// so the lock covers only the map access.
func (prog *Program) getExternType(name string) (Type, bool) {
	if prog == nil {
		return nil, false
	}
	prog.externTypeMu.RLock()
	defer prog.externTypeMu.RUnlock()
	t, ok := prog.externType[name]
	return t, ok
}

func (prog *Program) setExternType(name string, t Type) {
	if prog == nil {
		return
	}
	prog.externTypeMu.Lock()
	defer prog.externTypeMu.Unlock()
	prog.externType[name] = t
}

func (prog *Program) snapshotExternTypes() map[string]Type {
	if prog == nil {
		return nil
	}
	prog.externTypeMu.RLock()
	defer prog.externTypeMu.RUnlock()
	snapshot := make(map[string]Type, len(prog.externType))
	for name, t := range prog.externType {
		snapshot[name] = t
	}
	return snapshot
}

func (prog *Program) handlerType(typ reflect.Type, level int) Type {
	Name := typ.String()
	if Name == "[]uint8" {
		Name = "bytes"
	}

	// base type
	if t := GetTypeByStr(Name); t != nil {
		return t
	}

	_, pkgPathName := yakdoc.GetTypeNameWithPkgPath(typ)

	if hijackType, ok := prog.getExternType(Name); ok {
		return hijackType
	}

	var ret Type

	// alias type
	if t := GetTypeByStr(typ.Kind().String()); t != nil {
		ret = NewAliasType(Name, pkgPathName, t)
	}

	// before this check, code will not recursive.
	// check level
	if level >= MAXTYPELEVEL {
		return CreateAnyType()
	}
	level++
	// below this code, will recursive

	isInterface := false
	// complex type
	if ret == nil {
		switch typ.Kind() {
		case reflect.Array, reflect.Slice:
			ret = NewSliceType(prog.handlerType(typ.Elem(), level))
		case reflect.Map:
			ret = NewMapType(prog.handlerType(typ.Key(), level), prog.handlerType(typ.Elem(), level))
		case reflect.Struct:
			structType := NewStructType()
			prog.setExternType(Name, structType)
			for i := 0; i < typ.NumField(); i++ {
				field := typ.Field(i)
				fieldType := prog.handlerType(field.Type, level)
				structType.AddField(NewConst(field.Name), fieldType)
				if field.Anonymous && IsObjectType(fieldType) {
					structType.AnonymousField[field.Name] = fieldType.(*ObjectType)
				}
			}
			structType.Finish()
			ret = structType
		case reflect.Func:
			ret = prog.CoverReflectFunctionType(typ, level)
		case reflect.Pointer:
			// t := NewPointerType()
			// t.SetName("Pointer")
			// return t
			ret = prog.handlerType(typ.Elem(), level)
			return ret
		case reflect.UnsafePointer:
			obj := NewObjectType()
			obj.SetName(Name)
			ret = obj
		case reflect.Interface:
			isInterface = true
			ret = NewInterfaceType(Name, pkgPathName)
		case reflect.Chan:
			ret = NewChanType(prog.handlerType(typ.Elem(), level))
		default:
			if ret == nil {
				log.Errorf("cannot handler this type: %s", pkgPathName)
				ret = NewObjectType()
			}
		}
	}

	if ret != nil {
		prog.setExternType(Name, ret)
		if ityp, ok := ret.(*ObjectType); ok {
			ityp.SetName(Name)
			ityp.SetPkgPath(pkgPathName)
		}
	}

	// handler method
	ret.SetMethodGetter(func() map[string]*Function {
		pTyp := reflect.PointerTo(typ)
		methods := make(map[string]*Function, typ.NumMethod()+pTyp.NumMethod())
		handlerMethod := func(typ reflect.Type) {
			for i := 0; i < typ.NumMethod(); i++ {
				method := typ.Method(i)
				funTyp := prog.CoverReflectFunctionType(method.Type, level)
				if isInterface {
					funTyp.Parameter = utils.InsertSliceItem(funTyp.Parameter, ret, 0)
				}
				funTyp.SetName(fmt.Sprintf("%s.%s", pkgPathName, method.Name))
				methods[method.Name] = NewFunctionWithType(method.Name, funTyp)
			}
		}
		handlerMethod(typ)
		handlerMethod(pTyp)
		return methods
	})

	return ret
}

func (b *FunctionBuilder) TryGetSimilarityKey(name, key string) string {
	return b.GetProgram().TryGetSimilarityKey(name, key)
}

func (b *FunctionBuilder) TryBuildExternValue(id string) Value {
	return b.GetProgram().TryBuildExternValue(b, id)
}

func (b *FunctionBuilder) BuildValueFromAny(id string, v any) (value Value) {
	return b.GetProgram().BuildValueFromAny(b, id, v)
}

func (b *FunctionBuilder) CoverReflectFunctionType(itype reflect.Type, level int) *FunctionType {
	return b.GetProgram().CoverReflectFunctionType(itype, level)
}

func (b *FunctionBuilder) handlerType(typ reflect.Type, level int) Type {
	return b.GetProgram().handlerType(typ, level)
}

func (b *FunctionBuilder) TryBuildValueWithoutParent(name string, value Value) {
	scope := b.CurrentBlock.ScopeTable
	head := scope.GetHead()
	if scope.GetParent() == nil || value == nil {
		return
	}
	parentVariable := scope.GetParent().ReadVariable(name)
	if parentVariable == nil {
		variable := head.CreateVariable(name, false)
		head.AssignVariable(variable, value)
	}
}

func BuildFunctionWithSideEffect(b *FunctionBuilder, id string, v any) (value Value) {
	itype := reflect.TypeOf(v)
	prog := b.GetProgram()
	str := id

	switch itype.Kind() {
	case reflect.Func:
		funcType := prog.CoverReflectFunctionType(itype, 0)
		value = NewFunctionWithType(str, funcType)
		if se, ok := prog.ExternSideEffect[str]; ok {
			var modifyId int64 = -1
			for i, k := range se {
				switch k {
				case uint(SideEffectIn):
					p := b.NewParam("in")
					p.FormalParameterIndex = i
					modifyId = p.GetId()
				}
			}
			for i, k := range se {
				switch k {
				case uint(SideEffectOut):
					funcType.SideEffects = append(funcType.SideEffects, &FunctionSideEffect{
						Name:        "out",
						VerboseName: "",
						Modify:      modifyId,
						Variable:    b.CreateVariable("out"),
						forceCreate: true,
						Kind:        PointerSideEffect,
						parameterMemberInner: &parameterMemberInner{
							MemberCallKind:        ParameterCall,
							MemberCallObjectIndex: i,
						},
					},
					)
				}
			}
		}
	}
	if b != nil {
		value.SetRange(b.CurrentRange)
	}
	return
}
