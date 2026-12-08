package ssa

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func getAssignExternErrorPos(scope ScopeIF, variable *Variable) *memedit.Range {
	if variable == nil {
		return nil
	}

	name := variable.GetName()
	for _, candidate := range GetAllVariablesFromScopeAndParent(scope, name) {
		if candidate.DefRange != nil && strings.TrimSpace(candidate.DefRange.GetText()) == name {
			return candidate.DefRange
		}
	}

	current := variable
	for current != nil {
		if current.DefRange != nil && strings.TrimSpace(current.DefRange.GetText()) == name {
			return current.DefRange
		}

		captured, ok := current.GetCaptured().(*Variable)
		if !ok || captured == nil || captured.GetGlobalIndex() == current.GetGlobalIndex() {
			break
		}
		current = captured
	}

	return variable.DefRange
}

// --------------- Read

// ReadValueByVariable get value by variable
func (b *FunctionBuilder) ReadValueByVariable(v *Variable) Value {
	if v == nil {
		return nil
	}
	if ret := v.GetValue(); ret != nil {
		return ret
	}

	if para, ok := ToParameter(v.object); ok {
		res := checkCanMemberCallExist(para, v.key)
		newParamterMember := b.NewParameterMember(res.name, para, v.key)
		newParamterMember.SetType(res.typ)
		setMemberCallRelationship(para, v.key, newParamterMember)
		setMemberVerboseName(newParamterMember)
	}
	if !utils.IsNil(v.object) {
		ret := checkCanMemberCallExist(v.object, v.key)
		if val := b.PeekValueInThisFunction(ret.name); !utils.IsNil(val) {
			return val
		}
		if val := b.getDefaultMemberOrMethodByClass(v.object, v.key, false); !utils.IsNil(val) {
			return val
		}
	}

	return b.ReadValue(v.GetName())
}

// ReadValue get value by name
func (b *FunctionBuilder) ReadValue(name string) Value {
	return b.readValueEx(name, true, true && b.SupportClosure, true)
}

func (b *FunctionBuilder) ReadOrCreateVariable(name string) Value {
	return b.ReadValue(name)
}

func (b *FunctionBuilder) ReadOrCreateMemberCallVariable(caller, callee Value) Value {
	return b.ReadMemberCallValue(caller, callee)
}

func (b *FunctionBuilder) ReadValueInThisFunction(name string) Value {
	return b.readValueEx(name, true, false, true)
}

func (b *FunctionBuilder) PeekValueByVariable(v *Variable) Value {
	if ret := v.GetValue(); ret != nil {
		return ret
	}

	return b.PeekValue(v.GetName())
}

func (b *FunctionBuilder) PeekValue(name string) Value {
	return b.readValueEx(name, false, true && b.SupportClosure, true)
}

func (b *FunctionBuilder) PeekValueInThisFunction(name string) Value {
	return b.readValueEx(name, false, false, true)
}

// for ExternLib
func (b *FunctionBuilder) PeekExternInRoot(name string) Value {
	root := b
	for p := b.parentBuilder; p != nil; p = p.parentBuilder {
		root = p
	}
	return root.readValueEx(name, false, false, false)
}

