package ssa

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/utils"
)

// MemberCallPlaceholderLabel returns the object part of a placeholder
// member-call name. The label must be identical for the same source expression
// in every compilation: a name built from the value id changes whenever the
// unit is built in a different order, which makes placeholders look like new
// instructions in a diff. The label is a short hash of the definition site, so
// it keeps the "#" prefix and stays as short as the id it replaces.
func MemberCallPlaceholderLabel(v Value) string {
	if utils.IsNil(v) {
		return "0"
	}
	name := stablePlaceholderName(v.GetVerboseName())
	if name != "" {
		if r := v.GetRange(); r != nil {
			start, end := r.GetStartOffset(), r.GetEndOffset()
			if start != 0 || end != 0 {
				// Named values are keyed by name plus their definition site: the
				// name alone repeats across scopes, the site alone repeats across
				// values created by the same expression.
				h := utils.CalcSha1(fmt.Sprintf("%s|%d|%d", name, start, end))
				if len(h) > 8 {
					h = h[:8]
				}
				return h
			}
		}
	}
	// Compiler temporaries and range-less values keep the id: their names carry
	// their own creation order, and a site-only key would merge distinct values
	// that share one expression range.
	return fmt.Sprintf("%d", v.GetId())
}

// stablePlaceholderName returns the verbose name of v when it names a source
// variable rather than a compiler temporary.
func stablePlaceholderName(verbose string) string {
	if verbose == "" || strings.HasPrefix(verbose, "#") {
		return ""
	}
	base := verbose
	if idx := strings.LastIndexAny(base, ".[]"); idx >= 0 && idx < len(base)-1 {
		base = base[idx+1:]
	}
	if base == "" {
		return ""
	}
	if base[0] == 't' || base[0] == 'v' || base[0] == '$' || base[0] == 'a' {
		if _, err := strconv.Atoi(base[1:]); err == nil {
			return ""
		}
	}
	return verbose
}

// MemberCallPlaceholderName builds the name of a placeholder member access.
func MemberCallPlaceholderName(obj, key Value) string {
	return "#" + MemberCallPlaceholderLabel(obj) + "." + MemberCallPlaceholderLabel(key)
}

// MemberCallPlaceholderMember strips the object label from a placeholder name
// and returns the member part. It returns the input unchanged when the name is
// not a placeholder.
func MemberCallPlaceholderMember(name string) string {
	if !strings.HasPrefix(name, "#") {
		return name
	}
	if idx := strings.Index(name, "."); idx >= 0 && idx < len(name)-1 {
		return name[idx+1:]
	}
	return name
}

// value
func setMemberCallRelationship(obj, key, member Value) {
	if utils.IsNil(obj) || utils.IsNil(key) || utils.IsNil(member) {
		log.Debugf("BUG: setMemberCallRelationship called with nil value: %v, %v, %v", obj, key, member)
		return
	}
	if GetKeyString(key) == "" {
		log.Warnf("setMemberCallRelationship empty key obj=%s typ=%v member=%s", obj.GetVerboseName(), obj.GetType(), member.GetVerboseName())
	}
	obj.AddMember(key, member)
	AddObjectKeyPair(member, obj, key)
	if user, ok := obj.(User); ok {
		key.AddUser(user)
	}
	//todo：fix one value for more object-key

	handlerMemberCall := func(phi *Phi) {
		if phi == nil {
			return
		}
		for _, edgeID := range phi.Edge {
			edgeValue, ok := phi.GetValueById(edgeID)
			if !ok || edgeValue == nil {
				continue
			}
			if _, ok := GetLatestMemberByKey(edgeValue, key); ok { // 避免循环
				continue
			}
			if _, ok := edgeValue.(*Call); ok {
				setMemberCallRelationship(edgeValue, key, member)
			}
			if und, ok := edgeValue.(*Undefined); ok {
				if und.Kind == UndefinedValueInValid {
					setMemberCallRelationship(edgeValue, key, member)
				}
			}
		}
	}

	if phi, ok := ToPhi(obj); ok {
		for _, edgeId := range phi.Edge {
			edgeValue, ok := obj.GetValueById(edgeId)
			if !ok || edgeValue == nil {
				continue
			}
			if und, ok := ToUndefined(edgeValue); ok { // 遇到库类和return phi value
				if und.Kind == UndefinedValueValid || und.Kind == UndefinedValueReturn {
					handlerMemberCall(phi)
				}
			}
		}
	}
}

