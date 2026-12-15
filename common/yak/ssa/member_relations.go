package ssa

import (
	"fmt"

	"github.com/yaklang/yaklang/common/utils"
)

func applicationProgramName(prog *Program) string {
	if prog == nil {
		return ""
	}
	if app := prog.GetApplication(); app != nil && app.Name != "" {
		return app.Name
	}
	return prog.Name
}

func (pair MemberPair) KeyString() string {
	return GetKeyString(pair.Key)
}

func (pair ObjectKeyPair) KeyString() string {
	return GetKeyString(pair.Key)
}

func AddObjectKeyPair(member, object, key Value) {
	if utils.IsNil(member) || utils.IsNil(object) || utils.IsNil(key) {
		return
	}
	member.AddObjectKeyPair(object, key)
}

func GetObjectKeyPairs(member Value) []ObjectKeyPair {
	if utils.IsNil(member) {
		return nil
	}
	return member.GetObjectKeyPairs()
}

func GetLatestObjectKeyPair(member Value) (ObjectKeyPair, bool) {
	if !utils.IsNil(member) {
		if value := member.getAnValue(); value != nil {
			return value.latestObjectKeyPair()
		}
	}
	return ObjectKeyPair{}, false
}

func GetLatestObject(member Value) Value {
	pair, ok := GetLatestObjectKeyPair(member)
	if !ok {
		return nil
	}
	return pair.Object
}

func GetLatestKey(member Value) Value {
	if utils.IsNil(member) {
		return nil
	}
	// Fast path: resolve only the newest owner pair's key. GetObjectKeyPairs
	// resolves every pair — each miss is an instruction-cache lookup that can
	// fall through to the database — and allocates a fresh slice, so this
	// constant-time lookup used to scan a member's whole history. It sits on
	// the member-replacement hot path, where it dominated the profile.
	if key := latestObjectKeyDirect(member); !utils.IsNil(key) {
		return key
	}
	pair, ok := GetLatestObjectKeyPair(member)
	if !ok {
		return nil
	}
	return pair.Key
}

func latestObjectKeyDirect(member Value) Value {
	if utils.IsNil(member) {
		return nil
	}
	value := member.getAnValue()
	if value == nil {
		return nil
	}
	pairs := value.snapshotOwnerPairs()
	for index := len(pairs) - 1; index >= 0; index-- {
		pair := pairs[index]
		if pair.key <= 0 {
			continue
		}
		if key, ok := value.resolveLinkedValue(pair.key); ok {
			return key
		}
	}
	return nil
}

func SetObjectKeyPairs(member Value, pairs []ObjectKeyPair) {
	if utils.IsNil(member) {
		return
	}
	var replacement anValue
	for _, pair := range pairs {
		if utils.IsNil(pair.Object) || utils.IsNil(pair.Key) {
			continue
		}
		replacement.appendOwnerPairIDs(pair.Object.GetId(), pair.Key.GetId())
	}
	value := member.getAnValue()
	value.relationsMu.Lock()
	value.owners = replacement.owners
	value.markPersistenceDirty()
	value.relationsMu.Unlock()
}

func SetMemberPairs(object Value, pairs []MemberPair) {
	if utils.IsNil(object) {
		return
	}
	var replacement anValue
	for _, pair := range pairs {
		if utils.IsNil(pair.Key) || utils.IsNil(pair.Member) {
			continue
		}
		replacement.appendMemberPairIDs(pair.Key.GetId(), pair.Member.GetId())
	}
	value := object.getAnValue()
	value.relationsMu.Lock()
	value.members = replacement.members
	value.markPersistenceDirty()
	value.relationsMu.Unlock()
}

// MemberPairCount allows bounded traversals to check fanout before
// resolving any of the key and value records from persistent storage.
func MemberPairCount(object Value) int {
	if !utils.IsNil(object) {
		if v := object.getAnValue(); v != nil {
			return len(v.snapshotMemberPairs())
		}
	}
	return 0
}

func GetMemberPairs(object Value) []MemberPair {
	if utils.IsNil(object) {
		return nil
	}
	return object.GetMemberPairs()
}

func GetMembersByKey(object, key Value) []Value {
	if utils.IsNil(object) || utils.IsNil(key) {
		return nil
	}
	if members := object.GetMembersByExactKey(key); len(members) > 0 {
		return members
	}
	if members := object.GetMembersByKeyString(GetKeyString(key)); len(members) > 0 {
		return members
	}
	return nil
}

