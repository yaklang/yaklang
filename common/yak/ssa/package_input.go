package ssa

import (
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
)

type mutablePackageName string

// SetPackageEntry makes this body start at the initialized state of a program.
// Initializers publish their writes to the declaration before ordinary bodies run.
func (b *FunctionBuilder) SetPackageEntry() {
	b.packageEntry = true
}

func (s *SideEffect) IsPackageWrite() bool {
	return s != nil && strings.HasPrefix(s.GetName(), packagePrefix)
}

const packagePrefix = "@ssa.package."

// State belongs to the declaring library even when another package
// forwards its writes. Identically named globals must not alias.
func (b *FunctionBuilder) packageSlot(name string) string {
	return packagePrefix + b.GetProgram().Name + "::" + name
}

// NotePackageWrite registers a candidate before the frontend builds
// function bodies. A write to a selector versions the path independently
// of its siblings. The later SSA lookup still checks lexical shadowing.
func (p *Program) NotePackageWrite(name string, fields ...string) {
	if len(fields) > 0 {
		if len(fields) > int(maxParameterMemberDepth) {
			p.RecordCompileDiagnostic("member_limit", "", "package field path exceeds projection depth")
			return
		}
		for i, field := range fields {
			p.notePackageFieldWrite(name, field)
			if i+1 < len(fields) {
				name += "." + field
			}
		}
		return
	}
	if name != "" && name != "_" {
		p.AnalysisCache.Store(mutablePackageName(name), struct{}{})
	}
}

func (b *FunctionBuilder) mutablePackageVariable(name string) bool {
	if b.Function == nil || b.IsMain() || b.GetProgram() == nil {
		return false
	}
	_, ok := b.GetProgram().AnalysisCache.Load(mutablePackageName(name))
	return ok
}

func (b *FunctionBuilder) readPackageInput(key string, initial Value) Value {
	if b.CurrentBlock == nil || b.CurrentBlock.ScopeTable == nil || utils.IsNil(initial) {
		return initial
	}
	scope := b.CurrentBlock.ScopeTable
	if v := ReadVariableFromScopeAndParent(scope, key); v != nil && !utils.IsNil(v.GetValue()) {
		return v.GetValue()
	}
	if b.packageEntry {
		v := b.CreateVariableHead(key)
		scope.GetHead().AssignVariable(v, initial)
		b.notePackageVariable(key, v)
		return initial
	}
	// Store the input in the head scope so writes on branches participate in
	// the existing phi and return-side-effect construction.
	formal := NewParam(key, false, b)
	formal.FormalParameterIndex = -1
	formal.SetDefault(initial)
	formal.SetType(initial.GetType())
	v := b.CreateVariableHead(key)
	scope.GetHead().AssignVariable(v, formal)
	b.notePackageVariable(key, v)
	if b.PackageInputs == nil {
		b.PackageInputs = make(map[string]int64)
	}
	b.PackageInputs[key] = formal.GetId()
	b.Function.markPersistenceDirty()
	return formal
}

func (b *FunctionBuilder) writePackageInput(name string, value Value) {
	key := b.packageSlot(name)
	initial := b.GetProgram().GlobalVariablesBlueprint.GetStaticMember(name)
	b.readPackageInput(key, initial)
	b.projectPackageRecord(name, initial, value)
	v := b.CreateVariableForce(key)
	if v != nil {
		b.CurrentBlock.ScopeTable.AssignVariable(v, value)
		if !b.packageEntry {
			b.recordPackageWrite(v, value)
		}
	}
}

// Package bindings have no positional argument or lexical parent.
func (p *Parameter) IsPackageInput() bool {
	return p != nil && p.FormalParameterIndex < 0 && !p.IsFreeValue && strings.HasPrefix(p.GetName(), packagePrefix)
}

func (c *Call) bindPackageInputs(method Value) {
	if free, ok := ToFreeValue(method); ok {
		method = free.GetDefault()
	}
	f, ok := ToFunction(method)
	if !ok {
		return
	}
	caller := c.GetFunc()
	if caller == nil {
		return
	}
	b := caller.builder
	if b == nil || f.GetProgram() != b.GetProgram() && !f.IsFinished() {
		return
	}
	if len(f.PackageInputs) == 0 {
		return
	}
	for _, key := range utils.GetSortedMapKeys(f.PackageInputs) {
		id := f.PackageInputs[key]
		value, ok := f.GetValueById(id)
		if !ok {
			continue
		}
		input, ok := ToParameter(value)
		if !ok || !input.IsPackageInput() {
			continue
		}
		if bound := b.readPackageInput(key, input.GetDefault()); !utils.IsNil(bound) {
			c.BindInput(key, bound)
		}
	}
}