func CombineMemberCallVariableName(caller, callee Value) (string, bool) {
	res := checkCanMemberCallExist(caller, callee)
	return res.name, res.exist
}

type checkMemberResult struct {
	exist   bool
	name    string
	ObjType Type
	typ     Type
}

// memberCallVisitKey identifies one step of a member-read recursion.
//
// The type participates by identity. Types are only ever stored as pointers
// (map[Type]struct{} is already used across the package), so a Type is a cheap,
// comparable key: no GetId() is needed and nothing is stringified. The previous
// version keyed on (typKind, typID, typ.RawString()), but fresh types carry no
// id yet (id is claimed lazily at persist time) and Blueprint.RawString() is
// empty, so distinct class types collapsed into one key -- which made the
// cycle guard fire early and report members of the wrong object.
type memberCallVisitKey struct {
	typ          Type
	valueID      int64
	keyID        int64
	wantFunction bool
}

func makeMemberCallVisitKey(value, key Value, typ Type, wantFunction bool) memberCallVisitKey {
	var valueID int64 = -1
	if !utils.IsNil(value) {
		valueID = value.GetId()
	}
	var keyID int64 = -1
	if !utils.IsNil(key) {
		keyID = key.GetId()
	}
	return memberCallVisitKey{
		typ:          typ,
		valueID:      valueID,
		keyID:        keyID,
		wantFunction: wantFunction,
	}
}

// check can member call, return member name and type
func checkCanMemberCallExist(value, key Value, function ...bool) (ret checkMemberResult) {
	wantFunction := len(function) > 0 && function[0]
	objTyp := defaultAnyType
	if !utils.IsNil(value) {
		objTyp = value.GetType()
	}
	return checkCanMemberCallExistEx(value, key, objTyp, wantFunction, nil, false)
}

