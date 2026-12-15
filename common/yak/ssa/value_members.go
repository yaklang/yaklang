package ssa

import (
	"fmt"
	"slices"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// Only objects and their members need these lists. Keep the first pair in
// the same allocation as its list, since most lists never get a second pair.
// Both stores and their caches are protected by the value's relationsMu.
type memberRelations struct {
	pairs    []memberPairRecord
	first    [1]memberPairRecord
	resolved *resolvedMemberPairs
}

// Mutations can make consecutive writes identical. Match the insertion
// and reload semantics without dropping a write that follows another
// value, or mutating any previously published snapshot. The caller holds
// relationsMu and owns the replacement slice.
func (m *memberRelations) replacePairs(next []memberPairRecord) {
	m.pairs = slices.Compact(next)
	m.resolved = nil
}

type ownerRelations struct {
	pairs []ownerPairRecord
	first [1]ownerPairRecord
	index map[ownerPairRecord]struct{}
}

type resolvedMemberPairs struct {
	source []memberPairRecord
	latest []MemberPair
}

// Published relation prefixes are immutable. Readers resolve IDs after releasing
// the value lock; replacing or removing relations must allocate a new slice.
func (n *anValue) snapshotMemberPairs() []memberPairRecord {
	n = n.relationOwner(false)
	if n == nil {
		return nil
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	if n.members == nil {
		return nil
	}
	return n.members.pairs
}

func (n *anValue) snapshotOwnerPairs() []ownerPairRecord {
	n = n.relationOwner(false)
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	if n.owners == nil {
		return nil
	}
	return n.owners.pairs
}

func (n *anValue) appendMemberPairIDs(keyID, memberID int64) {
	n = n.relationOwner(true)
	if keyID <= 0 || memberID <= 0 {
		return
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	pair := memberPairRecord{key: keyID, member: memberID}
	if n.members == nil {
		n.members = new(memberRelations)
		n.members.pairs = n.members.first[:0]
	}
	m := n.members
	if len(m.pairs) > 0 && m.pairs[len(m.pairs)-1] == pair {
		return
	}
	m.pairs = append(m.pairs, pair)
	m.resolved = nil
	n.markPersistenceDirty()
}

func (n *anValue) appendOwnerPairIDs(objectID, keyID int64) {
	n = n.relationOwner(true)
	if objectID <= 0 || keyID <= 0 {
		return
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	pair := ownerPairRecord{object: objectID, key: keyID}
	if n.owners == nil {
		n.owners = new(ownerRelations)
		n.owners.pairs = n.owners.first[:0]
	}
	owners := n.owners
	if len(owners.pairs) > 0 && owners.pairs[len(owners.pairs)-1] == pair {
		return
	}
	if owners.index != nil {
		if _, ok := owners.index[pair]; ok {
			return
		}
		owners.index[pair] = struct{}{}
	} else if slices.Contains(owners.pairs, pair) {
		return
	}
	owners.pairs = append(owners.pairs, pair)
	if owners.index == nil && len(owners.pairs) >= relationIndexBuildThreshold {
		owners.index = make(map[ownerPairRecord]struct{}, len(owners.pairs))
		for _, p := range owners.pairs {
			owners.index[p] = struct{}{}
		}
	}
	n.markPersistenceDirty()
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

// A key's use by an object is separate from the object's ordinary IR
// operands. A replacement must update both directions of that relation.
func (n *anValue) rebindKey(from, to int64) bool {
	n = n.relationOwner(true)
	if n == nil {
		return false
	}
	n.relationsMu.Lock()
	if n.members == nil {
		n.relationsMu.Unlock()
		return false
	}
	var next []memberPairRecord
	for i, pair := range n.members.pairs {
		if pair.key != from {
			continue
		}
		if next == nil {
			next = slices.Clone(n.members.pairs)
		}
		next[i].key = to
	}
	if next != nil {
		n.members.replacePairs(next)
		next = n.members.pairs
		n.markPersistenceDirty()
	}
	n.relationsMu.Unlock()
	if next == nil {
		return false
	}
	for _, pair := range next {
		if pair.key != to {
			continue
		}
		if member, ok := n.GetValueById(pair.member); ok {
			member.getAnValue().rewriteOwner(n.GetId(), from, to)
		}
	}
	return true
}

// Removing a folded object must also unlink its reverse references, even
// for older writes hidden by a later write to the same property.
func (n *anValue) rewriteOwner(object, oldKey, newKey int64) {
	n = n.relationOwner(true)
	if n == nil {
		return
	}
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	if n.owners == nil {
		return
	}
	match := func(p ownerPairRecord) bool { return p.object == object && (oldKey == 0 || p.key == oldKey) }
	if !slices.ContainsFunc(n.owners.pairs, match) {
		return
	}
	var next anValue
	for _, pair := range n.owners.pairs {
		if match(pair) {
			if newKey == 0 {
				continue
			}
			pair.key = newKey
		}
		next.appendOwnerPairIDs(pair.object, pair.key)
	}
	n.owners = next.owners
	n.markPersistenceDirty()
}

func (n *anValue) rewriteMember(id, replacement int64) {
	n = n.relationOwner(true)
	if n == nil {
		return
	}
	n.relationsMu.Lock()
	var removed map[int64]bool
	defer func() { n.relationsMu.Unlock(); n.detachUnusedKeys(removed) }()
	if n.members == nil {
		return
	}
	matches := func(p memberPairRecord) bool { return p.member == id }
	if !slices.ContainsFunc(n.members.pairs, matches) {
		return
	}
	next := slices.Clone(n.members.pairs)
	if replacement == 0 {
		removed = make(map[int64]bool)
		for _, p := range next {
			if matches(p) {
				removed[p.key] = true
			}
		}
		next = slices.DeleteFunc(next, matches)
		for _, p := range next {
			delete(removed, p.key)
		}
	} else {
		for i, pair := range next {
			if matches(pair) {
				next[i].member = replacement
			}
		}
	}
	n.members.replacePairs(next)
	n.markPersistenceDirty()
}

func unlinkMemberUses(v Value, pairs []memberPairRecord) {
	id := v.GetId()
	user, _ := v.(User)
	for _, pair := range pairs {
		if user != nil {
			if key, ok := v.GetValueById(pair.key); ok {
				key.RemoveUser(user)
			}
		}
		if m, ok := v.GetValueById(pair.member); ok {
			m.getAnValue().rewriteOwner(id, 0, 0)
		}
	}
}

func (n *anValue) DeleteMember(k Value) {
	n = n.relationOwner(true)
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

	if n.members == nil {
		n.relationsMu.Unlock()
		return
	}
	next := slices.DeleteFunc(slices.Clone(n.members.pairs), func(pair memberPairRecord) bool {
		return remove[pair.key]
	})
	n.members.replacePairs(next)
	n.markPersistenceDirty()
	n.relationsMu.Unlock()

	n.detachUnusedKeys(remove)
}

func (n *anValue) detachUnusedKeys(remove map[int64]bool) {
	if len(remove) == 0 {
		return
	}
	// A removed key can also be used as an ordinary operand by the same
	// instruction. Keep the use in that case until the operand goes away.
	if user, ok := n.GetUsersByID(n.GetId()); ok {
		if user.HasValues() {
			for _, operand := range user.GetValues() {
				delete(remove, operand.GetId())
			}
		}
		for id := range remove {
			if key, ok := n.GetValueById(id); ok {
				key.RemoveUser(user)
			}
		}
	}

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
	obj, key = liveOperand(obj), liveOperand(key)
	n.appendOwnerPairIDs(obj.GetId(), key.GetId())
	rememberFoldMetadata(key, n.GetId())
	rememberFoldMetadata(obj, n.GetId())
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
		lit, ok := unwrapConstKey(keyVal)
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
		lit, ok := unwrapConstKey(keyVal)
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
	if n.members == nil || len(n.members.pairs) == 0 {
		n.relationsMu.Unlock()
		return nil
	}
	source, cached := n.members.pairs, n.members.resolved
	n.relationsMu.Unlock()
	if cached != nil && len(cached.source) == len(source) && &cached.source[0] == &source[0] {
		return slices.Clone(cached.latest)
	}

	// Published relation prefixes are immutable. The pointer and length
	// identify the exact prefix, even if another caller replaces a relation
	// while the database reads are in progress.
	latest := lastWinsMemberPairs(n.resolveMemberPairs(source))
	n.relationsMu.Lock()
	if m := n.members; m != nil && len(m.pairs) == len(source) && &m.pairs[0] == &source[0] {
		m.resolved = &resolvedMemberPairs{source: source, latest: slices.Clone(latest)}
	}
	n.relationsMu.Unlock()
	return latest
}
