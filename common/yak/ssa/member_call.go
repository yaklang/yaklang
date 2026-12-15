package ssa

import (
	"github.com/yaklang/yaklang/common/utils"
)

// get field value
func (b *FunctionBuilder) getFieldValue(object, key Value, wantFunction bool) Value {
	if b.structCopies != nil && !wantFunction {
		b.snapshotField(object, key)
	}
	res := checkCanMemberCallExist(object, key, wantFunction)
	// normal member
	// use name  peek value
	if ret := b.PeekValueInThisFunction(res.name); ret != nil {
		if !wantFunction && staleElementRead(object, key, ret) {
			return b.createDefaultMember(res, object, key, false)
		}
		recordMemberRead(object, key, ret)
		return ret
	}
	if !isStaticBlueprintMemberAccess(object, key) {
		if members := GetMembersByKey(object, key); len(members) > 0 {
			if wantFunction {
				for _, member := range members {
					if utils.IsNil(member) {
						continue
					}
					if typ := member.GetType(); typ != nil && typ.GetTypeKind() == FunctionTypeKind {
						// The first reader of an unresolved imported method allocates
						// a placeholder in its own compile unit. Reusing that placeholder
						// from a sibling would make both calls depend on scheduling.
						if member.GetOpcode() == SSAOpcodeUndefined && b.GetProgram().ConcurrentUnitBuildEnabled() {
							if def, consumer := object.GetFunc(), member.GetFunc(); def != nil && consumer != nil && def.GetProgram() != consumer.GetProgram() && consumer.GetProgram() != b.GetProgram() {
								continue
							}
						}
						return member
					}
				}
			} else if !utils.IsNil(members[0]) && !staleElementRead(object, key, members[0]) {
				recordMemberRead(object, key, members[0])
				return members[0]
			}
		}
	}

	// default member
	value := b.createDefaultMember(res, object, key, wantFunction)
	recordMemberRead(object, key, value)
	return value
}

// isStaticBlueprintMemberAccess reports whether object/key denote a class static
// member access such as A.value, where static/phi resolution must stay in charge.
func isStaticBlueprintMemberAccess(object, key Value) bool {
	if utils.IsNil(object) || utils.IsNil(key) {
		return false
	}
	blueprint, ok := ToBluePrintType(object.GetType())
	if !ok {
		return false
	}
	return isBlueprintStaticAccessValue(object, blueprint)
}

func (b *FunctionBuilder) getStaticFieldValue(object, key Value, wantFunction bool) Value {
	// only static member and method need to be checked
	if !b.isSupportClassStaticModifier() {
		return nil
	}
	// get member or method
	getValueFromClass := func(class *Blueprint) Value {
		keyName := GetKeyString(key)
		if keyName == "" {
			keyName = key.String()
		}
		var get func(string) Value
		if wantFunction {
			get = class.GetStaticMethod
		} else {
			get = class.GetStaticMember
		}
		return get(keyName)
	}
	// className.Key
	if un, ok := ToUndefined(object); ok && un.Kind == UndefinedValueInValid {
		if bp := b.GetBluePrint(un.GetName()); bp != nil {
			if ret := getValueFromClass(bp); ret != nil {
				return ret
			}
		}
	}

	// classInstance.Key
	if blueprint, ok := object.GetType().(*Blueprint); ok {
		if isBlueprintStaticAccessValue(object, blueprint) || b.allowStaticMemberAccessByInstance() {
			if ret := getValueFromClass(blueprint); ret != nil {
				return ret
			}
		}
	}
	return nil
}

func (b *FunctionBuilder) InterfaceAddFieldBuild(
	size int, keys func(int) Value, value func(int) Value,
) *Make {
	// lValueLen := NewConst(size)
	var lValueLen Value = nil
	itf := b.EmitMakeWithoutType(lValueLen, lValueLen)
	if utils.IsNil(itf) {
		return nil
	}
	if b.MarkedVariable != nil {
		itf.SetName(b.MarkedVariable.GetName())
		b.MarkedThisObject = itf
		defer func() {
			b.MarkedThisObject = nil
		}()
	}
	ityp := newObjectType(size)
	itf.SetType(ityp)
	for i := 0; i < size; i++ {
		key := keys(i)
		value := value(i)
		v := b.CreateMemberCallVariable(itf, key)
		b.AssignVariable(v, value)
	}
	ityp.Finish()
	// ityp.Len = len(vs)
	return itf
}

func (b *FunctionBuilder) getDefaultMemberOrMethodByClass(object, key Value, method bool) Value {
	if !b.isSupportClass() {
		return nil
	}
	// class blue print
	bluePrint, ok := ToBluePrintType(object.GetType())
	if !ok {
		return nil
	}
	keyName := GetKeyString(key)
	if keyName == "" {
		keyName = key.String()
	}
	if method {
		if normalMethod := bluePrint.GetNormalMethod(keyName); !utils.IsNil(normalMethod) {
			return normalMethod
		}
	}
	if effect, ok := ToSideEffect(object); ok && effect.CallSite > 0 && effect.Value > 0 {
		if raw, ok := effect.GetValueById(effect.Value); ok {
			if nested, ok := ToMake(raw); ok {
				if _, known := GetLatestMemberByKey(nested, key); known {
					return nil
				}
			}
		}
	}
	if member := bluePrint.GetNormalMember(keyName); !utils.IsNil(member) {
		return member
	}
	return nil
}