func (b *FunctionBuilder) readValueFromIncludeStack(name string) Value {
	// read value from include stack
	var value Value
	b.includeStack.ForeachStack(func(program *Program) bool {
		mainFunc := program.GetFunctionEx(string(MainFunctionName), "")
		if mainFunc == nil || mainFunc.ExitBlock == 0 {
			return true
		}
		block, ok := b.GetBasicBlockByID(mainFunc.ExitBlock)
		if !ok {
			return true
		}
		if ret := ReadVariableFromScope(block.ScopeTable, name); ret != nil {
			if value = ret.GetValue(); value != nil {
				return false
			}
		}
		return true
	})
	//5kb
	if value != nil && len(value.String()) <= 1024*5 {
		return value
	}
	return nil
}
func (b *FunctionBuilder) readValueEx(
	name string,
	create bool, // disable create undefine
	enableClosureFreeValue bool, // disable free-value
	tryExtern bool,
) Value {
	scope := b.CurrentBlock.ScopeTable
	program := b.GetProgram()
	local := GetFristLocalVariableFromScopeAndParent(scope, name)

	if ret := ReadVariableFromScopeAndParent(scope, name); ret != nil {
		preferLocal := true
		switch b.GetLanguage() {
		case ssaconfig.Yak:
			preferLocal = preferLocalVariable(ret, local)
		case ssaconfig.C:
			// While building a loop, its condition phi has no incoming
			// edges yet. The enclosing local is the initial value, not the
			// value of the current iteration (including in an array index).
			if phi, ok := ToPhi(ret.GetValue()); ok && len(phi.Edge) == 0 {
				preferLocal = false
			}
		}
		if local != nil && preferLocal &&
			ret.GetCaptured() != nil && local.GetCaptured() != nil &&
			ret.GetCaptured().GetGlobalIndex() != local.GetCaptured().GetGlobalIndex() {
			ret = local
		}
		if b.CurrentRange != nil {
			ret.AddRange(b.CurrentRange, false)
			// set offset variable
			if program != nil {
				program.SetOffsetVariable(ret, b.CurrentRange)
			}
		}
		if value := ret.GetValue(); value != nil {
			// has value, just return
			return value
		}
	}
	val := b.readValueFromIncludeStack(name)
	if val != nil {
		return val
	}
	if b.GetLanguage() == ssaconfig.GO {
		// A package global is not a closure variable.  Resolve it directly from
		// the blueprint instead of wrapping it in FreeValue, and only touch the
		// names this function actually reads.
		if program := b.GetProgram(); program != nil && program.GlobalVariablesBlueprint != nil {
			if gv := program.GlobalVariablesBlueprint.GetStaticMember(name); gv != nil {
				if b.CurrentRange != nil {
					program.SetOffsetValue(gv, b.CurrentRange)
				}
				return gv
			}
		}
	}
	isClosure := func() bool {
		if enableClosureFreeValue {
			return true
		}
		_, ok := b.captureFreeValue[name]
		if ok {
			return true
		}
		return false
	}
	enableReadParent := isClosure()
	if enableReadParent {
		if parentValue, ok := b.getParentFunctionVariable(name); ok {
			// the ret variable should be FreeValue
			noteCapturedByClosure(parentValue, name)
			para := b.BuildFreeValue(name)
			para.SetDefault(parentValue)
			para.SetType(parentValue.GetType())
			parentValue.AddOccultation(para)
			return para
		}
	}

	if ret := b.TryBuildExternValue(name); ret != nil && tryExtern {

		// create variable for extern lib value
		variable := ret.GetVariable(name)
		if variable == nil {
			variable = b.CreateVariable(name)
			ret.AddVariable(variable)
			variable.Assign(ret)
		} else {
			variable.AddRange(b.CurrentRange, true)
		}
		// set offset value for extern value
		if program != nil {
			program.SetOffsetValue(ret, b.CurrentRange)
		}
		return ret
	}

	// Fallback: try GlobalVariablesBlueprint for package-level globals.
	// This handles closures and other cases where LoadGlobalVariable was
	// not called (buildGlobal=false) but a global variable is referenced.
	if program != nil && program.GlobalVariablesBlueprint != nil {
		if gv, ok := program.GetGlobalVariable(name); ok && gv != nil && !utils.IsNil(gv) {
			variable := b.CreateVariable(name)
			b.AssignVariable(variable, gv)
			return gv
		}
	}

	if enableReadParent && create {
		if b.parentScope != nil {
			return b.BuildFreeValue(name)
		}
	}
	if create {
		return b.writeUndefine(name)
	}
	return nil
}

func (b *FunctionBuilder) writeUndefine(variable string, names ...string) *Undefined {
	name := variable
	if len(names) > 0 {
		name = names[0]
	}
	undefine := b.EmitUndefined(name)
	v := b.CreateVariableForce(variable)
	b.AssignVariable(v, undefine)
	return undefine
}

// ------------------- Assign