func (b *FunctionBuilder) notePackageVariable(key string, v *Variable) {
	if b.packageBindings == nil {
		b.packageBindings = make(map[string]*Variable)
	}
	b.packageBindings[key] = v
}

func (b *FunctionBuilder) recordPackageWrite(v *Variable, value Value) {
	if original := b.packageBindings[v.GetName()]; original != nil {
		v = original
	} else {
		b.notePackageVariable(v.GetName(), v)
	}
	b.AddSideEffect(v, value)
}

type packageRecord string

func (p *Program) notePackageFieldWrite(name, field string) {
	if name == "" || field == "" || name == "_" || field == "_" {
		return
	}
	raw, ok := p.AnalysisCache.Load(packageRecord(name))
	if !ok {
		raw, _ = p.AnalysisCache.LoadOrStore(packageRecord(name), utils.NewSafeMapWithKey[string, struct{}]())
	}
	raw.(*utils.SafeMapWithKey[string, struct{}]).Set(field, struct{}{})
}

func (b *FunctionBuilder) notePackageRecord(name string, value Value) {
	if b.Function == nil || b.IsMain() || b.Initializer || utils.IsNil(value) {
		return
	}
	if _, ok := b.GetProgram().AnalysisCache.Load(packageRecord(name)); !ok {
		return
	}
	if b.packageRecords == nil {
		b.packageRecords = make(map[int64]string)
	}
	b.packageRecords[value.GetId()] = name
}

// Reuse the namespace of the declaring program even for a projected
// record reached through a local alias or a pointer.
func (b *FunctionBuilder) packageFieldName(object, key Value) string {
	if len(b.packageRecords) == 0 || utils.IsNil(object) || utils.IsNil(key) {
		return ""
	}
	name, ok := b.packageRecords[object.GetId()]
	if !ok {
		return ""
	}
	field := GetKeyString(key)
	fields, ok := b.GetProgram().AnalysisCache.Load(packageRecord(name))
	if !ok {
		return ""
	}
	if _, ok := fields.(*utils.SafeMapWithKey[string, struct{}]).Get(field); !ok {
		return ""
	}
	return b.packageSlot(name) + "." + field
}

func (b *FunctionBuilder) IsPackageRecord(value Value) bool {
	return len(b.packageRecords) != 0 && !utils.IsNil(value) && b.packageRecords[value.GetId()] != ""
}

func (b *FunctionBuilder) packageSubrecord(path string, value Value) Value {
	if name, ok := strings.CutPrefix(path, b.packageSlot("")); ok {
		b.notePackageRecord(name, value)
	}
	return value
}

func (b *FunctionBuilder) recordInitial(name string) Value {
	if b.GetProgram().GlobalVariablesBlueprint == nil {
		return nil
	}
	root, tail, has := strings.Cut(name, ".")
	v := b.GetProgram().GlobalVariablesBlueprint.GetStaticMember(root)
	for has && !utils.IsNil(v) {
		var field string
		field, tail, has = strings.Cut(tail, ".")
		v, _ = GetLatestMemberByKeyString(v, field)
		if !utils.IsNil(v) {
			if payload, ok := GetLatestMemberByKeyString(v, "@value"); ok {
				v = payload
			}
		}
	}
	return v
}

func (b *FunctionBuilder) packageFieldInitial(object, key Value) (Value, bool) {
	if initial, ok := GetLatestMemberByKey(object, key); ok {
		return initial, true
	}
	if name := b.packageRecords[object.GetId()]; name != "" && b.GetProgram().GlobalVariablesBlueprint != nil {
		root := b.recordInitial(name)
		return GetLatestMemberByKey(root, key)
	}
	return nil, false
}

// Replacing a record kills the corresponding versions of independently
// tracked fields, even when its previous writer used a selector.
func (b *FunctionBuilder) projectPackageRecord(name string, initial, value Value) {
	raw, ok := b.GetProgram().AnalysisCache.Load(packageRecord(name))
	if !ok {
		return
	}
	if utils.IsNil(initial) {
		initial = b.recordInitial(name)
	}
	fields := raw.(*utils.SafeMapWithKey[string, struct{}]).Keys()
	slices.Sort(fields)
	for _, field := range fields {
		key := b.EmitConstInstPlaceholder(field)
		path := b.packageSlot(name) + "." + field
		if old, ok := GetLatestMemberByKey(initial, key); ok {
			b.readPackageInput(path, old)
		}
		v := b.ReadMemberCallValue(value, key)
		if !utils.IsNil(v) {
			b.AssignVariable(b.CreateVariableForce(path), v)
		}
	}
	b.notePackageRecord(name, value)
}

