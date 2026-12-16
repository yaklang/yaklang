package ssa

import (
	"sort"
	"strings"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/utils"
)

type SideEffectKind string

const (
	NormalSideEffect  SideEffectKind = "NormalSideEffect"
	PointerSideEffect SideEffectKind = "PointerSideEffect"
)

func SwitchSideEffectKind(kind string) SideEffectKind {
	switch kind {
	case string(NormalSideEffect):
		return NormalSideEffect
	case string(PointerSideEffect):
		return PointerSideEffect
	}
	return NormalSideEffect
}

func (s *FunctionType) SetFreeValue(fv map[*Variable]*Parameter) {
	s.FreeValue = lo.Values(fv)
	// The caller may materialize another capture when it binds a parameter.
	// Process them in declaration order, including same-name versions.
	sort.Slice(s.FreeValue, func(i, j int) bool { return s.FreeValue[i].GetId() < s.FreeValue[j].GetId() })
}

// FunctionSideEffect is a side-effect in a closure
type FunctionSideEffect struct {
	Name        string
	VerboseName string
	Modify      int64
	// only call-side Scope > this Scope-level, this side-effect can be create
	// Scope *Scope
	Variable *Variable

	// Block scopes may be released or rebuilt before the caller is built.
	lexicalScopes []string
	forceCreate   bool
	storeOrder    int
	Kind          SideEffectKind
	// MayWrite is true when some reachable normal exit of the callee does not
	// overwrite this location (or when a write comes from a conditional/opaque
	// callback or dynamic key). Callers must preserve the pre-call value.
	MayWrite     bool `json:",omitempty"`
	writtenBlock *BasicBlock

	*parameterMemberInner
}

// sideEffectLocKey uniquely identifies one storage location written by a
// function so distinct fields on the same captured object (e.g. obj.n and
// obj.tag sharing Variable=obj) never overwrite each other in exit maps.
type sideEffectLocKey struct {
	varPtr     *Variable
	name       string
	kind       SideEffectKind
	memberKind ParameterMemberCallKind
	objIdx     int
	objName    string
}

func makeSideEffectLocKey(variable *Variable, se *FunctionSideEffect) sideEffectLocKey {
	k := sideEffectLocKey{
		varPtr: variable,
	}
	if se == nil {
		return k
	}
	k.name = se.Name
	k.kind = se.Kind
	if se.parameterMemberInner != nil {
		k.memberKind = se.MemberCallKind
		k.objIdx = se.MemberCallObjectIndex
		k.objName = se.MemberCallObjectName
	}
	return k
}

// FunctionSideEffectSite is the scope-free form of one recorded side effect.
// It carries the same fields the AOT compiler needs to find the capture cell
// and the value to store, but holds no *Variable, so it can outlive the maps
// that Finish releases.
type FunctionSideEffectSite struct {
	Name         string
	VerboseName  string
	Modify       int64
	Kind         SideEffectKind
	VariableName string
}

func (f *Function) AddForceSideEffect(variable *Variable, value Value, index int, kind SideEffectKind) {
	defer f.markPersistenceDirty()
	var writtenBlk *BasicBlock
	if f.builder != nil {
		writtenBlk = f.builder.CurrentBlock
	}
	if variable.IsMemberCall() {
		obj, memberKey := variable.memberOperands()
		if para, ok := ToParameter(obj); ok {
			f.SideEffects = append(f.SideEffects, &FunctionSideEffect{
				Name:                 variable.GetName(),
				VerboseName:          getMemberVerboseName(obj, memberKey),
				Modify:               value.GetId(),
				Variable:             variable,
				forceCreate:          false,
				Kind:                 kind,
				writtenBlock:         writtenBlk,
				parameterMemberInner: newParameterMember(para, memberKey),
			})
		} else if param, ok := ToParameterMember(obj); ok {
			f.SideEffects = append(f.SideEffects, &FunctionSideEffect{
				Name:                 variable.GetName(),
				VerboseName:          getMemberVerboseName(obj, memberKey),
				Modify:               value.GetId(),
				Variable:             variable,
				forceCreate:          false,
				Kind:                 kind,
				writtenBlock:         writtenBlk,
				parameterMemberInner: newMoreParameterMember(param, memberKey),
			})
		}
	} else {
		f.SideEffects = append(f.SideEffects, &FunctionSideEffect{
			Name:         variable.GetName(),
			VerboseName:  variable.GetName(),
			Modify:       value.GetId(),
			Variable:     variable,
			forceCreate:  true,
			Kind:         kind,
			writtenBlock: writtenBlk,
			parameterMemberInner: &parameterMemberInner{
				MemberCallKind:        ParameterCall,
				MemberCallObjectIndex: index,
			},
		})
	}
}

func (f *Function) AddSideEffect(variable *Variable, v Value) {
	defer f.markPersistenceDirty()
	var bind *Variable = variable
	var writtenBlk *BasicBlock

	// f.builder is nil for functions rebuilt from DB (compile-unit spill +
	// lazy reload) or extern functions; the parent-scope walk is compiler-only
	// bookkeeping, so just keep the original variable as bind.
	if f.builder != nil {
		writtenBlk = f.builder.CurrentBlock
		// FunctionBuilder.parentBuilder stays valid after the parent's
		// Function.builder is cleared by a release; follow that link.
		for p := f.builder.parentBuilder; p != nil; p = p.parentBuilder {
			parentScope := p.CurrentBlock.ScopeTable
			if find := ReadVariableFromScopeAndParent(parentScope, variable.GetName()); find != nil {
				bind = find
				break
			}
		}
	}

	f.SideEffects = append(f.SideEffects, &FunctionSideEffect{
		Name:         variable.GetName(),
		VerboseName:  variable.GetName(),
		Modify:       v.GetId(),
		Variable:     bind,
		Kind:         NormalSideEffect,
		writtenBlock: writtenBlk,
		parameterMemberInner: &parameterMemberInner{
			MemberCallKind: NoMemberCall,
		},
	})
	if f.Type != nil {
		f.Type.resetStringCache()
	}
}

func (f *FunctionBuilder) CheckMemberSideEffect(variable *Variable, v Value) {
	defer f.Function.markPersistenceDirty()
	obj, memberKey := variable.memberOperands()
	var bind *Variable = variable

	if f.builder == nil {
		return
	}
	writtenBlk := f.CurrentBlock
	// FunctionBuilder.parentBuilder stays valid after this function's
	// Function.builder is cleared by a release; follow that link.
	for p := f.parentBuilder; p != nil; p = p.parentBuilder {
		parentScope := p.CurrentBlock.ScopeTable
		if find := ReadVariableFromScopeAndParent(parentScope, variable.GetName()); find != nil {
			bind = find
			break
		} else if obj != nil {
			if find := ReadVariableFromScopeAndParent(parentScope, obj.GetName()); find != nil {
				bind = find
				break
			}
		}
	}

	if variable.IsMemberCall() {
		// if name is member call, it's modify parameter field
		if para, ok := ToParameter(obj); ok {
			sideEffect := &FunctionSideEffect{
				Name:                 variable.GetName(),
				VerboseName:          getMemberVerboseName(obj, memberKey),
				Modify:               v.GetId(),
				Variable:             bind,
				forceCreate:          false,
				Kind:                 NormalSideEffect,
				writtenBlock:         writtenBlk,
				parameterMemberInner: newParameterMember(para, memberKey),
			}
			// A store through a reference updates the caller's pointee.
			// Keep the reference itself usable by later reads and forwards.
			if key, ok := ToConstInst(memberKey); ok && key.ConstType == ConstTypePlaceholder && key.GetRawValue() == "@value" &&
				!para.IsFreeValue && para.GetType() != nil && para.GetType().GetTypeKind() == PointerKind {
				modified, _ := normalizeReturnedMemberEffect(v)
				sideEffect.Modify = modified.GetId()
				sideEffect.Kind = PointerSideEffect
				sideEffect.forceCreate = true
				sideEffect.parameterMemberInner = &parameterMemberInner{MemberCallKind: ParameterCall, MemberCallObjectIndex: para.FormalParameterIndex}
			}
			f.SideEffects = append(f.SideEffects, sideEffect)

			if f.MarkedThisObject != nil &&
				para.GetDefault() != nil &&
				f.MarkedThisObject.GetId() == para.GetDefault().GetId() {
				f.SetMethod(true, para.GetType())
			}
			return
		}

		if paramMember, ok := ToParameterMember(obj); ok {
			f.SideEffects = append(f.SideEffects, &FunctionSideEffect{
				Name:                 variable.GetName(),
				VerboseName:          getMemberVerboseName(obj, memberKey),
				Modify:               v.GetId(),
				Variable:             bind,
				forceCreate:          false,
				Kind:                 NormalSideEffect,
				writtenBlock:         writtenBlk,
				parameterMemberInner: newMoreParameterMember(paramMember, memberKey),
			})
		}
	}
}

