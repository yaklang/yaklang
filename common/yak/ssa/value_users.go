package ssa

import (
	"slices"

	"github.com/yaklang/yaklang/common/utils"
)

// has/get user and value
func (n *anValue) HasUsers() bool {
	return len(n.snapshotUserIDs()) != 0
}
func (n *anValue) GetUsers() Users {
	ids := n.snapshotUserIDs()
	if len(ids) == 0 {
		return nil
	}
	return n.GetUsersByIDs(ids)
}

// userSetIndexThreshold is where the membership set pays for itself: below it
// the scan is a few cache lines, above it the list is long enough that a linear
// probe dominates. denseIDSet costs 256 bytes per 16k ids.
const userSetIndexThreshold = 64

// Published prefixes are immutable: append writes beyond their length and
// removal allocates a replacement. Readers can resolve IDs outside the lock
// without copying the full use list on every traversal.
func (n *anValue) snapshotUserIDs() []int64 {
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	return n.userList
}

// for Value
func (n *anValue) AddUser(u User) {
	if n.addUserID(u.GetId()) {
		n.markPersistenceDirty()
	}
}

// addUserID appends id to the use list unless it is already there. It is the
// lock-holding core of AddUser and takes a plain id so the set behaviour is
// testable without building a full value graph.
func (n *anValue) addUserID(id int64) bool {
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	if n.userSet == nil && len(n.userList) >= userSetIndexThreshold {
		n.rebuildUserSetLocked()
	}
	if n.userSet != nil {
		if !n.userSet.add(id) {
			return false
		}
		n.userList = append(n.userList, id)
		return true
	}
	if slices.Index(n.userList, id) != -1 {
		return false
	}
	n.userList = append(n.userList, id)
	return true
}

// rebuildUserSetLocked indexes the ids already in userList. Callers hold
// relationsMu.
func (n *anValue) rebuildUserSetLocked() {
	set := newDenseIDSet()
	for _, id := range n.userList {
		set.add(id)
	}
	n.userSet = set
}

func (n *anValue) RemoveUser(u User) {
	id := u.GetId()
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	if len(n.userList) == 0 {
		return
	}
	if n.userSet != nil {
		if !n.userSet.has(id) {
			return
		}
		n.userSet.remove(id)
	} else if !slices.Contains(n.userList, id) {
		return
	}
	n.userList = utils.RemoveSliceItem(append([]int64(nil), n.userList...), id)
	n.markPersistenceDirty()
}
