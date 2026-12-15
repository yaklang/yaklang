package ssa

import (
	"sync/atomic"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type Variable struct {
	*ssautil.Versioned[Value]
	DefRange  *memedit.Range
	useRanges atomic.Pointer[variableUseRanges]
	dbOffsets *variableDatabaseOffsets

	// for object.member variable  access
	member      atomic.Pointer[variableMember]
	verboseName string

	// skipPersistOffsets suppresses offset re-persistence when a variable
	// is restored from DB (GetVariableFromDB → Assign → persistAllOffsets).
	// During restore, all offsets already exist in the DB; re-persisting
	// them only inflates the offsetSaved dedup map and UseRange map
	// (which uses *Range pointers as keys, so each restore adds new entries).
	// This flag is set by GetVariableFromDB and cleared after Assign.
	skipPersistOffsets bool
}

var _ ssautil.VersionedIF[Value] = (*Variable)(nil)

func NewVariable(globalIndex int, name string, local bool, scope ssautil.ScopedVersionedTableIF[Value]) ssautil.VersionedIF[Value] {
	ret := &Variable{
		Versioned: ssautil.NewVersioned[Value](globalIndex, name, local, scope).(*ssautil.Versioned[Value]),
		DefRange:  nil,
	}
	return ret
}

func (variable *Variable) Replace(val, to Value) {
	if variable.IsNil() {
		return
	}
	prog := variable.GetProgram()
	if prog != nil {
		prog.ForceSetOffsetValue(to, variable.DefRange)
		variable.ForEachUseRange(func(r *memedit.Range) {
			prog.ForceSetOffsetValue(to, r)
		})
	}

	variable.Versioned.Replace(val, to)
}

func (variable *Variable) Assign(value Value) error {
	if utils.IsNil(value) {
		return utils.Error("assign empty")
	}

	// set offset value for assign variable
	prog := value.GetProgram()
	if prog != nil {
		prog.SetOffsetValue(value, value.GetRange())
	}

	value.AddVariable(variable)
	if variable.IsMemberCall() {
		// setMemberVerboseName(value)
		obj, key := variable.GetMemberCall()
		value.SetVerboseName(getMemberVerboseName(obj, key))
		setMemberCallRelationship(obj, key, value)
		if objTyp, ok := ToObjectType(obj.GetType()); ok {
			// Go struct fields belong to the declaration shared by all instances.
			// A store updates the member value, not the declared field type or layout.
			if owner := obj.GetProgram(); objTyp.Kind != StructTypeKind || owner == nil || owner.Language != ssaconfig.GO {
				objTyp.AddField(key, value.GetType())
			}
		}
	}
	if err := variable.Versioned.Assign(value); err != nil {
		return err
	}
	if variable.IsMemberCall() {
		obj, key := variable.GetMemberCall()
		if obj != nil && key != nil {
			recordMemberStore(obj, key, value)
		}
	}
	variable.persistAllOffsets()
	return nil
}

func (v *Variable) SetMemberCall(obj, key Value) {
	if utils.IsNil(v) {
		return
	}
	if obj == nil {
		v.member.Store(nil)
		return
	}
	v.member.Store(&variableMember{object: obj, key: key})
}

func (b *Variable) IsMemberCall() bool {
	return b.member.Load() != nil
}

func (b *Variable) GetProgram() *Program {
	value := b.GetValue()
	if utils.IsNil(value) {
		return nil
	}
	return value.GetProgram()
}

func (b *Variable) GetMemberCall() (Value, Value) {
	obj, key := b.memberOperands()
	return liveOperand(obj), liveOperand(key)
}

func (v *Variable) SetDefRange(r *memedit.Range) {
	if r == nil {
		log.Error("SetDefRange: range is nil use fallback")
		return
	}
	r = v.internRange(r)
	v.DefRange = r
	v.verboseName = r.GetText()
	v.persistOffset(r)
}

func (v *Variable) AddRange(r *memedit.Range, force bool) {
	if utils.IsNil(r) {
		log.Error("AddRange: range is nil")
		return
	}
	//if force || len(*p.SourceCode) == len(v.GetName()) {
	//	v.UseRange[p] = struct{}{}
	//}
	value := v.GetValue()
	// phi not def range, so not have verboseName
	isPhi := !utils.IsNil(value) && value.GetOpcode() == SSAOpcodePhi

	if force || isPhi || r.GetText() == v.verboseName {
		if v.recordUseRange(r) {
			v.persistOffset(r)
		}
	}
}

func (v *Variable) recordUseRange(r *memedit.Range) bool {
	uses := v.useRanges.Load()
	if uses == nil {
		created := &variableUseRanges{}
		if v.useRanges.CompareAndSwap(nil, created) {
			uses = created
		} else {
			uses = v.useRanges.Load()
		}
	}
	return uses.add(v.internRange(r))
}

func (v *Variable) persistAllOffsets() {
	if v == nil || v.skipPersistOffsets {
		return
	}
	if v.DefRange != nil {
		v.persistOffset(v.DefRange)
	}
	v.ForEachUseRange(func(r *memedit.Range) {
		v.persistOffset(r)
	})
}

func (v *Variable) persistOffset(r *memedit.Range) {
	if v == nil || utils.IsNil(r) || v.skipPersistOffsets {
		return
	}
	prog := v.GetProgram()
	if utils.IsNil(prog) || utils.IsNil(prog.Cache) || utils.IsNil(prog.Cache.indexes) {
		return
	}
	prog.Cache.indexes.SaveVariableOffset(v, r)
}

func (v *Variable) NewError(kind ErrorKind, tag ErrorTag, msg string) {
	if !v.ShouldAddError() {
		return
	}
	value := v.GetValue()
	if utils.IsNil(value) {
		return
	}
	value.GetFunc().NewErrorWithPos(kind, tag, v.DefRange, msg)
	v.ForEachUseRange(func(rangePos *memedit.Range) {
		value.GetFunc().NewErrorWithPos(kind, tag, rangePos, msg)
	})
}

func (v *Variable) ForEachUseRange(fn func(*memedit.Range)) {
	if v == nil || fn == nil {
		return
	}
	if offsets := v.dbOffsets; offsets != nil {
		offsets.mu.Lock()
		if !offsets.hydrated {
			offsets.hydrated = offsets.walkDatabaseOffsets(v.GetName(), func(r *memedit.Range) {
				v.recordUseRange(r)
			})
		}
		offsets.mu.Unlock()
	}
	if uses := v.useRanges.Load(); uses != nil {
		uses.each(fn)
	}
}

func (v *Variable) IsPointer() bool {
	return v.GetKind() == ssautil.PointerVariable
}

func ReadVariableFromScope(scope ScopeIF, name string) *Variable {
	if utils.IsNil(scope) {
		return nil
	}
	if ret := scope.ReadVariable(name, true); ret != nil {
		if variable, ok := ret.(*Variable); ok {
			return variable
		}
	}
	return nil
}

func ReadVariableFromScopeAndParent(scope ScopeIF, name string) *Variable {
	if utils.IsNil(scope) {
		return nil
	}
	if ret := scope.ReadVariable(name); ret != nil {
		if variable, ok := ret.(*Variable); ok {
			return variable
		}
	}
	return nil
}

func GetFristVariableFromScope(scope ScopeIF, name string) *Variable {
	return findVariableFromScope(scope, name, true, false)
}

func GetFristVariableFromScopeAndParent(scope ScopeIF, name string) *Variable {
	return findVariableFromScope(scope, name, false, false)
}

func GetFristLocalVariableFromScope(scope ScopeIF, name string) *Variable {
	return findVariableFromScope(scope, name, true, true)
}

// A store through a pointer is recorded in the current scope even when it
// targets a shadowed outer declaration. Skip such stores on a lexical read,
// keeping any assignments made since the local declaration.
func visibleAfterPointerWrite(scope ScopeIF, name string, local *Variable) *Variable {
	owner := local.GetScope()
	found := ssautil.FindVariableByName[Value](scope, name, false, func(v ssautil.VersionedIF[Value]) bool {
		if !v.GetCross() || v.GetCaptured() == nil || owner == nil {
			return true
		}
		target := v.GetCaptured().GetScope()
		return target == nil || target.IsSameOrSubScope(owner)
	})
	if variable, ok := found.(*Variable); ok {
		return variable
	}
	return local
}

// preferLocalVariable reports whether the first local variable found for a name
// must override the version the scope lookup returned.
//
// Two cases keep the looked-up value even though the local version differs:
//   - a plain reassignment (`ret = f()`) adds a second variable in the SAME
//     scope, so the newest assignment has to win;
//   - a loop condition resolves to the spin phi of the condition scope while
//     the local copy sits in the enclosing header scope, so preferring the copy
//     would freeze the condition at the pre-loop value.
func preferLocalVariable(ret, local *Variable, lang ssaconfig.Language) bool {
	if ret == nil || local == nil {
		return false
	}
	scopeRet, scopeLocal := ret.GetScope(), local.GetScope()
	if utils.IsNil(scopeRet) || utils.IsNil(scopeLocal) {
		return false
	}
	if scopeRet.Compare(scopeLocal) || scopeLocal.Compare(scopeRet) {
		return false
	}
	// A loop-local initializer and the unfinished header phi have different
	// versions of the same binding. Reading the initializer here folds the
	// guard on its first iteration and loses the loop-carried counter.
	if phi, ok := ToPhi(ret.GetValue()); ok {
		return lang != ssaconfig.Yak && len(phi.Edge) != 0
	}
	return true
}

func GetFristLocalVariableFromScopeAndParent(scope ScopeIF, name string) *Variable {
	return findVariableFromScope(scope, name, false, true)
}

func findVariableFromScope(scope ScopeIF, name string, current, local bool) *Variable {
	if utils.IsNil(scope) {
		return nil
	}
	match := isVariableVersion
	if local {
		match = isLocalVariableVersion
	}
	found := ssautil.FindVariableByName[Value](scope, name, current, match)
	ret, _ := found.(*Variable)
	return ret
}

func isVariableVersion(variable ssautil.VersionedIF[Value]) bool {
	_, ok := variable.(*Variable)
	return ok
}

func isLocalVariableVersion(variable ssautil.VersionedIF[Value]) bool {
	return isVariableVersion(variable) && variable.GetLocal()
}

func GetAllVariablesFromScope(scope ScopeIF, name string) []*Variable {
	var rets []*Variable
	if variables := scope.GetAllVariablesByName(name, true); variables != nil {
		for _, variable := range variables {
			if ret, ok := variable.(*Variable); ok {
				rets = append(rets, ret)
			}
		}
	}
	return rets
}

func GetAllVariablesFromScopeAndParent(scope ScopeIF, name string) []*Variable {
	var rets []*Variable
	if variables := scope.GetAllVariablesByName(name); variables != nil {
		for _, variable := range variables {
			if ret, ok := variable.(*Variable); ok {
				rets = append(rets, ret)
			}
		}
	}
	return rets
}

func (v *Variable) ShouldAddError() bool {
	if utils.IsNil(v) {
		return false
	}
	value := v.GetValue()
	if utils.IsNil(value) {
		return false
	}

	if v.verboseName == "_" {
		return false
	}

	// if is anonymous struct from make
	obj, _ := v.memberOperands()
	if make, ok := ToMake(obj); ok && make.Anonymous {
		return false
	}

	return true
}

// A member binding outlives its expression in package and closure scopes.
// A settled binding can retain the storage IDs instead of pinning the
// backing object, its key and their instruction graphs until program close.
// Readers observe one pair throughout a spill, including during marshaling.
type variableMember struct {
	object, key Value
	stored      *storedVariableMember
}
type storedVariableMember struct {
	store *instructionStore
	ids   ownerPairRecord
}

func (v *Variable) memberOperands() (Value, Value) {
	if v == nil {
		return nil, nil
	}
	m := v.member.Load()
	if m == nil {
		return nil, nil
	}
	if m.stored == nil {
		return m.object, m.key
	}
	load := func(id int64) Value {
		inst := m.stored.store.reloadPersistedInstruction(id)
		if utils.IsNil(inst) {
			return nil
		}
		val, _ := ToValue(inst)
		return val
	}
	return load(m.stored.ids.object), load(m.stored.ids.key)
}

func (v *Variable) detachMemberOperands(s *instructionStore) {
	m := v.member.Load()
	if m == nil || m.stored != nil || m.object == nil || m.key == nil || s == nil {
		return
	}
	// Only ordinary indexed storage. Formal members, deferred keys and
	// placeholders still participate in later binding and replacement.
	if m.object.GetOpcode() != SSAOpcodeMake || m.key.GetOpcode() != SSAOpcodeConstInst {
		return
	}
	object, key := m.object.GetId(), m.key.GetId()
	if !s.isPersisted(object) || !s.isPersisted(key) || s.isRemoved(object) || s.isRemoved(key) {
		return
	}
	for _, value := range []Value{m.object, m.key} {
		p := value.GetProgram()
		if p == nil || p.Cache == nil || p.Cache.instructions != s || value.getAnValue().removed.Load() {
			return
		}
	}
	v.member.CompareAndSwap(m, &variableMember{stored: &storedVariableMember{store: s, ids: ownerPairRecord{object: object, key: key}}})
}