func (s *FunctionType) SetSideEffect(se []*FunctionSideEffect) {
	s.SideEffects = se
	s.resetStringCache()
}

// getActualKeyFromCall 获取调用时的实际 key 值
// 如果 key 是一个 Parameter，则从调用参数中获取实际值
func getActualKeyFromCall(c *Call, key Value) Value {
	if param, ok := ToParameter(key); ok && !param.IsFreeValue {
		// 从 c.Args 中获取实际的参数值
		if param.FormalParameterIndex >= 0 && param.FormalParameterIndex < len(c.Args) {
			if argVal, ok := c.GetValueById(c.Args[param.FormalParameterIndex]); ok && argVal != nil {
				return argVal
			}
		}
	}
	return key
}

// computeActualVerboseName 计算调用时的实际 VerboseName
// 如果 VerboseName 中包含参数名，则替换为实际的参数值
func computeActualVerboseName(c *Call, se *FunctionSideEffect) string {
	// 如果没有 MemberCallKey，直接返回原始 VerboseName
	if se.MemberCallKey <= 0 {
		return se.VerboseName
	}

	key, ok := c.GetValueById(se.MemberCallKey)
	if !ok || key == nil {
		return se.VerboseName
	}

	// 获取实际的 key 值
	actualKey := getActualKeyFromCall(c, key)
	if actualKey == key {
		// key 没有变化，返回原始 VerboseName
		return se.VerboseName
	}

	// 构造新的 VerboseName
	// 原始 VerboseName 格式: "objectName.keyName"
	// 新的 VerboseName 格式: "objectName.actualKeyValue"
	actualKeyStr := GetKeyString(actualKey)
	if actualKeyStr == "" {
		return se.VerboseName
	}

	// 找到最后一个 "." 并替换后面的部分
	if idx := strings.LastIndex(se.VerboseName, "."); idx != -1 {
		return se.VerboseName[:idx+1] + actualKeyStr
	}

	return se.VerboseName
}

func isCallerVisibleMemberSideEffectKind(kind ParameterMemberCallKind) bool {
	switch kind {
	case ParameterMemberCall, MoreParameterMember, CallMemberCall:
		return true
	default:
		return false
	}
}

func shouldBindSideEffectInCurrentScope(se *FunctionSideEffect, lexicalVar, bindVariable *Variable) bool {
	if isCallerVisibleMemberSideEffectKind(se.MemberCallKind) {
		return true
	}
	if lexicalVar == nil || bindVariable == nil {
		return true
	}
	return lexicalVar.GetCaptured() == bindVariable.GetCaptured()
}

// Only lexical writes need to check shadowing. Argument and result
// fields are resolved at the call site.
func (se *FunctionSideEffect) canApplyLexicalEffect(current ScopeIF, modify Value) bool {
	local := GetFristLocalVariableFromScopeAndParent(current, se.Name)
	if se.Modify == modify.GetId() && len(se.lexicalScopes) != 0 {
		if local == nil || local.GetScope() == nil {
			return true
		}
		name := local.GetScope().GetScopeName()
		for _, scope := range se.lexicalScopes {
			if scope == name {
				return false
			}
		}
		return true
	}
	block := modify.GetBlock()
	return block != nil && block.ScopeTable != nil && (local == nil || !block.ScopeTable.IsSameOrSubScope(local.GetScope()))
}

// lookupExistingMemberValue reads the current value of obj[key] in the
// caller's scope or object member table without synthesizing a new Undefined
// node when the field does not yet exist.
func lookupExistingMemberValue(builder *FunctionBuilder, obj, key Value) Value {
	if builder == nil || utils.IsNil(obj) || utils.IsNil(key) {
		return nil
	}
	if name, ok := CombineMemberCallVariableName(obj, key); ok && name != "" {
		if cur := builder.PeekValueInThisFunction(name); !utils.IsNil(cur) {
			return cur
		}
	}
	if latest, ok := GetLatestMemberByKey(obj, key); ok && !utils.IsNil(latest) {
		return latest
	}
	return nil
}

// propagateDynamicKeyWeakUpdates preserves prior values and merges a dynamic
// member write `obj[dynKey] = writeVal` into every existing known constant
// member of `obj` (weak update).
func propagateDynamicKeyWeakUpdates(builder *FunctionBuilder, obj, actualKey, writeVal Value) {
	if builder == nil || utils.IsNil(obj) || utils.IsNil(actualKey) || utils.IsNil(writeVal) {
		return
	}
	if _, isConst := unwrapConstKey(actualKey); isConst {
		return
	}
	pairs := GetLastWinsMemberPairs(obj)
	for _, pair := range pairs {
		if utils.IsNil(pair.Key) {
			continue
		}
		ck, isConst := unwrapConstKey(pair.Key)
		if !isConst || ck == nil {
			continue
		}
		ks := GetKeyString(ck)
		if ks == "" || strings.HasPrefix(ks, "@") {
			continue
		}
		prior := lookupExistingMemberValue(builder, obj, ck)
		if utils.IsNil(prior) {
			prior = pair.Member
		}
		if utils.IsNil(prior) {
			continue
		}
		memberVar := builder.CreateMemberCallVariable(obj, ck)
		if memberVar == nil {
			continue
		}
		merged := builder.EmitPhi(memberVar.GetName(), Values{prior, writeVal})
		if merged != nil {
			builder.AssignVariable(memberVar, merged)
		}
	}
}