func checkCanMemberCallExistEx(value, key Value, objTyp Type, wantFunction bool, visited map[memberCallVisitKey]struct{}, skipPhi bool) (ret checkMemberResult) {
	if utils.IsNil(value) || utils.IsNil(key) {
		log.Errorf("BUG: checkCanMemberCallExist called with nil value: %v, %v", value, key)
		return
	}

	if utils.IsNil(objTyp) {
		objTyp = defaultAnyType
	}

	if visited == nil {
		if !skipPhi {
			if _, ok := ToPhi(value); ok {
				visited = make(map[memberCallVisitKey]struct{}, 8)
			}
		}
		if visited == nil && objTyp.GetTypeKind() == OrTypeKind {
			visited = make(map[memberCallVisitKey]struct{}, 8)
		}
	}
	if visited != nil {
		vk := makeMemberCallVisitKey(value, key, objTyp, wantFunction)
		if _, ok := visited[vk]; ok {
			ret.exist = true
			ret.ObjType = objTyp
			ret.typ = defaultAnyType
			if constInst, ok := ToConstInst(key); ok {
				if constInst.IsNumber() {
					ret.name = fmt.Sprintf("#%s[%d]", MemberCallPlaceholderLabel(value), constInst.Number())
				} else {
					ret.name = fmt.Sprintf("#%s.%s", MemberCallPlaceholderLabel(value), constInst.VarString())
				}
			} else {
				ret.name = MemberCallPlaceholderName(value, key)
			}
			return ret
		}
		visited[vk] = struct{}{}
		defer delete(visited, vk)
	}

	ret.exist = true
	ret.ObjType = objTyp
	keyText := GetKeyString(key)
	if keyText == "" {
		keyText = key.String()
	}
	if constInst, ok := ToConstInst(key); ok {
		if constInst.IsNumber() {
			ret.name = fmt.Sprintf("#%s[%d]", MemberCallPlaceholderLabel(value), constInst.Number())
		} else {
			ret.name = fmt.Sprintf("#%s.%s", MemberCallPlaceholderLabel(value), constInst.VarString())
		}
	} else {
		// key is not const value
		// can't get member value
		if keyText != "" {
			ret.name = fmt.Sprintf("#%s.%s", MemberCallPlaceholderLabel(value), keyText)
		} else {
			ret.name = MemberCallPlaceholderName(value, key)
		}
		switch objTyp.GetTypeKind() {
		case SliceTypeKind, MapTypeKind:
			typ, _ := ToObjectType(objTyp)
			ret.typ = typ.FieldType
			return
		case BytesTypeKind, StringTypeKind:
			ret.typ = CreateNumberType()
			return
		default:
			ret.typ = CreateAnyType()
			return
		}
	}

	// if kind == DynamicKind {
	// }

	// check is method
	if method := value.GetProgram().getMethod(objTyp, keyText, true); !utils.IsNil(method) {
		ret.typ = method.GetType()
		return
	}
	if blueprint, b := ToBluePrintType(objTyp); b {
		if isBlueprintStaticAccessValue(value, blueprint) {
			if method := blueprint.GetStaticMethod(keyText); !utils.IsNil(method) {
				ret.typ = method.GetType()
				return
			}
		}
	}
	if wantFunction {
		if ret.typ == nil {
			ret.exist = false
		}
		return ret
	}

	// Phi value: merge member existence/types from edges (limit recursion depth by skipping nested phi expansion).
	if !skipPhi {
		if phi, ok := ToPhi(value); ok {
			var mergedTypes []Type
			var found bool
			for _, edgeID := range phi.Edge {
				edgeValue, ok := value.GetValueById(edgeID)
				if !ok || edgeValue == nil {
					continue
				}
				subRes := checkCanMemberCallExistEx(edgeValue, key, edgeValue.GetType(), wantFunction, visited, true)
				if subRes.exist {
					found = true
				}
				if !utils.IsNil(subRes.typ) {
					mergedTypes = append(mergedTypes, subRes.typ)
				}
			}
			if found {
				ret.exist = true
				if len(mergedTypes) == 1 {
					ret.typ = mergedTypes[0]
				} else if len(mergedTypes) > 1 {
					ret.typ = NewOrType(mergedTypes...)
				}
				return ret
			}
		}
	}

	switch objTyp.GetTypeKind() {
	case ObjectTypeKind:
		typ, ok := ToObjectType(objTyp)
		if !ok {
			log.Errorf("checkCanMemberCall: %v is structTypeKind but is not a ObjectType", objTyp)
			break
		}
		if fieldTyp := typ.GetField(key); fieldTyp != nil {
			ret.typ = fieldTyp
		} else {
			// not this field
			ret.typ = CreateAnyType()
		}
		return
	case StructTypeKind: // string
		typ, ok := ToObjectType(objTyp)
		if !ok {
			log.Errorf("checkCanMemberCall: %v is structTypeKind but is not a ObjectType", objTyp)
			break
		}
		if TypeCompare(CreateStringType(), key.GetType()) {
			if fieldTyp := typ.GetField(key); fieldTyp != nil {
				ret.typ = fieldTyp
				return
			}
		}
		// type check error
	case TupleTypeKind:
		typ, ok := ToObjectType(objTyp)
		if !ok {
			log.Errorf("checkCanMemberCall: %v is TupleTypeKind but is not a ObjectType", objTyp)
			break
		}
		if TypeCompare(CreateNumberType(), key.GetType()) {
			if fieldTyp := typ.GetField(key); fieldTyp != nil {
				ret.typ = fieldTyp
				return
			}
		}
	case MapTypeKind: // string / number
		typ, ok := ToObjectType(objTyp)
		if !ok {
			log.Errorf("checkCanMemberCall: %v is MapTypeKind but is not a ObjectType", objTyp)
			break
		}
		if TypeCompare(typ.KeyTyp, key.GetType()) {
			if typ.FieldType.GetTypeKind() == AnyTypeKind {
				if fieldTyp := typ.GetField(key); fieldTyp != nil {
					ret.typ = fieldTyp
					return
				}
			}
			ret.typ = typ.FieldType
			return
		}
		// type check error
	case SliceTypeKind:
		typ, ok := ToObjectType(objTyp)
		if !ok {
			log.Errorf("checkCanMemberCall: %v is SliceTypeKind but is not a ObjectType", objTyp)
			break
		}
		if TypeCompare(CreateNumberType(), key.GetType()) {
			if typ.FieldType.GetTypeKind() == AnyTypeKind {
				if fieldTyp := typ.GetField(key); fieldTyp != nil {
					ret.typ = fieldTyp
					return
				}
			}
			ret.typ = typ.FieldType
			return
		}
		// type check error
	case BytesTypeKind, StringTypeKind: // number
		if TypeCompare(CreateNumberType(), key.GetType()) {
			ret.typ = CreateNumberType()
			return
		}
		// type check error
	case AnyTypeKind:
		ret.typ = CreateAnyType()
		return
	case ClassBluePrintTypeKind:
		class, ok := objTyp.(*Blueprint)
		if !ok {
			break
		}
		if method := class.GetNormalMethod(keyText); !utils.IsNil(method) {
			ret.typ = method.GetType()
			return
		}
		if member := class.GetNormalMember(keyText); !utils.IsNil(member) {
			ret.typ = member.GetType()
			return
		}
		if isBlueprintStaticAccessValue(value, class) {
			if member := class.GetStaticMember(keyText); !utils.IsNil(member) {
				ret.typ = member.GetType()
				return
			}
		}
	// OrTypeKind
	case OrTypeKind:
		orTyp, ok := ToOrType(objTyp)
		if !ok {
			return
		}
		var mergedTypes []Type
		var found bool
		for _, subTyp := range orTyp.GetTypes() {
			subRes := checkCanMemberCallExistEx(value, key, subTyp, wantFunction, visited, skipPhi)
			if subRes.exist {
				found = true
			}
			if !utils.IsNil(subRes.typ) {
				mergedTypes = append(mergedTypes, subRes.typ)
			}
		}
		ret.exist = found
		if len(mergedTypes) == 1 {
			ret.typ = mergedTypes[0]
		} else if len(mergedTypes) > 1 {
			ret.typ = NewOrType(mergedTypes...)
		}
		return ret
	case NullTypeKind:
	default:
	}
	//保底操作，从val-member中获取
	if member, exist := GetLatestMemberByKey(value, key); exist {
		ret.typ = member.GetType()
		return
	}
	if member, exist := GetLatestMemberByKeyString(value, keyText); exist {
		ret.typ = member.GetType()
		return
	}
	ret.exist = false
	return
}

