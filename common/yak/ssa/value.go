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
	if v.IsPointer() {
		obj, _ := v.memberOperands()
		if !utils.IsNil(obj) {
			return b.GetOriginValue(obj)
		}
	}
	if ret := v.GetValue(); ret != nil {
		return ret
	}

	obj, key := v.memberOperands()
	if para, ok := ToParameter(obj); ok {
		res := checkCanMemberCallExist(para, key)
		newParamterMember := b.NewParameterMember(res.name, para, key)
		newParamterMember.SetType(res.typ)
		setMemberCallRelationship(para, key, newParamterMember)
		setMemberVerboseName(newParamterMember)
	}
	if !utils.IsNil(obj) {
		ret := checkCanMemberCallExist(obj, key)
		if val := b.PeekValueInThisFunction(ret.name); !utils.IsNil(val) {
			return val
		}
		if val := b.getDefaultMemberOrMethodByClass(obj, key, false); !utils.IsNil(val) {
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
	if utils.IsNil(scope) {
		b.CurrentBlock.restoreScopeIfMissing()
		scope = b.CurrentBlock.ScopeTable
	}
	program := b.GetProgram()
	local := GetFristLocalVariableFromScopeAndParent(scope, name)
	// A local declaration shadows every version of the package slot.
	var ret *Variable
	if len(b.packageBindings) > 0 && local == nil && b.resolveGlobalOnDemand() && b.mutablePackageVariable(name) {
		if current := ReadVariableFromScopeAndParent(scope, b.packageSlot(name)); current != nil && !utils.IsNil(current.GetValue()) {
			b.notePackageRecord(name, current.GetValue())
			ret = current
		}
	}
	if ret == nil {
		ret = ReadVariableFromScopeAndParent(scope, name)
	}
	if ret != nil {
		if local != nil && ret != local &&
			ret.GetCaptured() != nil && local.GetCaptured() != nil &&
			ret.GetCaptured().GetGlobalIndex() != local.GetCaptured().GetGlobalIndex() {
			if ret.GetCross() {
				ret = visibleAfterPointerWrite(scope, name, local)
			} else if preferLocalVariable(ret, local, b.GetLanguage()) {
				ret = local
			}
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
	if b.resolveGlobalOnDemand() {
		// A package global is not a closure variable.  Resolve it directly from
		// the blueprint instead of wrapping it in FreeValue, and only touch the
		// names this function actually reads.
		if program := b.GetProgram(); program != nil && program.GlobalVariablesBlueprint != nil {
			if gv := program.GlobalVariablesBlueprint.GetStaticMember(name); gv != nil {
				if b.mutablePackageVariable(name) {
					gv = b.readPackageInput(b.packageSlot(name), gv)
				}
				b.notePackageRecord(name, gv)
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
	if b.CaptureByValue != nil && b.CaptureByValue(name) {
		if v := b.CaptureValue(name); v != nil {
			return v
		}
	}
	enableReadParent := isClosure()
	if enableReadParent {
		if parentValue, ok := b.getParentFunctionVariable(name); ok {
			// the ret variable should be FreeValue
			noteCapturedByClosure(parentValue, name)
			para := b.BuildFreeValue(name)
			b.bindFreeValue(para, parentValue)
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
		// 	obj,_:= variable.memberOperands()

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

		obj, _ := variable.memberOperands()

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
			if ver := pointerTargetVersion(scope, originName, originGlobalId); ver != nil {
				if val := ver.GetValue(); val != nil {
					return val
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

	if strings.HasPrefix(variable.GetName(), packagePrefix) && !b.IsMain() {
		if value.GetOpcode() == SSAOpcodeMake {
			if name, ok := strings.CutPrefix(variable.GetName(), b.packageSlot("")); ok {
				b.projectPackageRecord(name, nil, value)
			}
		}
		if !b.packageEntry {
			b.recordPackageWrite(variable, value)
		}
	}
	// A mutable Go binding is versioned in the current function and
	// published to callers through its side effects. Only declaration-time
	// writes and unversioned globals update the shared blueprint directly.
	if prog := b.GetProgram(); prog != nil && prog.GlobalVariablesBlueprint != nil {
		name := variable.GetName()
		// An assignment inside a nested block can be a subsequent
		// version of a shadowing declaration, even if it is not local itself.
		if name != "" && prog.GlobalVariablesBlueprint.GetStaticMember(name) != nil &&
			(!b.lexicalLocals() || GetFristLocalVariableFromScopeAndParent(scope, name) == nil) {
			b.finishStructSnapshot(value)
			if b.mutablePackageVariable(name) {
				b.writePackageInput(name, value)
			} else {
				prog.GlobalVariablesBlueprint.RegisterStaticMember(name, value, false)
			}
		}
	}

	// Keep local assignments in SSA, but writes through a by-value record
	// do not update caller storage until the path crosses a reference.
	localMember := false
	if variable.IsMemberCall() {
		if lang := b.GetLanguage(); lang == ssaconfig.C || lang == ssaconfig.GO {
			obj, _ := variable.memberOperands()
			localMember = inlineParameterStorage(obj, lang)
		}
	}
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
			b.bindFreeValue(para, parentValue)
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

// inlineParameterStorage recognizes an uninterrupted path of inline fields
// from a by-value struct formal. Pointer fields and array formals can reach
// the caller's storage, so writes through either still need a side effect.
func inlineParameterStorage(owner Value, lang ssaconfig.Language) bool {
	for !utils.IsNil(owner) {
		if p, ok := ToParameter(owner); ok {
			if p.IsFreeValue {
				return false
			}
			if lang == ssaconfig.GO && IsPointerLike(p.GetProgram(), p.GetId()) {
				return false
			}
			typ := UnderlyingObjectType(p.GetType())
			return typ != nil && typ.Kind == StructTypeKind
		}
		member, ok := ToParameterMember(owner)
		if !ok {
			return false
		}
		typ := UnderlyingObjectType(member.GetType())
		if typ == nil || typ.Kind != StructTypeKind && (lang != ssaconfig.C || typ.Kind != SliceTypeKind) {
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
	// Most repeated stores already carry a link to the addressed
	// declaration. Stop there instead of copying the entire history.
	if target := ssautil.FindVariableByName[Value](scope, name, false, func(v ssautil.VersionedIF[Value]) bool {
		return v.GetGlobalIndex() == globalIndex || v.GetCaptured() != nil && v.GetCaptured().GetGlobalIndex() == globalIndex
	}); target != nil {
		newVariable.SetCaptured(target)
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
	// A pointer write may address an outer declaration hidden by a local.
	// Reusing its version for a lexical assignment would mutate both places.
	if variable, ok := b.getCurrentScopeVariable(name); ok {
		if variable.GetCross() {
			next := b.createVariableEx(name, false, pos...)
			if local := GetFristLocalVariableFromScope(b.CurrentBlock.ScopeTable, name); local != nil {
				// A lexical reassignment after an indirect store still belongs to the
				// local declaration. It must not replace the pending outer write.
				next.SetCaptured(local)
			}
			return next
		}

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
		if b.lexicalLocals() && variable.GetCaptured() != nil && variable.GetCaptured().GetLocal() {
			next := b.createVariableEx(name, false, pos...)
			next.SetCaptured(variable)
			return next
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
	return b.createVariableInScope(scope, name, isLocal, pos...)
}

func (b *FunctionBuilder) createVariableInScope(scope ScopeIF, name string, isLocal bool, pos ...CanStartStopToken) *Variable {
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
	b.CurrentBlock.restoreScopeIfMissing()
	return b.createVariableInScope(b.CurrentBlock.ScopeTable.GetHead(), name, isLocal, pos...)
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
	// A block can lose its scope during a cache flush. Use the same lexical
	// head for lookup, creation and assignment, even if the block detaches.
	v := b.createVariableInScope(headScope, name, false)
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
	if utils.IsNil(scope) {
		return nil, false
	}
	if variable := ReadVariableFromScope(scope, name); variable != nil {
		return variable, true
	}
	return nil, false
}

func (b *FunctionBuilder) getCrossScopeVariable(name string) (*Variable, bool) {
	scope := b.CurrentBlock.ScopeTable
	if utils.IsNil(scope) {
		return nil, false
	}
	if variable := ReadVariableFromScopeAndParent(scope, name); variable != nil {
		return variable, true
	}
	return nil, false
}

// CaptureValue snapshots a variable in the immediately enclosing function.
// Looking through the parent builder lets an intervening closure enforce
// its own capture policy. Calling the closure later must not re-read a
// same-named variable in the caller.
func (b *FunctionBuilder) CaptureValue(name string) *Parameter {
	if b.parentBuilder == nil {
		return nil
	}
	value := b.parentBuilder.PeekValue(name)
	if utils.IsNil(value) {
		return nil
	}
	fv := b.BuildFreeValue(name)
	fv.capture = captureSnapshot
	fv.SetDefault(value)
	fv.SetType(value.GetType())
	return fv
}

func (b *FunctionBuilder) bindFreeValue(p *Parameter, value Value) {
	if _, explicit := b.captureFreeValue[p.GetName()]; explicit {
		p.capture = captureReference
	}
	p.SetDefault(value)
	p.SetType(value.GetType())
	value.AddOccultation(p)
}