func handleSideEffect(c *Call, funcTyp *FunctionType, buildPointer bool) {
	defer c.markPersistenceDirty()
	currentScope := c.GetBlock().ScopeTable
	function := c.GetFunc()
	builder := function.builder

	// Functions rebuilt from DB have no builder; side effects for them were
	// already handled at compile time and cannot be re-emitted here.
	if builder == nil {
		return
	}

	for _, template := range funcTyp.SideEffects {
		if template == nil {
			continue
		}
		// Applying an effect binds its name and variable to this call.
		// Never overwrite the shared function signature.
		local := *template
		se := &local

		if se.Kind == NormalSideEffect && buildPointer {
			continue
		}

		modify, ok := c.GetValueById(se.Modify)
		if (!ok || utils.IsNil(modify)) && funcTyp.This != nil && se.Modify > 0 {
			modify, ok = funcTyp.This.GetValueById(se.Modify)
		}
		if !ok || utils.IsNil(modify) {
			// Do NOT substitute se.GetActualParam(c) (which is the target object,
			// not the written value) and do NOT silently drop an invalid Modify ID.
			if se.Modify > 0 {
				log.Warnf("[ssa.handleSideEffect] unresolved Modify ID %d for side effect %s; emitting conservative unknown write", se.Modify, se.Name)
				modify = builder.EmitUndefined(se.Name)
				se.MayWrite = true
			} else {
				continue
			}
		}
		// Resolve one formal in this activation. Its actual may itself
		// be a caller parameter or a member of a caller parameter.
		pointee := se.isPointee()
		if capture, ok := ToFreeValue(modify); ok && pointee {
			if id := c.Binding[capture.GetName()]; id > 0 {
				if actual, found := c.GetValueById(id); found && !utils.IsNil(actual) {
					modify = actual
				}
			}
		} else if p, ok := ToParameter(modify); ok && !p.IsFreeValue {
			if p.FormalParameterIndex >= 0 && p.FormalParameterIndex < len(c.Args) {
				id := c.Args[p.FormalParameterIndex]
				if id > 0 && se.Kind == PointerSideEffect {
					if v, ok := c.GetValueById(id); ok && !utils.IsNil(v) {
						modify = v
					} else {
						log.Warnf("[ssa.handleSideEffect] skip pointer side effect %s: actual argument missing", se.Name)
						continue
					}
				}
			}
		} else if pm, ok := ToParameterMember(modify); ok && se.Kind == PointerSideEffect {
			if v, ok := pm.GetActualCallParam(c); ok && !utils.IsNil(v) {
				modify = v
			}
		}

		var variable *Variable
		var targetID int
		var targetObj, actualKey Value
		var priorVal Value
		if _, ok := ToFunction(modify); ok {
			continue
		}

		access := se.MemberCallKind
		if pointee {
			// Both captured and explicit pointer arguments designate a storage
			// location. The binding is resolved for this invocation.
			access = ParameterCall
		}
		switch access {
		case NoMemberCall:
			if !se.canApplyLexicalEffect(currentScope, modify) {
				continue
			}
			if currentScope != nil {
				priorVal = currentScope.ReadValue(se.Name)
			}
			variable = builder.CreateVariableForce(se.Name)
		case ParameterCall:
			v, exists := se.GetActualParam(c)
			if !exists || utils.IsNil(v) {
				log.Warnf("[ssa.handleSideEffect] skip parameter side effect %s: actual param missing", se.Name)
				continue
			}
			if utils.IsNil(modify) {
				modify = v
			}
			if pointee {
				v = builder.pointerStorage(v)
				if variable = builder.CreateParameterPointee(v); variable != nil {
					se.Name = variable.GetName()
					break
				}
			}
			if v.GetType() != nil && v.GetType().GetTypeKind() == PointerKind {
				if p, ok := ToParameter(v); ok && !p.IsFreeValue && se.Kind == PointerSideEffect {
					variable = builder.CreateMemberCallVariable(p, builder.EmitConstInstPlaceholder("@value"))
					if variable == nil {
						continue
					}
					se.Name = variable.GetName()
					break
				}
				se.Name, targetID = builder.originPointerTarget(v)
				if !pointee && se.Kind == PointerSideEffect &&
					!utils.IsNil(modify) && modify.GetType() != nil && modify.GetType().GetTypeKind() != PointerKind {
					if deref := builder.GetOriginValue(v); !utils.IsNil(deref) && deref.GetType() != nil && deref.GetType().GetTypeKind() == PointerKind {
						se.Name, targetID = builder.originPointerTarget(deref)
					}
				}
			} else {
				if v.GetName() != "" {
					se.Name = v.GetName()
				} else {
					if lva := v.GetLastVariable(); lva != nil {
						se.Name = lva.GetName()
					}
				}
			}
			if currentScope != nil {
				priorVal = currentScope.ReadValue(se.Name)
				if v := currentScope.ReadVariable(se.Name); v != nil {
					se.Variable = v.(*Variable)
				}
			}
			if targetID > 0 && se.Kind == PointerSideEffect {
				variable = builder.CreateVariableGlobalIndex(se.Name, targetID)
			} else {
				variable = builder.CreateVariableForce(se.Name)
			}
		case ParameterMemberCall, MoreParameterMember:
			obj, ok := se.GetActualParam(c)
			if !ok {
				log.Warnf("[ssa.handleSideEffect] skip parameter member %s: object missing", se.Name)
				continue
			}
			if utils.IsNil(modify) {
				modify = obj
			}
			if obj.GetType() != nil && obj.GetType().GetTypeKind() == PointerKind {
				obj = builder.GetOriginValue(obj)
			}
			if key, ok := c.GetValueById(se.MemberCallKey); ok && key != nil {
				// 使用实际的 key 值（如果 key 是 Parameter，则从调用参数中获取实际值）
				actualKey = getActualKeyFromCall(c, key)
				targetObj = obj
				priorVal = lookupExistingMemberValue(builder, obj, actualKey)
				variable = builder.CreateMemberCallVariable(obj, actualKey)
			} else {
				log.Warnf("[ssa.handleSideEffect] skip parameter member %s: member key missing", se.Name)
				continue
			}
		case CallMemberCall:
			obj, ok := se.GetActualParam(c)
			if !ok {
				log.Warnf("[ssa.handleSideEffect] skip call member %s: object missing", se.Name)
				continue
			}
			if utils.IsNil(modify) {
				modify = obj
			}
			if obj.GetType() != nil && obj.GetType().GetTypeKind() == PointerKind {
				obj = builder.GetOriginValue(obj)
			}
			if key, ok := c.GetValueById(se.MemberCallKey); ok && key != nil {
				// 使用实际的 key 值（如果 key 是 Parameter，则从调用参数中获取实际值）
				actualKey = getActualKeyFromCall(c, key)
				targetObj = obj
				priorVal = lookupExistingMemberValue(builder, obj, actualKey)
				variable = builder.CreateMemberCallVariable(obj, actualKey)
			} else {
				log.Warnf("[ssa.handleSideEffect] skip call member %s: member key missing", se.Name)
				continue
			}
		default:
			obj, ok := se.GetActualParam(c)
			if !ok {
				log.Warnf("[ssa.handleSideEffect] skip default member %s: object missing", se.Name)
				continue
			}
			if utils.IsNil(modify) {
				modify = obj
			}
			if obj.GetType() != nil && obj.GetType().GetTypeKind() == PointerKind {
				obj = builder.GetOriginValue(obj)
			}
			if key, ok := c.GetValueById(se.MemberCallKey); ok && key != nil {
				// 使用实际的 key 值（如果 key 是 Parameter，则从调用参数中获取实际值）
				actualKey = getActualKeyFromCall(c, key)
				targetObj = obj
				priorVal = lookupExistingMemberValue(builder, obj, actualKey)
				variable = builder.CreateMemberCallVariable(obj, actualKey)
			} else {
				log.Warnf("[ssa.handleSideEffect] skip default member %s: member key missing", se.Name)
				continue
			}
		}

		if variable == nil {
			log.Warnf("[ssa.handleSideEffect] skip side effect %s: variable creation failed", se.Name)
			continue
		}

		if se.Kind == PointerSideEffect && se.MemberCallKind == CallMemberCall {
			targetObjCheck, _ := variable.GetMemberCall()
			reusable := !utils.IsNil(modify) && !se.MayWrite
			if reusable {
				if owner, ok := GetLatestObjectKeyPair(modify); ok && !utils.IsNil(owner.Object) &&
					(utils.IsNil(targetObjCheck) || owner.Object.GetId() != targetObjCheck.GetId()) {
					if _, isParam := ToParameter(modify); !isParam {
						reusable = false
					}
				}
			}
			if reusable {
				builder.AssignVariable(variable, modify)
				continue
			}
		}
		if sideEffect := builder.EmitSideEffect(se.Name, c, modify); sideEffect != nil {
			sideEffect = builder.SwitchFreevalueInSideEffect(se.Name, sideEffect)
			indirect := targetID > 0 && se.Kind == PointerSideEffect && variable.GetCaptured() != nil && variable.GetCaptured().GetGlobalIndex() == targetID
			if v := ReadVariableFromScopeAndParent(currentScope, se.Name); v != nil && !indirect && !variable.IsMemberCall() {
				variable.SetCaptured(v)
			}

			var assigned Value = sideEffect
			if se.MayWrite && !utils.IsNil(priorVal) {
				if merged := builder.EmitPhi(variable.GetName(), Values{priorVal, sideEffect}); merged != nil {
					assigned = merged
				}
			}
			builder.AssignVariable(variable, assigned)
			if indirect {
				variable.SetCross(true)
			}
			actualVerboseName := computeActualVerboseName(c, se)
			if strings.Contains(actualVerboseName, "this") {
				sideEffect.SetVerboseName(actualVerboseName)
			}
			if !utils.IsNil(targetObj) && !utils.IsNil(actualKey) {
				propagateDynamicKeyWeakUpdates(builder, targetObj, actualKey, sideEffect)
			}
			sideEffectId := sideEffect.GetId()
			if sideEffectId == -1 {
				log.Warnf("[ssa.handleSideEffect] skip side effect %s: side effect id is 0", se.Name)
				continue
			}
		}
	}
}