func (b *FunctionBuilder) builderDebugContext() string {
	if b == nil {
		return "builder=<nil>"
	}

	programName := "<nil>"
	cacheMode := "<nil>"
	functionName := "<nil>"
	var functionID int64
	if b.Function != nil {
		functionName = b.Function.GetName()
		functionID = b.Function.GetId()
		if program := b.Function.GetProgram(); program != nil {
			programName = program.GetProgramName()
			if program.Cache != nil {
				cacheMode = program.Cache.InstructionCacheMode()
			}
		}
	}

	blockName := "<nil>"
	var blockID int64
	scopeName := "<nil>"
	if b.CurrentBlock != nil {
		blockName = b.CurrentBlock.GetName()
		blockID = b.CurrentBlock.GetId()
		if scope := b.CurrentBlock.ScopeTable; !utils.IsNil(scope) {
			scopeName = scope.GetScopeName()
		}
	}

	return fmt.Sprintf("program=%q function=%s#%d block=%s#%d scope=%s cache=%s",
		programName, functionName, functionID, blockName, blockID, scopeName, cacheMode)
}

// AssignVariable  assign value to variable
func (b *FunctionBuilder) AssignVariable(variable *Variable, value Value) {
	if variable == nil {
		valueName := "<nil>"
		if !utils.IsNil(value) {
			valueName = value.GetName()
		}
		log.Errorf("assign variable is nil: value=%q %s", valueName, b.builderDebugContext())
		return
	}
	// log.Infof("AssignVariable: %v, %v typ %s", variable.GetName(), value.GetName(), value.GetType())
	name := variable.GetName()
	_ = name
	if utils.IsNil(value) {
		log.Debugf("assign nil value to variable: %v, it will not work on ssa ir format", name)
		return
	}
	if b == nil || b.CurrentBlock == nil {
		log.Errorf("assign variable %q: current block is nil (%s)", name, b.builderDebugContext())
		return
	}
	if b.capturedNames != nil && b.capturedNames.Have(name) {
		markCapturedByClosure(value)
	}
	scope := b.CurrentBlock.ScopeTable
	if utils.IsNil(scope) {
		b.CurrentBlock.restoreScopeIfMissing()
		scope = b.CurrentBlock.ScopeTable
	}
	if utils.IsNil(scope) {
		log.Errorf("assign variable %q: ScopeTable is nil (%s)", name, b.builderDebugContext())
		return
	}
	if variable.IsPointer() {
		// variable.SetPointHandler(func(valueTmp Value, scopet ssautil.ScopedVersionedTableIF[Value]) {
		// 	tmp := b.CurrentBlock.ScopeTable
		// 	defer func() {
		// 		b.CurrentBlock.ScopeTable = tmp
		// 	}()

		// 	b.CurrentBlock.ScopeTable = scopet
		// 	obj := variable.object

		// 	v := b.CreateMemberCallVariable(obj, b.EmitConstInstPlaceholder("@value"))
		// 	p := b.CreateMemberCallVariable(obj, b.EmitConstInstPlaceholder("@pointer"))
		// 	p.SetKind(ssautil.PointerVariable)
		// 	scopet.AssignVariable(v, value)
		// 	if p.GetValue() == nil {
		// 		scopet.AssignVariable(p, variable.GetValue())
		// 	}

		// 	n := strings.TrimPrefix(variable.GetValue().String(), "&")
		// 	originName, originGlobalId := SplitName(n)
		// 	_ = originGlobalId

		// 	newValue := b.CopyValue(value)
		// 	newValue.SetName(originName)
		// 	newValue.SetVerboseName(originName)

		// 	newVariable := b.CreateVariableById(originName)
		// 	if v := b.CreateVariableGlobalIndex(originName, originGlobalId); v != nil {
		// 		newVariable.SetCaptured(v)
		// 	}
		// 	scopet.AssignVariable(newVariable, newValue)
		// })
		// variable.PointHandler(value, scope)

		obj := variable.object

		v := b.CreateMemberCallVariable(obj, b.EmitConstInstPlaceholder("@value"))
		p := b.CreateMemberCallVariable(obj, b.EmitConstInstPlaceholder("@pointer"))
		p.SetKind(ssautil.PointerVariable)
		scope.AssignVariable(v, value)
		if p.GetValue() == nil {
			scope.AssignVariable(p, variable.GetValue())
		}

		// Pointers only reach a handful of targets in practice, so a slice with a
		// linear duplicate check is cheaper than a map here -- and it keeps the
		// emit order deterministic (a map would scramble CopyValue id allocation).
		targets := b.collectPointerTargets(variable.GetValue())
		multiTarget := len(targets) > 1

		getOriginCurrentValue := func(originName string, originGlobalId int) Value {
			for _, ver := range GetAllVariablesFromScopeAndParent(scope, originName) {
				if ver.GetGlobalIndex() == originGlobalId {
					if val := ver.GetValue(); val != nil {
						return val
					}
					break
				}
			}
			if val := b.PeekValueInThisFunction(originName); val != nil {
				return val
			}
			return b.EmitUndefined(originName)
		}

		for _, target := range targets {
			newValue := b.CopyValue(value)
			newValue.SetName(target.name)
			newValue.SetVerboseName(target.name)

			assignValue := Value(newValue)
			if multiTarget {
				oldValue := getOriginCurrentValue(target.name, target.globalID)
				assignValue = b.EmitPhi(target.name, Values{oldValue, newValue})
			}

			if newVariable := b.CreateVariableGlobalIndex(target.name, target.globalID); newVariable != nil {
				b.AssignVariable(newVariable, assignValue)
				newVariable.SetCross(true)
			}
		}
	} else {
		scope.AssignVariable(variable, value)
	}

	// If this variable is a global variable (registered in StaticMember),
	// update StaticMember immediately so that subsequent files/functions
	// see the updated value. This replaces the old approach of traversing
	// GetLastWinsMemberPairs after init() to call TryUpdateGlobalVariableByName.
	// The immediate update works in both memory and DB modes because it
	// doesn't depend on scope lookup after block transitions.
	if prog := b.GetProgram(); prog != nil && prog.GlobalVariablesBlueprint != nil {
		name := variable.GetName()
		if name != "" && prog.GlobalVariablesBlueprint.GetStaticMember(name) != nil {
			prog.GlobalVariablesBlueprint.RegisterStaticMember(name, value, false)
		}
	}

	// Assign the local SSA version even for a by-value C argument. Only
	// suppress its outgoing writeback: caller-visible storage is unchanged.
	localMember := variable.IsMemberCall() && b.GetLanguage() == ssaconfig.C && cInlineParameterStorage(variable.object)
	if val, ok := b.lookupRefParameter(variable.GetName()); ok && !localMember {
		b.AddForceSideEffect(variable, value, val.Index, val.Kind)
	}
	if value.GetName() == variable.GetName() {
		if value.GetOpcode() == SSAOpcodeFreeValue || value.GetOpcode() == SSAOpcodeParameter {
			// Explicit local declarations are allowed to shadow an external symbol.
			// Reporting ContAssignExtern here makes ordinary locals such as `x` or
			// `bin` fail merely because a host/plugin exports the same name.
			if !variable.GetLocal() && b.TryBuildExternValue(variable.GetName()) != nil {
				b.NewErrorWithPos(Warn, SSATAG, getAssignExternErrorPos(scope, variable), ContAssignExtern(variable.GetName()))
			}
			return
		}
	}

	if b.isTryBuildValue() && !variable.GetLocal() {
		b.TryBuildValueWithoutParent(variable.GetName(), value)
	}

	if !variable.GetLocal() && b.TryBuildExternValue(variable.GetName()) != nil {
		b.NewErrorWithPos(Warn, SSATAG, getAssignExternErrorPos(scope, variable), ContAssignExtern(variable.GetName()))
	}

	// if not freeValue, or not `a = a`(just create FreeValue)
	_, exist := b.captureFreeValue[name]
	if !variable.GetLocal() && (exist || b.SupportClosure) {
		if parentValue, ok := b.getParentFunctionVariable(variable.GetName()); ok &&
			GetFristLocalVariableFromScopeAndParent(scope, variable.GetName()) == nil {
			parentValue.AddMask(value)
			v := parentValue.GetVariable(variable.GetName())
			b.AddSideEffect(v, value)
			para := b.BuildFreeValue(variable.GetName())
			para.SetDefault(parentValue)
			para.SetType(parentValue.GetType())
			parentValue.AddOccultation(para)
			// scope.AssignVariable ran before BuildFreeValue installed the
			// free-value parameter, so the first branch saw no parent and was
			// left out of the phi. Register again now that the parameter exists.
			noteCapturedByClosure(parentValue, variable.GetName())
			scope.RegisterCapturedVariable(variable)
		}
	}
	if _, ok := b.lookupRefParameter(variable.GetName()); !ok && !localMember {
		b.CheckMemberSideEffect(variable, value)
	}

	if !value.IsExtern() || value.GetName() != variable.GetName() {
		// if value not extern instance
		// or variable assign by extern instance (extern instance but name not equal)
		b.GetProgram().SetInstructionWithName(variable.GetName(), value)
	}
}

