package ssa

import (
	"fmt"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

func (p *Program) NewFunction(name string) *Function {
	return p.NewFunctionWithParent(name, nil)
}

func (p *Program) NewFunctionWithParent(name string, parent *Function) *Function {
	index := p.Funcs.Len()
	if index == 0 && name == "" {
		name = "main"
	}
	if name == "" {
		if parent != nil {
			name = fmt.Sprintf("%s$%d", parent.GetName(), index)
		} else {
			name = fmt.Sprintf("AnonymousFunc-%d", index)
		}
	}
	f := &Function{
		LazyBuilder: newProgramLazyBuilder(p, "Function:"+name),
		Params:      make([]int64, 0),
		hasEllipsis: false,
		Blocks:      make([]int64, 0),
		EnterBlock:  0,
		ExitBlock:   0,
		ChildFuncs:  make([]int64, 0),
		FreeValues:  make(map[*Variable]int64),
		SideEffects: make([]*FunctionSideEffect, 0),
		builder:     nil,
	}
	f.initValue()
	if p != nil {
		f.compileUnitKey = p.CurrentCompileUnit()
	}
	f.SetName(name)
	f.SetProgram(p)
	p.SetVirtualRegister(f)

	if parent != nil {
		parent.addAnonymous(f)
		// Pos: parent.CurrentPos,
		f.SetRange(parent.builder.CurrentRange)
	} else {
		// p.Funcs[name] = f
		if _, ok := p.Funcs.Get(name); ok {
			log.Debugf("function %s already exists", name)
			name = fmt.Sprintf("%s$%d", name, index)
		}
		p.Funcs.Set(name, f)
	}
	// function 's Range is essential!
	if f.GetRange() == nil {
		// if editor := p.getCurrentEditor(); editor != nil {
		// 	f.SetRangeInit(editor)
		// } else {
		if f.GetParent() != nil {
			log.Warnf("the program must contains a editor to init function range: %v", p.Name)
		}
		// }
	}

	enter := f.NewBasicBlock("entry")
	enter.SetScope(NewScope(f, p.GetProgramName()))
	f.EnterBlock = enter.GetId()
	return f
}

func (f *Function) SetCurrentBlueprint(blueprint *Blueprint) {
	f.currentBlueprint = blueprint
}

func (f *Function) GetOrCreateBuilder() *FunctionBuilder {
	if f == nil {
		return nil
	}
	if f.builder != nil {
		return f.builder
	}

	var editor *memedit.MemEditor
	if prog := f.GetProgram(); prog != nil {
		editor = prog.GetCurrentEditor()
	}
	return NewBuilder(editor, f, nil)
}

func (f *Function) GetCurrentBlueprint() *Blueprint {
	return f.currentBlueprint
}
func (f *Function) GetType() Type {
	if f == nil {
		return defaultAnyType
	}
	f.typeMu.RLock()
	ft := f.Type
	f.typeMu.RUnlock()
	if ft != nil {
		return ft
	}
	return defaultAnyType
}

func (f *Function) AddThrow(vs ...Value) {
	defer f.markPersistenceDirty()
	f.Throws = append(f.Throws, lo.Map(vs, func(v Value, _ int) int64 {
		return v.GetId()
	})...)
}

func (f *Function) SetType(t Type) {
	if utils.IsNil(f) || utils.IsNil(t) {
		return
	}
	defer f.markPersistenceDirty()

	if funTyp, ok := ToFunctionType(t); ok {
		f.typeMu.Lock()
		f.Type = funTyp
		f.typeMu.Unlock()
		// Final persistence closes the type store before dirty IR. Register
		// a replacement now so its row exists when that IR is saved.
		f.anValue.typId = f.anValue.cacheType(funTyp)
	} else if t.GetTypeKind() == AnyTypeKind {
		// Assigning AnyType to a function is an expected, benign condition that
		// fires once per function on large projects (hadoop scan produced ~59k
		// lines). Demote to debug so it no longer floods the scan log; use
		// YAK_SSA_LOG_LEVEL=debug to trace it.
		log.Debugf("skip any type for Function: %v alias: %v", f.name, f.GetVerboseName())
	} else if t != nil {
		log.Warnf("ssa.Function type cannot be set type from: %v", t)
	}
}

func (f *Function) SetGeneric(b bool) {
	f.isGeneric = b
}

func (f *Function) IsGeneric() bool {
	return f.isGeneric
}

func (f *Function) GetFunc() *Function {
	return f
}

// GetCachedFunc returns self (Function already has the pointer, no cache access needed).
func (f *Function) GetCachedFunc() *Function {
	return f
}

func (f *Function) addAnonymous(anon *Function) {
	defer f.markPersistenceDirty()
	defer anon.markPersistenceDirty()
	f.ChildFuncs = append(f.ChildFuncs, anon.GetId())
	anon.parent = f.GetId()
}

func (f *FunctionBuilder) NewParam(name string, pos ...CanStartStopToken) *Parameter {
	p := NewParam(name, false, f)
	f.appendParam(p, pos...)
	return p
}

// A constant member of a formal is an input even if its first use
// occurs inside just one arm. Dynamic keys depend on their evaluation
// site and must stay in the current lexical scope.
func (f *FunctionBuilder) bindFormalMember(name string, key Value, member *ParameterMember) {
	if key != nil && key.GetOpcode() == SSAOpcodeConstInst {
		if entry := member.GetBlock(); entry != nil && entry.ScopeTable != nil && f.CurrentBlock != nil && f.CurrentBlock != entry && f.CurrentBlock.ScopeTable != nil && f.CurrentBlock.ScopeTable.IsSameOrSubScope(entry.ScopeTable) {
			defer f.SetCurrent(member, true)()
		}
	}
	variable := f.CreateVariable(name)
	f.AssignVariable(variable, member)
}

// Call binding may discover another input after Finish, for example
// when a deferred import resolves. Invalidate the materialized slice
// rather than letting a later spill expose a different parameter list.
func (f *Function) appendParameterMember(pm *ParameterMember) {
	f.typeMu.Lock()
	pm.FormalParameterIndex = len(f.ParameterMembers)
	f.ParameterMembers = append(f.ParameterMembers, pm.GetId())
	if f.Type != nil && f.Type.This == f {
		f.Type.ParameterMember = nil
	}
	f.typeMu.Unlock()
	pm.markPersistenceDirty()
}

func (f *FunctionBuilder) NewParameterMember(name string, obj *Parameter, key Value) *ParameterMember {
	defer f.Function.markPersistenceDirty()
	// A loop body or a recursive walk re-reads the same parameter member many
	// times (n.left inside Walk's own recursive call). Each miss used to append
	// another identical member, which is the per-pattern duplication that fed
	// the exponential blow-up; reuse the member already bound to this name when
	// it resolved the same key.
	if pm := f.reusableParameterMember(name, obj, key); pm != nil {
		return pm
	}
	// First-level source reads are bounded by the source itself. A
	// broad struct does not exhaust the quota for synthesized call inputs.
	paraMember := NewParamMember(name, f, obj, key)
	f.Function.appendParameterMember(paraMember)
	if f.MarkedThisObject != nil &&
		obj.GetDefault() != nil &&
		f.MarkedThisObject.GetId() == obj.GetDefault().GetId() {
		f.SetMethod(true, obj.GetType())
	}
	f.bindFormalMember(name, key, paraMember)
	return paraMember
}
func (f *FunctionBuilder) NewMoreParameterMember(name string, member *ParameterMember, key Value) *ParameterMember {
	defer f.Function.markPersistenceDirty()
	// The same member path is read repeatedly (a loop body re-visits n.left),
	// and each miss used to append another identical member to the function.
	// Reuse the one already in scope when the key matches.
	if pm := f.reusableMoreParameterMember(name, member, key); pm != nil {
		return pm
	}
	if parameterMemberBudgetExhausted(member, f.Function) {
		f.reportMemberLimit("parameter member depth or count exhausted")
		return nil
	}
	paraMember := NewMoreParamMember(name, f, member, key)
	f.bindFormalMember(name, key, paraMember)
	f.Function.appendParameterMember(paraMember)
	return paraMember
}

// reusableParameterMember returns the first-hop member already bound to name
// when it was built from the same parameter and the same key. Reuse must not
// cross functions (a nested function sees its own scope) and must not fire on a
// free value that merely shares the name with a parameter, so the check also
// compares the function pointer and the member kind.
func (f *FunctionBuilder) reusableParameterMember(name string, obj *Parameter, key Value) *ParameterMember {
	if f.Function == nil || utils.IsNil(key) || utils.IsNil(obj) {
		return nil
	}
	existing := f.PeekValueInThisFunction(name)
	if existing == nil {
		return nil
	}
	pm, ok := ToParameterMember(existing)
	if !ok || pm.MemberCallKey != key.GetId() {
		return nil
	}
	if pm.GetFunc() != f.Function || pm.depth != 1 || pm.ObjectName != obj.GetName() {
		return nil
	}
	if obj.IsFreeValue || obj.IsPackageInput() {
		return pmIfKind(pm, FreeValueMemberCall)
	}
	if pm.MemberCallKind != ParameterMemberCall || pm.MemberCallObjectIndex != obj.FormalParameterIndex {
		return nil
	}
	return pm
}

// reusableMoreParameterMember is the same reuse for members built on top of an
// existing member: the parent must be the same member at the same index and the
// result must sit exactly one hop deeper.
func (f *FunctionBuilder) reusableMoreParameterMember(name string, member *ParameterMember, key Value) *ParameterMember {
	if f.Function == nil || utils.IsNil(key) || utils.IsNil(member) {
		return nil
	}
	existing := f.PeekValueInThisFunction(name)
	if existing == nil {
		return nil
	}
	pm, ok := ToParameterMember(existing)
	if !ok || pm.MemberCallKey != key.GetId() {
		return nil
	}
	if pm.GetFunc() != f.Function || pm.MemberCallKind != MoreParameterMember {
		return nil
	}
	if pm.MemberCallObjectName != member.GetName() || pm.MemberCallObjectIndex != member.FormalParameterIndex {
		return nil
	}
	if pm.depth != member.depth+1 {
		return nil
	}
	return pm
}

// pmIfKind keeps the free-value branch of reusableParameterMember readable.
func pmIfKind(pm *ParameterMember, kind ParameterMemberCallKind) *ParameterMember {
	if pm.MemberCallKind != kind {
		return nil
	}
	return pm
}

func (f *FunctionBuilder) appendParam(p *Parameter, token ...CanStartStopToken) {
	defer f.Function.markPersistenceDirty()
	defer p.markPersistenceDirty()
	f.Params = append(f.Params, p.GetId())
	p.FormalParameterIndex = len(f.Params) - 1
	p.IsFreeValue = false
	// A local parameter can shadow an initialized package binding.
	variable := f.createVariableEx(p.GetName(), f.lexicalLocals(), token...)
	variable.AddRange(f.CurrentRange, false)
	f.AssignVariable(variable, p)
}

// CommonPhiInput returns the original value when every incoming edge
// names the same definition. A loop-carried or unresolved edge is not
// evidence of equality. Do not change the phi or its control edges.
func CommonPhiInput(value Value) Value {
	phi, ok := ToPhi(value)
	if !ok || len(phi.Edge) < 2 || len(phi.LoopCarriedEdges) != 0 {
		return value
	}
	id := phi.Edge[0]
	if id <= 0 || id == phi.GetId() {
		return value
	}
	for _, edge := range phi.Edge[1:] {
		if edge != id {
			return value
		}
	}
	if input, ok := phi.GetValueById(id); ok && input != nil {
		return input
	}
	return value
}

// CommonReturnValue reports a single definition shared by every return
// instruction. In particular, one arbitrary exit cannot identify the
// actual argument supplying an aggregate in a multi-exit function.
func (f *Function) CommonReturnValue() Value {
	var result Value
	for _, id := range f.Return {
		raw, ok := f.GetValueById(id)
		if !ok {
			return nil
		}
		ret, ok := ToReturn(raw)
		if !ok || len(ret.Results) != 1 {
			return nil
		}
		value, ok := f.GetValueById(ret.Results[0])
		if !ok || utils.IsNil(value) {
			return nil
		}
		value = CommonPhiInput(value)
		if result != nil && result.GetId() != value.GetId() {
			return nil
		}
		result = value
	}
	return result
}

func (f *Function) ReturnValue() []Value {
	exitBlock, ok := f.GetBasicBlockByID(f.ExitBlock)
	if !ok || exitBlock == nil {
		log.Warnf("function exit block cannot convert to BasicBlock: %v", f.ExitBlock)
		return nil
	}
	if len(exitBlock.Insts) == 0 {
		return nil
	}
	ret, ok := ToReturn(exitBlock.LastInst())
	if !ok || ret == nil {
		return nil
	}
	return f.GetValuesByIDs(ret.Results)
}

func (f *Function) IsMain() bool {
	return f.GetName() == string(MainFunctionName)
}

func (f *Function) GetParent() *Function {
	if f.parent <= 0 {
		return nil
	}

	parent, ok := f.GetValueById(f.parent)
	if !ok || parent == nil {
		log.Warnf("function parent not found: %v", f.parent)
		return nil
	}
	fu, ok := ToFunction(parent)
	if ok {
		return fu
	}
	log.Warnf("function parent cannot convert to Function: %v", parent)
	return nil
}

// just create a function define, only function parameter type \ return type \ ellipsis
func NewFunctionWithType(name string, typ *FunctionType) *Function {
	f := &Function{}
	f.initValue()
	f.SetType(typ)
	f.SetName(name)
	f.GetProgram().SetVirtualRegister(f)
	return f
}

func (f *Function) functionType() *FunctionType {
	if f == nil {
		return nil
	}
	f.typeMu.RLock()
	ft := f.Type
	f.typeMu.RUnlock()
	return ft
}

// AddAnnotationFunc initializes the function type only when annotations need
// to be attached. Some frontends leave it unset until the deferred body build.
func (f *Function) AddAnnotationFunc(handlers ...func(Value)) {
	if f == nil || len(handlers) == 0 {
		return
	}
	f.typeMu.Lock()
	if f.Type == nil {
		f.Type = NewFunctionType("", nil, nil, false)
		f.Type.This = f
	}
	f.Type.AddAnnotationFunc(handlers...)
	f.typeMu.Unlock()
}

func (f *Function) IsMethod() bool { return f.functionType().HasReceiver() }

func (f *Function) SetMethod(is bool, objType Type) {
	if f == nil {
		return
	}
	f.typeMu.Lock()
	if f.Type == nil {
		f.Type = NewFunctionType("", nil, nil, false)
		f.Type.This = f
	}
	old := f.Type
	f.typeMu.Unlock()
	// The function's type value can be replaced after this (Go rebuilds it
	// when the signature is parsed). Copy a binding made on the previous
	// type forward, so the declaring receiver is not lost in the replacement.
	if prev := old.boundReceiver(); prev != nil && objType == nil {
		objType = prev
	}
	cur := f.functionType()
	if cur == nil {
		cur = old
	}
	cur.setMethodBinding(is, objType)
}

func (f *Function) SetVerboseName(name string) {
	// only set once
	if name != "" {
		f.verboseName.CompareAndSwap(nil, &name)
	}
}