func handleSideEffectBind(c *Call, funcTyp *FunctionType) {
	defer c.markPersistenceDirty()
	currentScope := c.GetBlock().ScopeTable
	function := c.GetFunc()
	builder := function.builder

	// Functions rebuilt from DB have no builder; binding side effects for them
	// were already handled at compile time and cannot be re-emitted here.
	if builder == nil {
		return
	}

	for _, template := range funcTyp.SideEffects {
		if template == nil || template.Kind == PointerSideEffect {
			continue
		}
		local := *template
		se := &local

		modify, ok := c.GetValueById(se.Modify)
		if (!ok || utils.IsNil(modify)) && funcTyp.This != nil && se.Modify > 0 {
			modify, ok = funcTyp.This.GetValueById(se.Modify)
		}
		if !ok || utils.IsNil(modify) {
			continue
		}
		if strings.HasPrefix(se.Name, packagePrefix) {
			modify = c.packageStoreValue(modify)
			if p, ok := ToParameter(modify); ok && p.IsPackageInput() && p.GetName() == se.Name {
				continue
			}
		}
		var variable *Variable
		var targetObj, actualKey Value
		var priorVal Value
		bindVariable := se.Variable

		// is object
		switch se.MemberCallKind {
		case NoMemberCall:
			if !strings.HasPrefix(se.Name, packagePrefix) && !se.canApplyLexicalEffect(currentScope, modify) {
				continue
			}
			if currentScope != nil {
				priorVal = currentScope.ReadValue(se.Name)
			}
			variable = builder.CreateVariableForce(se.Name)
		case ParameterCall:
			v, exists := se.GetActualParam(c)
			if !exists || utils.IsNil(v) {
				log.Debugf("[ssa.handleSideEffectBind] skip parameter side effect %s: actual param missing", se.Name)
				continue
			}
			if utils.IsNil(modify) {
				modify = v
			}
			if v.GetType() != nil && v.GetType().GetTypeKind() == PointerKind {
				se.Name = builder.GetOriginPointerName(v)
			} else {
				if v.GetName() != "" {
					se.Name = v.GetName()
				} else {
					if lva := v.GetLastVariable(); lva != nil {
						se.Name = lva.GetName()
					}
				}
			}
			if currentScope != nil {
				priorVal = currentScope.ReadValue(se.Name)
				if v := currentScope.ReadVariable(se.Name); v != nil {
					se.Variable = v.(*Variable)
				}
			}
			variable = builder.CreateVariableForce(se.Name)
		case ParameterMemberCall, MoreParameterMember:
			obj, ok := se.GetActualParam(c)
			if !ok {
				log.Debugf("[ssa.handleSideEffectBind] skip parameter member %s: object missing", se.Name)
				continue
			}
			if utils.IsNil(modify) {
				modify = obj
			}
			if obj.GetType() != nil && obj.GetType().GetTypeKind() == PointerKind {
				obj = builder.GetOriginValue(obj)
			}
			if key, ok := c.GetValueById(se.MemberCallKey); ok && key != nil {
				actualKey = getActualKeyFromCall(c, key)
				targetObj = obj
				priorVal = lookupExistingMemberValue(builder, obj, actualKey)
				variable = builder.CreateMemberCallVariable(obj, actualKey)
			} else {
				log.Debugf("[ssa.handleSideEffectBind] skip parameter member %s: key missing", se.Name)
				continue
			}
		case CallMemberCall:
			obj, ok := se.GetActualParam(c)
			if !ok {
				log.Debugf("[ssa.handleSideEffectBind] skip call member %s: object missing", se.Name)
				continue
			}
			if utils.IsNil(modify) {
				modify = obj
			}
			if obj.GetType() != nil && obj.GetType().GetTypeKind() == PointerKind {
				obj = builder.GetOriginValue(obj)
			}
			if key, ok := c.GetValueById(se.MemberCallKey); ok && key != nil {
				actualKey = getActualKeyFromCall(c, key)
				targetObj = obj
				priorVal = lookupExistingMemberValue(builder, obj, actualKey)
				variable = builder.CreateMemberCallVariable(obj, actualKey)
			} else {
				log.Debugf("[ssa.handleSideEffectBind] skip call member %s: key missing", se.Name)
				continue
			}
			if p, ok := ToParameter(modify); ok {
				if p.FormalParameterIndex >= 0 && len(c.Args) > p.FormalParameterIndex {
					if arg, ok := c.GetValueById(c.Args[p.FormalParameterIndex]); ok && arg != nil {
						Point(modify, arg)
					}
				}
			}
		default:
			obj, ok := se.GetActualParam(c)
			if !ok {
				log.Debugf("[ssa.handleSideEffectBind] skip default member %s: object missing", se.Name)
				continue
			}
			if utils.IsNil(modify) {
				modify = obj
			}
			if obj.GetType() != nil && obj.GetType().GetTypeKind() == PointerKind {
				obj = builder.GetOriginValue(obj)
			}
			if key, ok := c.GetValueById(se.MemberCallKey); ok && key != nil {
				actualKey = getActualKeyFromCall(c, key)
				targetObj = obj
				priorVal = lookupExistingMemberValue(builder, obj, actualKey)
				variable = builder.CreateMemberCallVariable(obj, actualKey)
			} else {
				log.Debugf("[ssa.handleSideEffectBind] skip default member %s: key missing", se.Name)
				continue
			}
		}

		if sideEffect := builder.EmitSideEffect(se.Name, c, modify); sideEffect != nil {
			if builder.SupportClosure {
				if parentValue, ok := builder.getParentFunctionVariable(se.Name); ok && se.Variable != nil {
					noteCapturedByClosure(parentValue, se.Name)
					para := builder.BuildFreeValueByVariable(se.Variable)
					para.SetDefault(parentValue)
					para.SetType(parentValue.GetType())
					parentValue.AddOccultation(para)
				}
			}

			actualVerboseName := computeActualVerboseName(c, se)

			assignSideEffectInCurrentScope := func() {
				sideEffect = builder.SwitchFreevalueInSideEffect(se.Name, sideEffect)
				// A parameter or captured member writes a field cell `#obj.field`,
				// never the root object variable `obj`. Capturing `se.Variable`
				// when its name differs would corrupt join/scope binding.
				if se.Variable != nil && !strings.HasPrefix(se.Name, packagePrefix) &&
					!isCallerVisibleMemberSideEffectKind(se.MemberCallKind) &&
					!(variable.IsMemberCall() && se.Variable.GetName() != variable.GetName()) {
					variable.SetCaptured(se.Variable)
				}
				var assigned Value = sideEffect
				if sideEffect.IsPackageWrite() {
					if record := c.publishedRecord(builder, modify); !utils.IsNil(record) {
						assigned = record
					}
				} else if se.MayWrite && !utils.IsNil(priorVal) {
					if merged := builder.EmitPhi(variable.GetName(), Values{priorVal, sideEffect}); merged != nil {
						assigned = merged
					}
				}
				builder.AssignVariable(variable, assigned)
				sideEffect.SetVerboseName(actualVerboseName)
				if c.SideEffectValue == nil {
					c.SideEffectValue = make(map[string]int64)
				}
				c.SideEffectValue[actualVerboseName] = sideEffect.GetId()
				if !utils.IsNil(targetObj) && !utils.IsNil(actualKey) {
					propagateDynamicKeyWeakUpdates(builder, targetObj, actualKey, sideEffect)
				}
			}

			captureSideEffectForOuterScope := func() {
				var capturedVal Value = sideEffect
				if se.MayWrite && se.Variable != nil {
					if prev := se.Variable.GetValue(); !utils.IsNil(prev) && prev.GetFunc() == function {
						if merged := builder.EmitPhi(se.Name, Values{prev, sideEffect}); merged != nil {
							capturedVal = merged
						}
					}
				}
				err := variable.Assign(capturedVal)
				if err != nil {
					log.Warnf("BUG: variable.Assign error: %v", err)
					return
				}
				if strings.Contains(actualVerboseName, "this") {
					sideEffect.SetVerboseName(actualVerboseName)
				}
				currentScope.SetCapturedSideEffect(actualVerboseName, variable, se.Variable)

				forwarded := *se
				forwarded.writtenBlock = c.GetBlock()
				function.SideEffects = append(function.SideEffects, &forwarded)
				function.markPersistenceDirty()
			}

			applySideEffectByScope := func(find *Variable) {
				if shouldBindSideEffectInCurrentScope(se, find, bindVariable) {
					assignSideEffectInCurrentScope()
				} else {
					captureSideEffectForOuterScope()
				}
			}

			var GetScope func(ScopeIF, string, *FunctionBuilder) *Variable
			GetScope = func(scope ScopeIF, name string, builder *FunctionBuilder) *Variable {
				var ret *Variable
				if vairable := GetFristLocalVariableFromScopeAndParent(scope, name); vairable != nil {
					ret = vairable
				} else if vairable := GetFristVariableFromScopeAndParent(scope, name); vairable != nil {
					ret = vairable
				}
				if ret == nil {
					return nil
				}
				if _, ok := ToParameter(ret.GetValue()); ok {
					parentBuilder := builder.parentBuilder
					if parentBuilder != nil {
						parentScope := parentBuilder.CurrentBlock.ScopeTable
						return GetScope(parentScope, name, parentBuilder)
					}
				}

				return ret
			}

			// A parameter may already be a lazy row after a unit spill.
			if modify.IsParameter() || strings.HasPrefix(se.Name, packagePrefix) {
				assignSideEffectInCurrentScope()
				continue
			}

			obj := se.parameterMemberInner
			if ret := GetScope(currentScope, se.Name, builder); ret != nil {
				applySideEffectByScope(ret)
				continue
			} else if ret := GetScope(currentScope, obj.ObjectName, builder); ret != nil {
				applySideEffectByScope(ret)
				continue
			} else if obj.ObjectName == "this" {
				assignSideEffectInCurrentScope()
				continue
			}

			if isCallerVisibleMemberSideEffectKind(obj.MemberCallKind) {
				assignSideEffectInCurrentScope()
				continue
			}

			// 处理跨闭包的side-effect
			if block := function.GetBlock(); block != nil {
				functionScope := block.ScopeTable
				if ret := GetScope(functionScope, se.Name, builder); ret != nil {
					applySideEffectByScope(ret)
					continue
				} else if obj := se.parameterMemberInner; obj.ObjectName != "" { // 处理object
					if ret := GetScope(functionScope, obj.ObjectName, builder); ret != nil {
						applySideEffectByScope(ret)
						continue
					} else {
						assignSideEffectInCurrentScope()
						continue
					}
				}
			}
		}
	}
}