// cInlineParameterStorage recognizes an uninterrupted path of inline fields
// from a by-value struct formal. Pointer fields and array formals can reach
// the caller's storage, so writes through either still need a side effect.
func cInlineParameterStorage(owner Value) bool {
	for !utils.IsNil(owner) {
		if p, ok := ToParameter(owner); ok {
			return !p.IsFreeValue && p.GetType().GetTypeKind() == StructTypeKind
		}
		member, ok := ToParameterMember(owner)
		if !ok {
			return false
		}
		if kind := member.GetType().GetTypeKind(); kind != StructTypeKind && kind != SliceTypeKind {
			return false
		}
		// A formal member is built after its parent. Do not follow a
		// reverse ownership edge introduced later by an assignment.
		parent := member.GetObject()
		if parent == nil || parent.GetId() >= member.GetId() {
			return false
		}
		owner = parent
	}
	return false
}

type pointerTarget struct {
	name     string
	globalID int
}

// collectPointerTargets flattens the pointer value in front of a `*p = ...`
// store into the set of `(name, globalID)` origin variables it may refer to.
//
// Pointers only reach a handful of targets in practice, so a slice with a
// linear duplicate check is cheaper than a map here -- and it keeps the emit
// order deterministic (a map would scramble CopyValue id allocation).
//
// Phi edges become cyclic as soon as an address is reassigned inside a loop
// body (`while (...) { *p++ = x; }`): the loop-carried `@pointer` member phi
// then references itself, directly or through a second phi. The walk therefore
// carries an explicit visited set; without it a two-phi cycle recurses forever
// and the resulting goroutine stack overflow aborts the whole engine process.
func (b *FunctionBuilder) collectPointerTargets(pointer Value) []pointerTarget {
	targets := make([]pointerTarget, 0, 4)
	if b == nil || utils.IsNil(pointer) {
		return targets
	}

	visitedPhi := make(map[*Phi]struct{})
	var collect func(Value)
	collect = func(current Value) {
		if utils.IsNil(current) {
			return
		}
		if phi, ok := current.(*Phi); ok {
			if _, visited := visitedPhi[phi]; visited {
				return
			}
			visitedPhi[phi] = struct{}{}
			for _, edgeID := range phi.Edge {
				if edgeVal, ok := b.GetValueById(edgeID); ok && !utils.IsNil(edgeVal) {
					collect(edgeVal)
				}
			}
			return
		}

		n := strings.TrimPrefix(current.String(), "&")
		originName, originGlobalId := SplitName(n)
		if originName == "" || originGlobalId == 0 {
			return
		}
		for _, existing := range targets {
			if existing.name == originName && existing.globalID == originGlobalId {
				return
			}
		}
		targets = append(targets, pointerTarget{name: originName, globalID: originGlobalId})
	}

	collect(pointer)
	return targets
}