func GetLatestMemberByKey(object, key Value) (Value, bool) {
	if utils.IsNil(object) || utils.IsNil(key) {
		return nil, false
	}
	// Newest match only. GetMembersByKey resolves every historical pair and
	// allocates the full list; replacement looks this up several times per pair,
	// so the scan was quadratic in how many members a value had ever had.
	if value := object.getAnValue(); value != nil {
		if member, ok := value.latestMemberByKey(key); ok {
			return member, true
		}
		return nil, false
	}
	members := GetMembersByKey(object, key)
	if len(members) == 0 {
		return nil, false
	}
	return members[0], true
}

func GetLatestMemberByKeyString(object Value, key string) (Value, bool) {
	if utils.IsNil(object) || key == "" {
		return nil, false
	}
	members := object.GetMembersByKeyString(key)
	if len(members) == 0 {
		return nil, false
	}
	return members[0], true
}

func GetLastWinsMemberPairs(object Value) []MemberPair {
	if utils.IsNil(object) {
		return nil
	}
	if makeValue, ok := object.(*Make); ok {
		return makeValue.lastWinsMemberPairs()
	}
	return lastWinsMemberPairs(GetMemberPairs(object))
}

func lastWinsMemberPairs(pairs []MemberPair) []MemberPair {
	if len(pairs) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(pairs))
	ret := make([]MemberPair, 0, len(pairs))
	for index := len(pairs) - 1; index >= 0; index-- {
		pair := pairs[index]
		signature := memberKeySignature(pair.Key)
		if _, ok := seen[signature]; ok {
			continue
		}
		seen[signature] = struct{}{}
		ret = append(ret, pair)
	}
	return ret
}

func memberKeySignature(key Value) string {
	if key == nil {
		return ""
	}
	if lit, ok := ToConstInst(key); ok {
		return "const:" + fmt.Sprint(lit.value)
	}
	return fmt.Sprintf("id:%d", key.GetId())
}

// BindMemberRelation records one object/member relation in both directions
// using a single key identity. The forward and reverse relations describe the
// same relationship, so they must not be built from separately emitted keys
// that merely share a string. Repeating the bind for a relation that already
// exists is a no-op, so a binding phase can be re-run without duplicating it.
func BindMemberRelation(object, member Value, key Value) {
	if utils.IsNil(object) || utils.IsNil(member) || utils.IsNil(key) {
		return
	}
	want := GetKeyString(key)
	if bound, ok := GetLatestMemberByKeyString(object, want); ok && !utils.IsNil(bound) && bound.GetId() == member.GetId() {
		return
	}
	// Reuse the key constant already attached to this object.  A fresh
	// placeholder for every binding produced duplicate Const rows whenever a
	// function builder was recreated after eviction; held mode reused one
	// builder and did not.
	if want != "" {
		for _, pair := range object.GetMemberPairs() {
			if !utils.IsNil(pair.Key) && GetKeyString(pair.Key) == want {
				key = pair.Key
				break
			}
		}
	}
	object.AddMember(key, member)
	member.AddObjectKeyPair(object, key)
}

// BindImportMembers populates one import namespace during the synchronous
// deferred binding pass. ExportValue visits each name once. Snapshot the
// existing names once as well, so an import with N exports does not resolve
// and stringify the growing list of N members for every insertion.
func (b *FunctionBuilder) BindImportMembers(namespace Value, lib *Program, exported func(string) bool) {
	if b == nil || lib == nil || lib.ExportValue == nil || utils.IsNil(namespace) {
		return
	}
	pairs := GetMemberPairs(namespace)
	present := make(map[string]struct{}, len(pairs))
	for _, p := range pairs {
		key, ok := ToConstInst(p.Key)
		if !ok || key.Const == nil {
			present = nil
			break
		}
		name, ok := key.GetRawValue().(string)
		if !ok || name == "" {
			present = nil
			break
		}
		present[name] = struct{}{}
	}
	lib.ExportValue.ForEach(func(name string, member Value) bool {
		if name == "" || (exported != nil && !exported(name)) || utils.IsNil(member) {
			return true
		}
		// Dynamic and mixed keys retain the general name and key-identity rules.
		if present == nil {
			if _, bound := GetLatestMemberByKeyString(namespace, name); !bound {
				BindMemberRelation(namespace, member, b.EmitConstInstPlaceholder(name))
			}
			return true
		}
		if _, exists := present[name]; exists {
			return true
		}
		key := b.EmitConstInstPlaceholder(name)
		if key != nil {
			namespace.AddMember(key, member)
			member.AddObjectKeyPair(namespace, key)
		}
		return true
	})
}