func (f *FunctionBuilder) SwitchFreevalueInSideEffectFromScope(name string, se *SideEffect, scope ScopeIF) *SideEffect {
	vs := make(Values, 0)
	if scope == nil {
		return se
	}
	if seValue, ok := f.GetValueById(se.Value); ok && seValue != nil {
		if phi, ok := ToPhi(seValue); ok {
			for i, id := range phi.Edge {
				edgeValue, ok := f.GetValueById(id)
				if !ok || edgeValue == nil {
					continue
				}
				vs = append(vs, edgeValue)
				if p, ok := ToParameter(edgeValue); ok && p.IsFreeValue {
					if value := scope.ReadValue(name); value != nil {
						vs[i] = value
					}
				}
			}
			_ = vs
			if callSite, ok := f.GetValueById(se.CallSite); ok && callSite != nil {
				if call, ok := callSite.(*Call); ok {
					sideEffect := f.EmitSideEffect(name, call, phi)
					return sideEffect
				}
			}
		}
	}
	return se
}

type paramCallStatus uint8

const (
	paramCallNever paramCallStatus = iota
	paramCallMaybe
	paramCallMust
)

type paramAnalysisKey struct {
	fnID  int64
	index int
}

// analyzeParameterCallStatus classifies whether calleeFunc's formal parameter
// at paramIndex is never invoked, invoked on some paths/transitively (maybe),
// or invoked along every reachable normal exit path (must).
func analyzeParameterCallStatus(calleeFunc *Function, paramIndex int) paramCallStatus {
	return analyzeParameterCallStatusRec(nil, calleeFunc, paramIndex, make(map[paramAnalysisKey]bool))
}

func analyzeParameterCallStatusForCall(c *Call, calleeFunc *Function, paramIndex int) paramCallStatus {
	return analyzeParameterCallStatusRec(c, calleeFunc, paramIndex, make(map[paramAnalysisKey]bool))
}

// loopGuaranteedNonEmptyAtCall reports whether a Loop terminator in calleeFunc
// ranges over a variadic formal that receives at least one concrete argument
// at call site c (so the loop body executes at least once before loop.Exit).
func loopGuaranteedNonEmptyAtCall(c *Call, calleeFunc *Function, blk *BasicBlock) (int64, bool) {
	if c == nil || calleeFunc == nil || blk == nil || len(blk.Insts) == 0 || c.IsEllipsis || len(calleeFunc.Params) == 0 {
		return 0, false
	}
	vIdx := calleeFunc.VariadicParameterIndex()
	if vIdx < 0 && len(c.Args) > len(calleeFunc.Params) {
		vIdx = len(calleeFunc.Params) - 1
	}
	if vIdx < 0 || vIdx >= len(calleeFunc.Params) || len(c.Args) <= vIdx {
		return 0, false
	}
	last, _ := calleeFunc.GetInstructionById(blk.Insts[len(blk.Insts)-1])
	loopInst, ok := last.(*Loop)
	if !ok || loopInst == nil || loopInst.Exit <= 0 {
		return 0, false
	}
	vParamID := calleeFunc.Params[vIdx]
	for _, iid := range blk.Insts {
		inst, _ := calleeFunc.GetInstructionById(iid)
		if nextInst, ok := inst.(*Next); ok && nextInst != nil && nextInst.Iter == vParamID {
			return loopInst.Exit, true
		}
	}
	return 0, false
}