// ------------------- Create

// CreateVariable create variable
func (b *FunctionBuilder) CreateLocalVariable(name string) *Variable {
	return b.createVariableEx(name, true)
}

func (b *FunctionBuilder) CreateVariableForce(name string, pos ...CanStartStopToken) *Variable {
	return b.createVariableEx(name, false, pos...)
}

func (b *FunctionBuilder) CreateVariableCross(name string, pos ...CanStartStopToken) *Variable {
	if variable, ok := b.getCrossScopeVariable(name); ok {
		if value := variable.GetValue(); value != nil {
			return variable
		}
	}
	return b.createVariableEx(name, false, pos...)
}

func (b *FunctionBuilder) CreateVariableGlobalIndex(name string, globalIndex int) *Variable {
	scope := b.CurrentBlock.ScopeTable

	newVariable := b.CreateVariableById(name)
	for _, v := range GetAllVariablesFromScopeAndParent(scope, name) {
		if v.GetGlobalIndex() == globalIndex {
			newVariable.SetCaptured(v)
		}
	}
	return newVariable
}

func (b *FunctionBuilder) CreateVariableById(name string, pos ...CanStartStopToken) *Variable {
	scope := b.CurrentBlock.ScopeTable

	ret := scope.CreateVariable(name, false)
	variable := ret.(*Variable)

	r := b.CurrentRange
	if r == nil && len(pos) > 0 {
		r = b.GetCurrentRange(pos[0])
	}
	if r != nil {
		variable.SetDefRange(r)
	}
	// set offset variable for program
	program := b.GetProgram()
	if program != nil {
		program.SetOffsetVariable(variable, b.CurrentRange)
	}
	return variable
}