func (b *FunctionBuilder) createDefaultMember(res checkMemberResult, object, key Value, wantFunction bool) Value {
	// create undefined memberCall value if the value can not be peeked
	name := res.name
	// normal method
	typ := res.typ
	if wantFunction {
		// this get will call function Builder, then should refresh the typ
		keyName := GetKeyString(key)
		if keyName == "" {
			keyName = key.String()
		}
		if fun := object.GetProgram().getMethod(object.GetType(), keyName); fun != nil {
			typ = fun.GetType()
		}
	}
	memberHandler := func(member Value) {
		// todo: phi type is anytype,unknown other value
		if typ == nil || typ.GetTypeKind() == AnyTypeKind {
			if wantFunction {
				t := NewFunctionTypeDefine(name, nil, nil, false)
				t.SetIsMethod(true, object.GetType())
				typ = t
			}
			if typ == nil {
				typ = CreateAnyType()
			}
			objType := object.GetType()
			if objType != nil {
				if fts := objType.GetFullTypeNames(); len(fts) != 0 {
					// A default or interned primitive may belong to other variables
					// and programs. Qualify only the new member.
					if typ.GetTypeKind() == AnyTypeKind {
						typ = CreateAnyType()
					}
					typ.SetFullTypeNames(fts)
				}
			}
		}
		if typ != nil {
			member.SetType(typ)
		}
		setMemberCallRelationship(object, key, member)
		setMemberVerboseName(member)
	}
	writeUndefined := func() *Undefined {
		// Missing members of a dependency are synthesized by the consuming
		// unit. Re-entering the declaration block would mutate a completed
		// dependency (and race with other consumers of that same object).
		recoverScope := func() {}
		if !b.GetProgram().ConcurrentUnitBuildEnabled() || (object.GetFunc() != nil && object.GetFunc().GetProgram() == b.GetProgram()) {
			recoverScope = b.SetCurrent(object, true)
		}
		displayName := name
		if _, ok := ToConstInst(key); !ok {
			if memberName := getMemberVerboseName(object, key); memberName != "" {
				displayName = memberName
			}
		}
		un := b.writeUndefine(name, displayName)
		recoverScope()
		if res.exist {
			un.Kind = UndefinedMemberValid
		} else {
			un.Kind = UndefinedMemberInValid
		}

		return un
	}
	if para, ok := ToParameter(object); ok {
		pm := b.NewParameterMember(name, para, key)
		memberHandler(pm)
		return pm
	}
	if member, ok := ToParameterMember(object); ok && (!wantFunction || b.prog.config.isSupportConstMethod) {
		if pm := b.NewMoreParameterMember(name, member, key); pm != nil {
			memberHandler(pm)
			return pm
		}
	}
	if ret := b.getStaticFieldValue(object, key, wantFunction); ret != nil {
		return ret
	}
	// this function only try get value field
	if field := b.getDefaultMemberOrMethodByClass(object, key, false); !utils.IsNil(field) {
		return field
	}
	un := writeUndefined()
	memberHandler(un)
	return un
}

func (b *FunctionBuilder) checkAndCreateDefaultMember(res checkMemberResult, object, key Value) {
	// 	recoverScope := b.SetCurrent(object, true)
	if ret := b.PeekValueInThisFunction(res.name); ret != nil {
		return
	}
	if !res.exist {
		object.NewError(Error, "ObjectError",
			InvalidField(res.ObjType.String(), GetKeyString(key)),
		)
	}

	currentScope := b.CurrentBlock.ScopeTable
	defBlock := object.GetBlock()
	if defBlock == nil {
		return
	}
	// Some frontends open a lexical body block immediately after entry.
	// A first store there is unconditional. An uninitialized field needs
	// no incoming value in its history. Preserve the receiver projection
	// for real initializers so later writes mask that value at call sites.
	if object.GetOpcode() == SSAOpcodeParameter && defBlock.GetId() == b.EnterBlock &&
		len(defBlock.Insts) != 0 && len(b.CurrentBlock.Preds) == 1 && b.CurrentBlock.Preds[0] == b.EnterBlock {
		if jump, ok := ToJump(defBlock.LastInst()); ok && jump.To == b.CurrentBlock.GetId() {
			initial := b.getDefaultMemberOrMethodByClass(object, key, false)
			if utils.IsNil(initial) || initial.GetOpcode() == SSAOpcodeUndefined {
				return
			}
		}
	}
	objectScope := defBlock.ScopeTable
	if utils.IsNil(currentScope) || utils.IsNil(objectScope) {
		return
	}
	// is sub-scope and not same, just child scope
	if currentScope.IsSameOrSubScope(objectScope) && !currentScope.Compare(objectScope) {
		b.createDefaultMember(res, object, key, false)
	}
}

// A cached symbolic read remains valid until a concrete element is
// overwritten. Keep the earlier load for its original users and give
// subsequent observations their own position in member history.
func staleElementRead(object, key, result Value) bool {
	if object.GetOpcode() != SSAOpcodeMake || key.GetOpcode() == SSAOpcodeConstInst || result.GetOpcode() != SSAOpcodeUndefined {
		return false
	}
	previous, ok := ToUndefined(result)
	if !ok || (previous.Kind != UndefinedMemberValid && previous.Kind != UndefinedMemberInValid) {
		return false
	}
	pairs := object.getAnValue().snapshotMemberPairs()
	overwritten := false
	for i := len(pairs) - 1; i >= 0; i-- {
		p := pairs[i]
		k, ok := object.GetValueById(p.key)
		if !ok || utils.IsNil(k) {
			continue
		}
		if x, ok := ToConstInst(k); ok {
			if x.IsInteger() {
				overwritten = true
			}
		} else if p.member == result.GetId() {
			return overwritten
		}
	}
	return false
}