func analyzeParameterCallStatusRec(callSite *Call, calleeFunc *Function, paramIndex int, visited map[paramAnalysisKey]bool) paramCallStatus {
	if calleeFunc == nil || paramIndex < 0 || paramIndex >= len(calleeFunc.Params) || len(calleeFunc.Blocks) == 0 {
		return paramCallNever
	}
	key := paramAnalysisKey{fnID: calleeFunc.GetId(), index: paramIndex}
	if visited[key] {
		return paramCallMaybe
	}
	visited[key] = true
	defer delete(visited, key)

	paramId := calleeFunc.Params[paramIndex]
	param, ok := calleeFunc.GetValueById(paramId)
	if !ok || utils.IsNil(param) {
		return paramCallNever
	}

	// Collect param and any local Phi/SideEffect values carrying param.
	tracked := map[int64]bool{paramId: true}
	work := []Node{param}
	for len(work) > 0 {
		cur := work[0]
		work = work[1:]
		for _, user := range cur.GetUsers() {
			if user == nil || tracked[user.GetId()] {
				continue
			}
			// Reloaded users are LazyInstructions. Their opcode identifies
			// callback aliases without materializing unrelated instructions.
			switch user.GetOpcode() {
			case SSAOpcodePhi, SSAOpcodeSideEffect:
				tracked[user.GetId()] = true
				work = append(work, user)
			}
		}
	}

	mustCallBlocks := make(map[int64]bool)
	sawAnyCall := false
	for id := range tracked {
		val, ok := calleeFunc.GetValueById(id)
		if !ok || utils.IsNil(val) {
			continue
		}
		for _, user := range val.GetUsers() {
			if user == nil || user.GetOpcode() != SSAOpcodeCall {
				continue
			}
			call, isCall := ToCall(user)
			if !isCall || call == nil {
				continue
			}
			if call.Method == id {
				sawAnyCall = true
				// Only a direct unaliased parameter call counts as must-call on this block;
				// a Phi-merged value might carry another function on another path.
				if id == paramId && call.GetBlock() != nil {
					mustCallBlocks[call.GetBlock().GetId()] = true
				}
				continue
			}
			// Check transitive forwarding: callee calls sub(cb, ...).
			for argIdx, argID := range call.Args {
				if argID != id {
					continue
				}
				subMethod, ok := call.GetValueById(call.Method)
				if !ok || utils.IsNil(subMethod) {
					sawAnyCall = true
					continue
				}
				subFuncs, complete := resolveCallbackTargets(call, subMethod)
				if len(subFuncs) == 0 {
					// Extern/opaque callee might invoke the callback.
					sawAnyCall = true
					continue
				}
				allMust := complete && id == paramId
				anyCall := false
				for _, subFn := range subFuncs {
					if len(subFn.Blocks) == 0 {
						anyCall = true
						allMust = false
						continue
					}
					st := analyzeParameterCallStatusRec(call, subFn, argIdx, visited)
					if st != paramCallNever {
						anyCall = true
					}
					if st != paramCallMust {
						allMust = false
					}
				}
				if anyCall {
					sawAnyCall = true
				}
				if allMust && anyCall && call.GetBlock() != nil {
					mustCallBlocks[call.GetBlock().GetId()] = true
				}
			}
		}
	}

	if !sawAnyCall {
		return paramCallNever
	}
	if len(mustCallBlocks) == 0 {
		return paramCallMaybe
	}

	// Verify that calleeFunc has at least one reachable normal exit AND that
	// every path from entry to every reachable normal exit passes through a
	// must-call block. Functions with zero normal exits cannot prove must-call.
	entry, ok := calleeFunc.GetBasicBlockByID(calleeFunc.EnterBlock)
	if !ok || entry == nil {
		return paramCallMaybe
	}
	// First compute all reachable blocks and normal exits.
	reachable := make(map[int64]bool)
	normalExits := make(map[int64]bool)
	queue := []*BasicBlock{entry}
	reachable[entry.GetId()] = true
	for len(queue) > 0 {
		blk := queue[0]
		queue = queue[1:]
		hasReturn := false
		endsPanic := false
		for _, iid := range blk.Insts {
			inst, _ := calleeFunc.GetInstructionById(iid)
			if inst == nil {
				continue
			}
			if inst.GetOpcode() == SSAOpcodeReturn {
				hasReturn = true
			}
		}
		if len(blk.Insts) > 0 {
			if last := blk.LastInst(); last != nil && last.GetOpcode() == SSAOpcodePanic {
				endsPanic = true
			}
		}
		if hasReturn || (len(blk.Succs) == 0 && !endsPanic) {
			normalExits[blk.GetId()] = true
		}
		for _, sid := range blk.Succs {
			if reachable[sid] {
				continue
			}
			if succ, ok := calleeFunc.GetBasicBlockByID(sid); ok && succ != nil {
				reachable[sid] = true
				queue = append(queue, succ)
			}
		}
	}
	if len(normalExits) == 0 {
		return paramCallMaybe
	}
	// BFS from entry avoiding mustCallBlocks: if any normal exit is reachable
	// without executing a mustCallBlock, the call is conditional (maybe).
	if mustCallBlocks[entry.GetId()] {
		return paramCallMust
	}
	avoidVisited := map[int64]bool{entry.GetId(): true}
	avoidQueue := []*BasicBlock{entry}
	for len(avoidQueue) > 0 {
		blk := avoidQueue[0]
		avoidQueue = avoidQueue[1:]
		if normalExits[blk.GetId()] {
			return paramCallMaybe
		}
		skipExitID, guaranteedTrip := loopGuaranteedNonEmptyAtCall(callSite, calleeFunc, blk)
		for _, sid := range blk.Succs {
			if guaranteedTrip && sid == skipExitID {
				continue
			}
			if avoidVisited[sid] || mustCallBlocks[sid] {
				continue
			}
			if succ, ok := calleeFunc.GetBasicBlockByID(sid); ok && succ != nil {
				avoidVisited[sid] = true
				avoidQueue = append(avoidQueue, succ)
			}
		}
	}
	return paramCallMust
}

// IsParameterNeverCalledOrEscaped reports true only when calleeFunc has a full
// SSA body and its paramIndex formal is provably never invoked, never returned,
// never stored into a member/container, and never passed to an escaping/calling
// callee.
func IsParameterNeverCalledOrEscaped(calleeFunc *Function, paramIndex int) bool {
	return isParameterNeverCalledOrEscapedRec(calleeFunc, paramIndex, make(map[paramAnalysisKey]bool))
}

func isParameterNeverCalledOrEscapedRec(calleeFunc *Function, paramIndex int, visited map[paramAnalysisKey]bool) bool {
	if calleeFunc == nil || paramIndex < 0 || paramIndex >= len(calleeFunc.Params) || len(calleeFunc.Blocks) == 0 {
		return false
	}
	key := paramAnalysisKey{fnID: calleeFunc.GetId(), index: paramIndex}
	if visited[key] {
		return false
	}
	visited[key] = true
	defer delete(visited, key)

	paramId := calleeFunc.Params[paramIndex]
	param, ok := calleeFunc.GetValueById(paramId)
	if !ok || utils.IsNil(param) {
		return false
	}
	if param.IsMember() {
		return false
	}
	for _, user := range param.GetUsers() {
		if user == nil {
			continue
		}
		switch u := user.(type) {
		case *Call:
			if u.Method == paramId {
				return false
			}
			subMethod, ok := u.GetValueById(u.Method)
			if !ok || utils.IsNil(subMethod) {
				return false
			}
			subFn, isFn := ToFunction(subMethod)
			if !isFn || subFn == nil || len(subFn.Blocks) == 0 {
				return false
			}
			for argIdx, argID := range u.Args {
				if argID == paramId && !isParameterNeverCalledOrEscapedRec(subFn, argIdx, visited) {
					return false
				}
			}
		default:
			// Returned, stored in a Phi/Make/SideEffect/member/etc.: conservatively escaped.
			return false
		}
	}
	// Also check if param appears directly in any Return instruction.
	for _, rid := range calleeFunc.Return {
		ri, ok := calleeFunc.GetInstructionById(rid)
		if !ok || ri == nil {
			continue
		}
		if ret, ok := ToReturn(ri); ok && ret != nil {
			for _, resID := range ret.Results {
				if resID == paramId {
					return false
				}
			}
		}
	}
	return true
}

func isParameterCalledInFunction(calleeFunc *Function, paramIndex int) bool {
	return analyzeParameterCallStatus(calleeFunc, paramIndex) != paramCallNever
}