func (b *FunctionBuilder) CreateVariable(name string, pos ...CanStartStopToken) *Variable {
	if variable, ok := b.getCurrentScopeVariable(name); ok {
		if value := variable.GetValue(); value != nil {
			if _, ok := ToConstInst(value); ok {
				return variable
			}
			if _, ok := ToMake(value); ok {
				return variable
			}
			if _, ok := value.(*SideEffect); ok {
				return variable
			}
		}
	}
	return b.createVariableEx(name, false, pos...)
}

func (b *FunctionBuilder) createVariableEx(name string, isLocal bool, pos ...CanStartStopToken) *Variable {
	if b == nil || b.CurrentBlock == nil {
		log.Errorf("create variable %q: current block is nil (%s)", name, b.builderDebugContext())
		return nil
	}
	scope := b.CurrentBlock.ScopeTable
	if utils.IsNil(scope) {
		b.CurrentBlock.restoreScopeIfMissing()
		scope = b.CurrentBlock.ScopeTable
	}
	if utils.IsNil(scope) {
		log.Errorf("create variable %q: ScopeTable is nil (%s)", name, b.builderDebugContext())
		return nil
	}
	ret := scope.CreateVariable(name, isLocal)
	variable := ret.(*Variable)

	r := b.CurrentRange
	if r == nil && len(pos) > 0 {
		r = b.GetCurrentRange(pos[0])
	}
	if r != nil {
		variable.SetDefRange(r)
	}
	// set offset variable for program
	program := b.GetProgram()
	if program != nil {
		program.SetOffsetVariable(variable, b.CurrentRange)
	}
	return variable
}

func (b *FunctionBuilder) CreateVariableHead(name string, pos ...CanStartStopToken) *Variable {
	return b.CreateVariableHeadEx(name, false, pos...)
}

func (b *FunctionBuilder) CreateVariableHeadEx(name string, isLocal bool, pos ...CanStartStopToken) *Variable {
	scope := b.CurrentBlock.ScopeTable
	headScope := scope.GetHead()

	ret := headScope.CreateVariable(name, isLocal)
	variable := ret.(*Variable)

	r := b.CurrentRange
	if r == nil && len(pos) > 0 {
		r = b.GetCurrentRange(pos[0])
	}
	if r != nil {
		variable.SetDefRange(r)
	}
	// set offset variable for program
	program := b.GetProgram()
	if program != nil {
		program.SetOffsetVariable(variable, b.CurrentRange)
	}
	return variable
}

