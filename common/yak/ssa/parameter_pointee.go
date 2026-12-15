package ssa

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Erasing *T to T for member lookup must not coalesce the two Go
// assignments p = q and *p = x. All aliases of a pointer parameter
// share one SSA location, independent of the variable used to reach it.
const pointeePrefix = "@deref#"

// Use the existing pointer payload key so an address projection
// remains comparable through a chain of forwarded record fields.
const derefKey = "@value"

func pointeeName(p Value) string { return pointeePrefix + strconv.FormatInt(p.GetId(), 10) }

// ReadParameterPointee reads a formal location at this program point.
func (b *FunctionBuilder) ReadParameterPointee(p Value) Value {
	if utils.IsNil(p) {
		return nil
	}
	if v := b.CurrentBlock.ScopeTable.ReadVariable(pointeeName(p)); v != nil {
		if current := v.GetValue(); !utils.IsNil(current) && current.GetId() != p.GetId() {
			return current
		}
	}
	if p.GetFunc() == b.Function {
		return b.ReadMemberCallValue(p, b.EmitConstInstPlaceholder(derefKey))
	}
	return p
}

// CreateParameterPointee creates a new version for a store through a formal.
func (b *FunctionBuilder) CreateParameterPointee(p Value) *Variable {
	if utils.IsNil(p) || p.GetFunc() != b.Function {
		return nil
	}
	var index int
	if param, ok := ToParameter(p); ok {
		index = param.FormalParameterIndex
		if !param.IsFreeValue && index < 0 {
			return nil
		}
	} else if field, ok := ToParameterMember(p); ok {
		index = field.FormalParameterIndex
	} else {
		return nil
	}
	name := pointeeName(p)
	head := b.CurrentBlock.ScopeTable.GetHead()
	if head.ReadVariable(name) == nil {
		// Introduce the incoming value lazily, even if the first store is
		// conditional. An untouched branch still sees the original argument.
		head.AssignVariable(head.CreateVariable(name, true), p)
		b.ReferenceParameter(name, index, PointerSideEffect)
	}
	return b.CreateVariableById(name)
}

func (se *FunctionSideEffect) isPointee() bool {
	if se.Kind != PointerSideEffect || se.parameterMemberInner == nil || !strings.HasPrefix(se.Name, pointeePrefix) {
		return false
	}
	switch se.MemberCallKind {
	case ParameterCall, FreeValueMemberCall, MoreParameterMember:
		return true
	}
	return false
}

// Snapshot the location when the call executes. The payload on an
// address is its initial value and may be stale after a local store.
func (b *FunctionBuilder) parameterInput(obj Value) Value {
	obj = b.pointerStorage(obj)

	if obj.GetFunc() == b.Function {
		switch obj.GetOpcode() {
		case SSAOpcodeParameter, SSAOpcodeFreeValue, SSAOpcodeParameterMember:
			return b.ReadParameterPointee(obj)
		}
	}
	if typ := obj.GetType(); typ != nil && typ.GetTypeKind() == PointerKind {
		if _, ok := ToMake(obj); ok {
			return b.GetOriginValue(obj)
		}
	}
	return obj
}

// A pointer returned from a store has the storage identity of the
// stored pointer. Keep the effect itself in the def-use chain.
func (b *FunctionBuilder) pointerStorage(obj Value) Value {
	current := obj
	for depth := 0; depth < int(maxParameterMemberDepth); depth++ {
		effect, ok := ToSideEffect(current)
		if !ok || effect.Value <= 0 {
			return current
		}
		target, ok := effect.GetValueById(effect.Value)
		if !ok || utils.IsNil(target) || target.GetType() == nil || target.GetType().GetTypeKind() != PointerKind {
			return current
		}
		current = target
	}
	b.reportMemberLimit("pointer side effect chain exceeds projection budget")
	return obj
}

// IsPointeeRead identifies the synthetic member used for an explicit
// dereference. A source-level string index with the same text is distinct.
func (pm *ParameterMember) IsPointeeRead() bool {
	if pm == nil || pm.MemberCallKey <= 0 {
		return false
	}
	key, _ := pm.GetValueById(pm.MemberCallKey)
	c, ok := ToConstInst(key)
	return ok && c.ConstType == ConstTypePlaceholder && c.GetRawValue() == derefKey && pm.isPointeeLanguage()
}

func (pm *ParameterMember) isPointeeLanguage() bool {
	prog := pm.GetProgram()
	return prog != nil && ssaconfig.CanonicalLanguage(prog.Language) == ssaconfig.GO
}