func isBlueprintStaticAccessValue(value Value, blueprint *Blueprint) bool {
	if utils.IsNil(value) || blueprint == nil {
		return false
	}
	if container := blueprint.Container(); !utils.IsNil(container) && container.GetId() == value.GetId() {
		return true
	}
	if un, ok := ToUndefined(value); ok && un.Kind == UndefinedValueInValid && un.GetName() == blueprint.Name {
		return true
	}
	return false
}

// maxMemberVerboseNameLen bounds the dotted path stored on one member. Member
// chains are recursive (this.a.a.a...), and every member used to keep a full
// copy of its ancestor path, so the total cost grew quadratically with chain
// depth. One 397-class archive was enough to hold 23GB of these strings and get
// the scan OOM-killed. The name is display-only — the relationship itself is
// carried by the ObjectKeyPair — so clipping it changes nothing semantic.
const maxMemberVerboseNameLen = 256

// clipMemberVerboseName keeps the head of the path, which is what identifies the
// object, and never splits a rune.
func clipMemberVerboseName(name string) string {
	if len(name) <= maxMemberVerboseNameLen {
		return name
	}
	cut := maxMemberVerboseNameLen
	for cut > 0 && !utf8.RuneStart(name[cut]) {
		cut--
	}
	return name[:cut] + "..."
}