// // CreateLocalVariable create local variable
// func (b *FunctionBuilder) CreateLocalVariable(name string) *Variable {
// 	scope := b.CurrentBlock.ScopeTable
// 	ret := scope.CreateLocalVariable(name).(*Variable)
// 	ret.SetDefRange(b.CurrentRange)
// 	return ret
// }

// func (b *FunctionBuilder) getMemberCallVariable(value, key Value) string {
// 	return name
// }

// --------------- `f.freeValue`

// freeValueMap returns the builder's free-value map, creating it on first
// use. b.Function may be a function rebuilt from DB (compile-unit spill +
// lazy reload) whose FreeValues was never initialized.
func (b *FunctionBuilder) freeValueMap() map[*Variable]int64 {
	if b.FreeValues == nil {
		b.FreeValues = make(map[*Variable]int64)
	}
	return b.FreeValues
}

func (b *FunctionBuilder) BuildFreeValue(name string) *Parameter {
	defer b.Function.markPersistenceDirty()
	b.CurrentBlock.restoreScopeIfMissing()
	scope := b.CurrentBlock.ScopeTable
	headScope := scope.GetHead()
	if variable := headScope.ReadVariable(name); variable != nil {
		value := variable.GetValue()
		// TODO: 这里读取到的freevalue可能是同名但是不同variable的情况（由side-effect生成的修改外部的freevalue）
		if freeValue, ok := ToParameter(value); ok && freeValue.IsFreeValue && name == freeValue.GetName() {
			return freeValue
		} else {
			freeValue := NewParam(name, true, b)
			b.freeValueMap()[variable.(*Variable)] = freeValue.GetId()
			return freeValue
		}
	}

	freeValue := NewParam(name, true, b)
	v := b.CreateVariableHead(name)
	headScope.AssignVariable(v, freeValue)
	b.freeValueMap()[v] = freeValue.GetId()

	// b.WriteVariable(variable, freeValue)
	return freeValue
}

func (b *FunctionBuilder) BuildFreeValueByVariable(variable *Variable) *Parameter {
	b.CurrentBlock.restoreScopeIfMissing()
	scope := b.CurrentBlock.ScopeTable
	headScope := scope.GetHead()

	name := variable.GetName()
	freeValue := NewParam(name, true, b)
	freeValue.SetRange(b.CurrentRange)
	if find := headScope.ReadVariable(name); find != nil && variable != find {
		if freeValueFinded, ok := ToParameter(find.GetValue()); ok {
			return freeValueFinded
		}
	} else {
		//b.FreeValues[variable] = freeValue
		// b.WriteVariable(variable, freeValue)
	}
	return freeValue
}

func (b *FunctionBuilder) IsParentFunctionVariable(v *Variable) bool {
	_, ok := b.getParentFunctionVariable(v.GetName())
	return ok
}

func (b *FunctionBuilder) getParentFunctionVariable(name string) (Value, bool) {
	// in closure function
	// check is Capture parent-function value
	parentScope := b.parentScope
	for parentScope != nil {
		if parentVariable := ReadVariableFromScopeAndParent(parentScope.scope, name); parentVariable != nil {
			// A released value keeps its id and reloads through GetValue. The
			// bare Value field is nil after release, so returning it as a found
			// value handed a nil interface to SetDefault.
			if value := parentVariable.GetValue(); !utils.IsNil(value) {
				return value, true
			}
		}
		parentScope = parentScope.next
	}
	return nil, false
}

func (b *FunctionBuilder) getCurrentScopeVariable(name string) (*Variable, bool) {
	scope := b.CurrentBlock.ScopeTable
	if variable := ReadVariableFromScope(scope, name); variable != nil {
		return variable, true
	}
	return nil, false
}

func (b *FunctionBuilder) getCrossScopeVariable(name string) (*Variable, bool) {
	scope := b.CurrentBlock.ScopeTable
	if variable := ReadVariableFromScopeAndParent(scope, name); variable != nil {
		return variable, true
	}
	return nil, false
}