// resolveCallbackTargets unpacks direct functions and Phi-selected callback
// candidates. complete is true iff every branch resolved to a concrete *Function.
func resolveCallbackTargets(c *Call, val Value) ([]*Function, bool) {
	if utils.IsNil(val) {
		return nil, false
	}
	var out []*Function
	seenFuncs := make(map[int64]bool)
	seenNodes := make(map[int64]bool)
	complete := true
	var walk func(v Value)
	walk = func(v Value) {
		if utils.IsNil(v) {
			complete = false
			return
		}
		if seenNodes[v.GetId()] {
			return
		}
		seenNodes[v.GetId()] = true
		if fn, ok := ToFunction(v); ok && fn != nil {
			if !seenFuncs[fn.GetId()] {
				seenFuncs[fn.GetId()] = true
				out = append(out, fn)
			}
			return
		}
		if phi, ok := ToPhi(v); ok && phi != nil && len(phi.Edge) > 0 {
			for _, eid := range phi.Edge {
				ev, ok := c.GetValueById(eid)
				if !ok || utils.IsNil(ev) {
					complete = false
					continue
				}
				walk(ev)
			}
			return
		}
		if se, ok := ToSideEffect(v); ok && se != nil && se.Value > 0 {
			if inner, ok := c.GetValueById(se.Value); ok && !utils.IsNil(inner) {
				walk(inner)
				return
			}
		}
		if fv, ok := ToFreeValue(v); ok && fv != nil {
			if def := fv.GetDefault(); !utils.IsNil(def) {
				if def.Masked() {
					complete = false
				}
				walk(def)
				return
			}
		}
		complete = false
	}
	walk(val)
	return out, complete && len(out) > 0
}

// resolveCallbackMemberTarget resolves a captured member write inside a
// callback (such as `obj.n = 1803`, `obj["a.b"] = 1`, or `obj.inner.leaf = 1`)
// to its concrete caller object and key value without overwriting the root object.
func resolveCallbackMemberTarget(
	c *Call,
	builder *FunctionBuilder,
	currentScope ScopeIF,
	argFunc *Function,
	se *FunctionSideEffect,
) (obj Value, key Value, ok bool) {
	if se == nil {
		return nil, nil, false
	}
	if se.parameterMemberInner != nil && se.MemberCallKind == FreeValueMemberCall {
		if o, found := se.GetActualParam(c); found && !utils.IsNil(o) {
			obj = o
		} else if se.MemberCallObjectName != "" {
			if ov := ReadVariableFromScopeAndParent(currentScope, se.MemberCallObjectName); ov != nil {
				obj = ov.GetValue()
			}
		}
		if k, found := c.GetValueById(se.MemberCallKey); found && !utils.IsNil(k) {
			key = k
		} else if argFunc != nil {
			if k, found := argFunc.GetValueById(se.MemberCallKey); found && !utils.IsNil(k) {
				key = k
			}
		}
		if !utils.IsNil(obj) && !utils.IsNil(key) {
			return obj, key, true
		}
	}
	if se.parameterMemberInner != nil && se.MemberCallKind == MoreParameterMember && argFunc != nil {
		// Walk nested ParameterMember chain (e.g. captured obj.inner.leaf) back to its root object.
		var resolvePM func(pm *ParameterMember, depth int) Value
		resolvePM = func(pm *ParameterMember, depth int) Value {
			if pm == nil || depth > 16 {
				return nil
			}
			var parentObj Value
			switch pm.MemberCallKind {
			case FreeValueMemberCall:
				if o, found := pm.GetActualParam(c); found && !utils.IsNil(o) {
					parentObj = o
				} else if pm.MemberCallObjectName != "" {
					if ov := ReadVariableFromScopeAndParent(currentScope, pm.MemberCallObjectName); ov != nil {
						parentObj = ov.GetValue()
					}
				}
			case MoreParameterMember:
				if idx := pm.MemberCallObjectIndex; idx >= 0 && idx < len(argFunc.ParameterMembers) {
					if parentVal, found := argFunc.GetValueById(argFunc.ParameterMembers[idx]); found {
						if parentPM, isPM := ToParameterMember(parentVal); isPM {
							parentObj = resolvePM(parentPM, depth+1)
						}
					}
				}
			}
			if utils.IsNil(parentObj) {
				return nil
			}
			k, found := argFunc.GetValueById(pm.MemberCallKey)
			if !found || utils.IsNil(k) {
				k, _ = c.GetValueById(pm.MemberCallKey)
			}
			if utils.IsNil(k) {
				return nil
			}
			if existing := lookupExistingMemberValue(builder, parentObj, k); !utils.IsNil(existing) {
				return existing
			}
			return builder.ReadMemberCallValue(parentObj, k)
		}
		if idx := se.MemberCallObjectIndex; idx >= 0 && idx < len(argFunc.ParameterMembers) {
			if parentVal, found := argFunc.GetValueById(argFunc.ParameterMembers[idx]); found {
				if parentPM, isPM := ToParameterMember(parentVal); isPM {
					obj = resolvePM(parentPM, 0)
				}
			}
		}
		if k, found := c.GetValueById(se.MemberCallKey); found && !utils.IsNil(k) {
			key = k
		} else if k, found := argFunc.GetValueById(se.MemberCallKey); found && !utils.IsNil(k) {
			key = k
		}
		if !utils.IsNil(obj) && !utils.IsNil(key) {
			return obj, key, true
		}
	}
	if objName, field := splitMemberVerboseName(se); objName != "" && field != "" {
		if ov := ReadVariableFromScopeAndParent(currentScope, objName); ov != nil {
			if o := ov.GetValue(); !utils.IsNil(o) {
				return o, builder.EmitConstInst(field), true
			}
		}
	}
	return nil, nil, false
}

// splitMemberVerboseName splits `params.file_count` into its object name and
// field. A side effect created for a captured object member already carries the
// object variable and the field in its verbose name.
func splitMemberVerboseName(se *FunctionSideEffect) (objName, field string) {
	if se == nil || se.Variable == nil {
		return "", ""
	}
	objName = se.Variable.GetName()
	if objName == "" || strings.ContainsAny(objName, ".#") {
		return "", ""
	}
	if !strings.HasPrefix(se.VerboseName, objName+".") {
		return "", ""
	}
	field = strings.TrimPrefix(se.VerboseName, objName+".")
	if field == "" || strings.Contains(field, ".") {
		return "", ""
	}
	return objName, field
}