func getMemberVerboseName(obj, key Value) string {
	keyName := GetKeyString(key)
	if utils.IsNil(obj) {
		return clipMemberVerboseName(keyName)
	}
	objName := obj.GetVerboseName()
	if objName == "" {
		if variable := obj.GetLastVariable(); variable != nil {
			objName = variable.GetName()
		}
	}
	if objName == "" {
		if keyName == "" {
			return ""
		}
		return clipMemberVerboseName("." + keyName)
	}
	if keyName == "" {
		return clipMemberVerboseName(objName)
	}
	// keyName already carries the object prefix; comparing without building
	// objName+"." avoids one allocation per member on the hot path.
	if len(keyName) > len(objName) && keyName[len(objName)] == '.' && keyName[:len(objName)] == objName {
		return clipMemberVerboseName(keyName)
	}
	return clipMemberVerboseName(objName + "." + keyName)
}

func setMemberVerboseName(member Value) {
	if !member.IsMember() {
		return
	}
	obj := GetLatestObject(member)
	key := GetLatestKey(member)
	if utils.IsNil(obj) || utils.IsNil(key) {
		return
	}
	text := getMemberVerboseName(obj, key)
	if text == "" || member.GetVerboseName() == text {
		return
	}
	member.SetVerboseName(text)
}

func GetKeyString(key Value) string {
	if utils.IsNil(key) {
		return ""
	}
	text := ""
	if ci, ok := ToConstInst(key); ok {
		text = ci.String()
	}
	if text == "" {
		text = key.GetVerboseName()
	}

	if text == "" {
		rawText := key.GetRange().GetText()
		idx := strings.LastIndex(rawText, ".")
		if idx != -1 {
			text = rawText[idx+1:]
		} else {
			text = rawText
		}
		//if r := key.GetRange(); r != nil && r.SourceCode != nil {
		//	list := strings.Split(*r.SourceCode, ".")
		//	text = list[len(list)-1]
		//}
	}
	return text
}

func (b *FunctionBuilder) CheckMemberCallNilValue(value, key Value, funcName string) Value {
	if utils.IsNil(value) {
		log.Errorf("BUG: %s from nil ssa.Value: %v", funcName, value)
	}
	if utils.IsNil(key) {
		log.Errorf("BUG: %s from nil ssa.Value: %v", funcName, key)
	}
	if utils.IsNil(value) && utils.IsNil(key) {
		log.Error("BUG: ReadMemberCallMethodVariable's value and key is all nil...")
		return b.EmitUndefined("")
	} else if utils.IsNil(value) && !utils.IsNil(key) {
		log.Errorf("BUG:%s's value is nil, key: %v", funcName, key)
		return b.EmitUndefined("")
	} else if !utils.IsNil(value) && utils.IsNil(key) {
		log.Errorf("BUG: %s's key is nil, value: %v", funcName, value)
		return b.EmitUndefined("")
	}
	return nil
}
func getExternLibMemberCall(value, key Value) string {
	if key.GetName() == "" {
		return fmt.Sprintf("%s.%s", value.GetName(), key.String())
	}
	return fmt.Sprintf("%s.%s", value.GetName(), key.GetName())
}
