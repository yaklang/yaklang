package ssa

import (
	"fmt"
	"slices"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

type resolvedMemberPairs struct {
	source []memberPairRecord
	latest []MemberPair
}

// Published relation prefixes are immutable. Readers resolve IDs after releasing
// the value lock; replacing or removing relations must allocate a new slice.
func (n *anValue) snapshotMemberPairs() []memberPairRecord {
	if n == nil {
		return nil
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	return n.memberPairs
}

func (n *anValue) snapshotOwnerPairs() []ownerPairRecord {
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	return n.ownerPairs
}

func (n *anValue) appendMemberPairIDs(keyID, memberID int64) {
	if keyID <= 0 || memberID <= 0 {
		return
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	pair := memberPairRecord{key: keyID, member: memberID}
	if len(n.memberPairs) > 0 && n.memberPairs[len(n.memberPairs)-1] == pair {
		return
	}
	n.memberPairs = append(n.memberPairs, pair)
	n.markPersistenceDirty()
}

func (n *anValue) appendOwnerPairIDs(objectID, keyID int64) {
	if objectID <= 0 || keyID <= 0 {
		return
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	pair := ownerPairRecord{object: objectID, key: keyID}
	if len(n.ownerPairs) > 0 && n.ownerPairs[len(n.ownerPairs)-1] == pair {
		return
	}
	if n.ownerPairSet != nil {
		if _, ok := n.ownerPairSet[pair]; ok {
			return
		}
		n.ownerPairSet[pair] = struct{}{}
		n.ownerPairs = append(n.ownerPairs, pair)
		n.markPersistenceDirty()
		return
	}
	for _, existed := range n.ownerPairs {
		if existed == pair {
			return
		}
	}
	n.ownerPairs = append(n.ownerPairs, pair)
	n.markPersistenceDirty()
	if len(n.ownerPairs) >= relationIndexBuildThreshold {
		n.rebuildOwnerPairSetLocked()
	}
}

// rebuildOwnerPairSetLocked indexes the current owner pairs. Caller holds relationsMu.
func (n *anValue) rebuildOwnerPairSetLocked() {
	n.ownerPairSet = make(map[ownerPairRecord]struct{}, len(n.ownerPairs))
	for _, pair := range n.ownerPairs {
		n.ownerPairSet[pair] = struct{}{}
	}
}

func (n *anValue) memberPairMatchesKey(pair memberPairRecord, key Value) bool {
	if key == nil {
		return false
	}
	if pair.key == key.GetId() {
		return true
	}
	if key.GetOpcode() != SSAOpcodeConstInst {
		return false
	}
	pairKey, ok := n.GetValueById(pair.key)
	if !ok {
		return false
	}
	return sameConstKeyValue(pairKey, key)
}

func (n *anValue) IsMember() bool {
	return len(n.snapshotOwnerPairs()) > 0
}

func (n *anValue) IsObject() bool {
	return len(n.snapshotMemberPairs()) > 0
}

//go:noinline
func (n *anValue) AddMember(k, v Value) {
	if k == nil || v == nil {
		return
	}
	n.appendMemberPairIDs(k.GetId(), v.GetId())
}

func (n *anValue) DeleteMember(k Value) {
	if k == nil {
		return
	}
	// Resolve keys outside the relation lock: resolution may load IR and
	// traverse another value. Remove the observed matching keys atomically.
	remove := make(map[int64]bool)
	for _, pair := range n.snapshotMemberPairs() {
		if n.memberPairMatchesKey(pair, k) {
			remove[pair.key] = true
		}
	}
	if len(remove) == 0 {
		return
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	n.memberPairs = slices.DeleteFunc(slices.Clone(n.memberPairs), func(pair memberPairRecord) bool {
		return remove[pair.key]
	})
	n.markPersistenceDirty()
}

func sameConstKeyValue(lhs, rhs Value) bool {
	if lhs == nil || rhs == nil {
		return false
	}
	leftConst, leftOK := ToConstInst(lhs)
	rightConst, rightOK := ToConstInst(rhs)
	if !leftOK || !rightOK {
		return false
	}
	return fmt.Sprint(leftConst.value) == fmt.Sprint(rightConst.value)
}

//go:noinline
func (n *anValue) AddObjectKeyPair(obj, key Value) {
	if obj == nil || key == nil {
		return
	}
	n.appendOwnerPairIDs(obj.GetId(), key.GetId())
}

func (n *anValue) resolveLinkedValue(id int64) (Value, bool) {
	if id <= 0 {
		return nil, false
	}
	if val, ok := n.GetValueById(id); ok {
		return val, true
	}
	prog := n.GetProgram()
	if prog == nil {
		return nil, false
	}
	// A missing memory-mode ID cannot be recovered from a database. Apart
	// from unnecessary I/O, consulting the global DB can resolve an unrelated
	// program's instruction and start database initialization in a body worker.
	if prog.DatabaseKind == ProgramCacheMemory {
		return nil, false
	}
	// Pre-handler and other spill-disabled phases keep every live instruction
	// in memory. A miss is a deleted id still sitting in a member-pair slice,
	// not a row in the database. Looking it up anyway was about half of all
	// queries during member replacement, and every one of them missed.
	if cache := n.getProgramCache(); cache != nil && cache.IsInstructionSpillDisabled() {
		return nil, false
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	progName := applicationProgramName(prog)
	if progName != "" {
		ir := ssadb.GetIrCodeByIdFast(prog.databaseDB(), progName, id)
		if ir != nil && ir.Opcode == int64(SSAOpcodeConstInst) && ir.String != "" {
			return NewConst(ir.String), true
		}
	}
	cache := n.getProgramCache()
	if cache != nil {
		if loaded := cache.GetInstruction(id); loaded != nil {
			if val, ok := ToValue(loaded); ok {
				return val, true
			}
		}
	}
	if progName != "" {
		if inst, err := NewLazyInstruction(app, id); err == nil && inst != nil {
			if val, ok := ToValue(inst); ok {
				return val, true
			}
		}
	}
	return nil, false
}

func (n *anValue) latestObjectKeyPair() (ObjectKeyPair, bool) {
	pairs := n.snapshotOwnerPairs()
	for index := len(pairs) - 1; index >= 0; index-- {
		pair := pairs[index]
		object, ok := n.resolveLinkedValue(pair.object)
		if !ok {
			continue
		}
		if key, ok := n.resolveLinkedValue(pair.key); ok {
			return ObjectKeyPair{Object: object, Key: key}, true
		}
	}
	return ObjectKeyPair{}, false
}

func (n *anValue) GetObjectKeyPairs() []ObjectKeyPair {
	pairs := n.snapshotOwnerPairs()
	ret := make([]ObjectKeyPair, 0, len(pairs))
	for _, pair := range pairs {
		if pair.object <= 0 || pair.key <= 0 {
			continue
		}
		obj, ok1 := n.resolveLinkedValue(pair.object)
		key, ok2 := n.resolveLinkedValue(pair.key)
		if !ok1 || !ok2 {
			continue
		}
		ret = append(ret, ObjectKeyPair{Object: obj, Key: key})
	}
	return ret
}

func (n *anValue) GetMembersByExactKey(key Value) []Value {
	if key == nil {
		return nil
	}
	pairs := n.snapshotMemberPairs()
	ret := make([]Value, 0)
	for index := len(pairs) - 1; index >= 0; index-- {
		pair := pairs[index]
		if !n.memberPairMatchesKey(pair, key) {
			continue
		}
		member, ok := n.resolveLinkedValue(pair.member)
		if ok {
			ret = append(ret, member)
		}
	}
	return ret
}

// latestMemberByKey is GetMembersByExactKey then GetMembersByKeyString, but it
// stops at the newest live member instead of resolving the whole history.
func (n *anValue) latestMemberByKey(key Value) (Value, bool) {
	if n == nil || key == nil {
		return nil, false
	}
	pairs := n.snapshotMemberPairs()
	for index := len(pairs) - 1; index >= 0; index-- {
		pair := pairs[index]
		if pair.member <= 0 || !n.memberPairMatchesKey(pair, key) {
			continue
		}
		if member, ok := n.resolveLinkedValue(pair.member); ok {
			return member, true
		}
	}
	want := GetKeyString(key)
	if want == "" {
		return nil, false
	}
	for index := len(pairs) - 1; index >= 0; index-- {
		pair := pairs[index]
		if pair.key <= 0 || pair.member <= 0 {
			continue
		}
		keyVal, ok := n.resolveLinkedValue(pair.key)
		if !ok {
			continue
		}
		lit, ok := ToConstInst(keyVal)
		if !ok || fmt.Sprint(lit.value) != want {
			continue
		}
		if member, ok := n.resolveLinkedValue(pair.member); ok {
			return member, true
		}
	}
	return nil, false
}

//go:noinline
func (n *anValue) GetMembersByKeyString(key string) []Value {
	if key == "" {
		return nil
	}
	pairs := n.snapshotMemberPairs()
	ret := make([]Value, 0)
	for index := len(pairs) - 1; index >= 0; index-- {
		pair := pairs[index]
		keyVal, ok := n.resolveLinkedValue(pair.key)
		if !ok {
			continue
		}
		lit, ok := ToConstInst(keyVal)
		if !ok || fmt.Sprint(lit.value) != key {
			continue
		}
		if member, ok := n.resolveLinkedValue(pair.member); ok {
			ret = append(ret, member)
		}
	}
	return ret
}

func (n *anValue) GetMemberPairs() []MemberPair {
	return n.resolveMemberPairs(n.snapshotMemberPairs())
}

func (n *anValue) resolveMemberPairs(pairs []memberPairRecord) []MemberPair {
	if cache := n.getProgramCache(); cache != nil && cache.instructions != nil &&
		cache.instructions.reader != nil && len(pairs) >= 4 {
		ids := make([]int64, 0, 2*len(pairs))
		for _, pair := range pairs {
			ids = append(ids, pair.key, pair.member)
		}
		cache.instructions.preloadReadRows(ids)
	}
	ret := make([]MemberPair, 0, len(pairs))
	for _, pair := range pairs {
		key, ok1 := n.resolveLinkedValue(pair.key)
		member, ok2 := n.resolveLinkedValue(pair.member)
		if !ok1 || !ok2 {
			continue
		}
		ret = append(ret, MemberPair{Key: key, Member: member})
	}
	return ret
}

func (n *anValue) lastWinsMemberPairs() []MemberPair {
	if prog := n.GetProgram(); prog == nil || prog.DatabaseKind != ProgramCacheDBRead {
		return lastWinsMemberPairs(n.GetMemberPairs())
	}
	n.relationsMu.Lock()
	source, cached := n.memberPairs, n.readMembers
	n.relationsMu.Unlock()
	if len(source) == 0 {
		return nil
	}
	if cached != nil && len(cached.source) == len(source) && &cached.source[0] == &source[0] {
		return slices.Clone(cached.latest)
	}

	// Published relation prefixes are immutable. The pointer and length
	// identify the exact prefix, even if another caller replaces a relation
	// while the database reads are in progress.
	latest := lastWinsMemberPairs(n.resolveMemberPairs(source))
	n.relationsMu.Lock()
	if len(n.memberPairs) == len(source) && &n.memberPairs[0] == &source[0] {
		n.readMembers = &resolvedMemberPairs{source: source, latest: slices.Clone(latest)}
	}
	n.relationsMu.Unlock()
	return latest
}