func propagateOpaqueCallbackSideEffects(c *Call, builder *FunctionBuilder, currentScope ScopeIF) {
	applyOne := func(argFunc *Function) {
		recoverBuilder := builder.SetCurrent(c)
		defer recoverBuilder()
		for _, se := range argFunc.Type.SideEffects {
			if se == nil || se.Kind != NormalSideEffect {
				continue
			}
			modify, ok := c.GetValueById(se.Modify)
			if !ok || utils.IsNil(modify) {
				modify, ok = argFunc.GetValueById(se.Modify)
				if !ok || utils.IsNil(modify) {
					continue
				}
			}
			if modify.IsSideEffect() {
				continue
			}
			if obj, key, isMember := resolveCallbackMemberTarget(c, builder, currentScope, argFunc, se); isMember {
				priorVal := lookupExistingMemberValue(builder, obj, key)
				memberVariable := builder.CreateMemberCallVariable(obj, key)
				if memberVariable == nil {
					continue
				}
				sideEffect := builder.EmitSideEffect(se.Name, c, modify)
				if sideEffect == nil {
					continue
				}
				sideEffect.SetVerboseName(se.VerboseName)
				var assigned Value = sideEffect
				if se.MayWrite && !utils.IsNil(priorVal) {
					if merged := builder.EmitPhi(memberVariable.GetName(), Values{priorVal, sideEffect}); merged != nil {
						assigned = merged
					}
				}
				builder.AssignVariable(memberVariable, assigned)
				if c.SideEffectValue == nil {
					c.SideEffectValue = make(map[string]int64)
				}
				c.SideEffectValue[se.VerboseName] = sideEffect.GetId()
				propagateDynamicKeyWeakUpdates(builder, obj, key, sideEffect)
				continue
			}
			varName := se.Name
			if se.Variable != nil && se.Variable.GetName() != "" {
				varName = se.Variable.GetName()
			}
			priorVal := currentScope.ReadValue(varName)
			sideEffect := builder.EmitSideEffect(se.Name, c, modify)
			if sideEffect == nil {
				continue
			}
			sideEffect.SetVerboseName(se.VerboseName)
			variable := builder.CreateVariableForce(varName)
			if variable == nil {
				continue
			}
			if v := ReadVariableFromScopeAndParent(currentScope, se.Name); v != nil {
				variable.SetCaptured(v)
			}
			var assigned Value = sideEffect
			if se.MayWrite && !utils.IsNil(priorVal) {
				if merged := builder.EmitPhi(varName, Values{priorVal, sideEffect}); merged != nil {
					assigned = merged
				}
			}
			builder.AssignVariable(variable, assigned)
		}
	}

	for _, argId := range c.Args {
		argValue, ok := c.GetValueById(argId)
		if !ok || utils.IsNil(argValue) {
			continue
		}
		funcs, _ := resolveCallbackTargets(c, argValue)
		for _, argFunc := range funcs {
			if argFunc == nil || argFunc.Type == nil || len(argFunc.FreeValues) == 0 {
				continue
			}
			applyOne(argFunc)
		}
	}
}

func handleArgumentFunctionSideEffect(c *Call, calleeFuncTyp *FunctionType) {
	defer c.markPersistenceDirty()
	function := c.GetFunc()
	if function == nil {
		return
	}
	builder := function.builder
	if builder == nil {
		return
	}

	currentScope := c.GetBlock().ScopeTable
	if currentScope == nil {
		return
	}

	if calleeFuncTyp == nil {
		propagateOpaqueCallbackSideEffects(c, builder, currentScope)
		return
	}

	method, ok := c.GetValueById(c.Method)
	if !ok || utils.IsNil(method) {
		return
	}
	calleeFunc, isCalleeFunc := ToFunction(method)
	if !isCalleeFunc || len(calleeFunc.Blocks) == 0 {
		propagateOpaqueCallbackSideEffects(c, builder, currentScope)
		return
	}

	type resolvedCallbackWrite struct {
		argFunc *Function
		se      *FunctionSideEffect
		modify  Value
	}
	type callbackTargetGroup struct {
		isMember bool
		varName  string
		obj      Value
		key      Value
		seName   string
		verbose  string
		writes   []resolvedCallbackWrite
		funcs    map[int64]bool
	}

	applyArgCallbacks := func(argIndex int, funcs []*Function, complete bool, status paramCallStatus) {
		recoverBuilder := builder.SetCurrent(c)
		defer recoverBuilder()

		var groupOrder []string
		groups := make(map[string]*callbackTargetGroup)

		for _, argFunc := range funcs {
			if argFunc == nil || argFunc.Type == nil || len(argFunc.Type.SideEffects) == 0 {
				continue
			}
			for _, se := range argFunc.Type.SideEffects {
				if se == nil || se.Kind != NormalSideEffect {
					continue
				}
				modify, ok := c.GetValueById(se.Modify)
				if !ok || utils.IsNil(modify) {
					modify, ok = argFunc.GetValueById(se.Modify)
					if !ok || utils.IsNil(modify) {
						continue
					}
				}
				if strings.HasPrefix(se.Name, packagePrefix) {
					modify = c.callbackStore(calleeFunc, argFunc, argIndex, modify)
				}
				var gKey string
				var group *callbackTargetGroup
				if obj, key, isMember := resolveCallbackMemberTarget(c, builder, currentScope, argFunc, se); isMember {
					memberName, _ := CombineMemberCallVariableName(obj, key)
					if memberName == "" {
						memberName = se.VerboseName
					}
					gKey = "M:" + memberName
					group = groups[gKey]
					if group == nil {
						group = &callbackTargetGroup{
							isMember: true,
							obj:      obj,
							key:      key,
							seName:   se.Name,
							verbose:  se.VerboseName,
							funcs:    make(map[int64]bool),
						}
						groups[gKey] = group
						groupOrder = append(groupOrder, gKey)
					}
				} else {
					varName := se.Name
					if se.Variable != nil && se.Variable.GetName() != "" {
						varName = se.Variable.GetName()
					}
					gKey = "V:" + varName
					group = groups[gKey]
					if group == nil {
						group = &callbackTargetGroup{
							isMember: false,
							varName:  varName,
							seName:   se.Name,
							verbose:  se.VerboseName,
							funcs:    make(map[int64]bool),
						}
						groups[gKey] = group
						groupOrder = append(groupOrder, gKey)
					}
				}
				group.writes = append(group.writes, resolvedCallbackWrite{argFunc: argFunc, se: se, modify: modify})
				group.funcs[argFunc.GetId()] = true
			}
		}

		for _, gKey := range groupOrder {
			group := groups[gKey]
			allMust := complete && status == paramCallMust && len(group.funcs) == len(funcs)
			if allMust {
				for _, w := range group.writes {
					if w.se.MayWrite {
						allMust = false
						break
					}
				}
			}

			var priorVal Value
			var variable *Variable
			var phiName string
			if group.isMember {
				priorVal = lookupExistingMemberValue(builder, group.obj, group.key)
				variable = builder.CreateMemberCallVariable(group.obj, group.key)
				if variable == nil {
					continue
				}
				phiName = variable.GetName()
			} else {
				priorVal = currentScope.ReadValue(group.varName)
				variable = builder.CreateVariableForce(group.varName)
				if variable == nil {
					continue
				}
				if v := ReadVariableFromScopeAndParent(currentScope, group.seName); v != nil {
					variable.SetCaptured(v)
				}
				phiName = group.varName
			}

			emitted := make(Values, 0, len(group.writes)+1)
			if !allMust && !utils.IsNil(priorVal) {
				emitted = append(emitted, priorVal)
			}
			var lastSE *SideEffect
			for _, w := range group.writes {
				seInst := builder.EmitSideEffect(w.se.Name, c, w.modify)
				if seInst == nil {
					continue
				}
				seInst.SetVerboseName(w.se.VerboseName)
				lastSE = seInst
				emitted = append(emitted, seInst)
				if c.SideEffectValue == nil {
					c.SideEffectValue = make(map[string]int64)
				}
				c.SideEffectValue[w.se.VerboseName] = seInst.GetId()
			}
			if len(emitted) == 0 {
				continue
			}
			var assigned Value
			if len(emitted) == 1 {
				assigned = emitted[0]
			} else {
				assigned = builder.EmitPhi(phiName, emitted)
			}
			if !utils.IsNil(assigned) {
				builder.AssignVariable(variable, assigned)
				if group.isMember && lastSE != nil {
					propagateDynamicKeyWeakUpdates(builder, group.obj, group.key, assigned)
				}
			}
		}
	}

	for i, argId := range c.Args {
		argValue, ok := c.GetValueById(argId)
		if !ok || utils.IsNil(argValue) {
			continue
		}
		funcs, complete := resolveCallbackTargets(c, argValue)
		if len(funcs) == 0 {
			continue
		}
		hasEffects := false
		for _, f := range funcs {
			if f != nil && f.Type != nil && len(f.Type.SideEffects) > 0 {
				hasEffects = true
				break
			}
		}
		if !hasEffects {
			continue
		}
		status := analyzeParameterCallStatusForCall(c, calleeFunc, i)
		if status == paramCallNever {
			continue
		}
		applyArgCallbacks(i, funcs, complete, status)
	}
}