// A call with a known boolean selects one arm of a guarded store. Only
// resolve a direct formal of the actual callee, with both edges present.
func (c *Call) packageStoreValue(value Value) Value {
	phi, ok := ToPhi(value)
	if !ok || len(phi.Edge) != 2 || phi.SelectBranch <= 0 || phi.GetFunc() == nil || phi.GetFunc().GetId() != c.Method {
		return value
	}
	inst, _ := phi.GetInstructionById(phi.SelectBranch)
	branch, ok := ToIfInstruction(inst)
	if !ok {
		return value
	}
	cond, _ := phi.GetValueById(branch.Cond)
	param, ok := ToParameter(cond)
	if !ok || param.IsFreeValue || param.GetFunc() != phi.GetFunc() {
		return value
	}
	if param.FormalParameterIndex < 0 || param.FormalParameterIndex >= len(c.Args) {
		return value
	}
	actual, _ := c.GetValueById(c.Args[param.FormalParameterIndex])
	truth, known := ConstantBoolean(actual)
	if !known {
		return value
	}
	i := 0
	if !truth {
		i = 1
	}
	if selected, ok := phi.GetValueById(phi.Edge[i]); ok && !utils.IsNil(selected) {
		if p, ok := ToParameter(selected); ok && p.IsPackageInput() && phi.GetFunc().recursiveCall {
			block := branch.True
			if !truth {
				block = branch.False
			}
			if !forwardsOtherArm(phi, block, param.FormalParameterIndex, truth) {
				return value
			}
			if other, ok := phi.GetValueById(phi.Edge[1-i]); ok && !utils.IsNil(other) {
				return other
			}
			return value
		}
		return selected
	}
	return value
}

// A self call can be bound before the package side effects of the
// enclosing method have been finalized. A branch containing just that
// call with a flipped constant guard reaches the other arm exactly once.
func forwardsOtherArm(phi *Phi, block int64, index int, truth bool) bool {
	fn := phi.GetFunc()
	inst, _ := phi.GetInstructionById(block)
	bb, ok := ToBasicBlock(inst)
	if !ok || bb.GetFunc() != fn || len(bb.Phis) != 0 {
		return false
	}
	found := false
	for _, id := range bb.Insts {
		raw, ok := bb.GetInstructionById(id)
		if !ok || utils.IsNil(raw) {
			return false
		}
		if raw.GetOpcode() == SSAOpcodeConstInst || raw.GetOpcode() == SSAOpcodeJump {
			continue
		}
		call, ok := ToCall(raw)
		if !ok || found || call.Method != fn.GetId() || len(call.Args) != len(fn.Params) {
			return false
		}
		for i, arg := range call.Args {
			if i != index {
				if arg != fn.Params[i] {
					return false
				}
				continue
			}
			v, _ := call.GetValueById(arg)
			if next, ok := ConstantBoolean(v); !ok || next == truth {
				return false
			}
		}
		found = true
	}
	return found
}

// Resolve a stored callback parameter through the actual invocation
// in the holder. The callback formal can also have unrelated callers.
func (c *Call) callbackStore(holder, callback *Function, index int, value Value) Value {
	p, ok := ToParameter(value)
	if !ok || p.GetFunc() != callback || p.FormalParameterIndex < 0 || p.IsFreeValue {
		return value
	}
	if index < 0 || index >= len(holder.Params) {
		return value
	}
	id := holder.Params[index]
	param, ok := holder.GetValueById(id)
	if !ok || utils.IsNil(param) {
		return value
	}
	var site *Call
	for _, user := range param.GetUsers() {
		call, ok := ToCall(user)
		if !ok || call.Method != id || call.GetFunc() != holder {
			continue
		}
		if site != nil {
			return value
		}
		site = call
	}
	if site == nil || p.FormalParameterIndex >= len(site.Args) {
		return value
	}
	source, ok := site.GetValueById(site.Args[p.FormalParameterIndex])
	if !ok || utils.IsNil(source) {
		return value
	}
	if arg, ok := ToParameter(source); ok && arg.GetFunc() == holder && !arg.IsFreeValue {
		i := arg.FormalParameterIndex
		if i >= 0 && i < len(c.Args) {
			if actual, ok := c.GetValueById(c.Args[i]); ok && !utils.IsNil(actual) {
				return actual
			}
		}
	}
	if IsConstInst(source) {
		return source
	}
	return value
}
