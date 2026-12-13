package ssa

import (
	"slices"

	"github.com/yaklang/yaklang/common/utils"
)

// relationIndexBuildThreshold is the list length at which the linear duplicate
// scans are replaced by a set. Below it a scan of a few ids is cheaper than the
// map allocation, and most values never reach it.
const relationIndexBuildThreshold = 32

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

// UsersWithinLimit resolves a full use list or declines before loading any
// instructions. A truncated list cannot prove that a callback has one target.
func (n *anValue) UsersWithinLimit(limit int) (Users, bool) {
	ids := n.snapshotUserIDs()
	if len(ids) > limit {
		return nil, false
	}
	users := n.GetUsersByIDs(ids)
	return users, len(users) == len(ids)
}

// Published prefixes are immutable: append writes beyond their length and
// removal allocates a replacement. Readers can resolve IDs outside the lock
// without copying the full use list on every traversal.
func (n *anValue) snapshotUserIDs() []int64 {
	n.relationsMu.Lock()
	ids := n.userList
	n.relationsMu.Unlock()
	return ids
}

// for Value
//
//go:noinline
func (n *anValue) AddUser(u User) {
	id := u.GetId()
	n.relationsMu.Lock()
	if n.userSet != nil {
		if _, ok := n.userSet[id]; !ok {
			n.userSet[id] = struct{}{}
			n.userList = append(n.userList, id)
			n.markPersistenceDirty()
		}
		n.relationsMu.Unlock()
		return
	}
	if !slices.Contains(n.userList, id) {
		n.userList = append(n.userList, id)
		n.markPersistenceDirty()
		if len(n.userList) >= relationIndexBuildThreshold {
			n.rebuildUserSetLocked()
		}
	}
	n.relationsMu.Unlock()
}

// rebuildUserSetLocked indexes the current user list. Caller holds relationsMu.
func (n *anValue) rebuildUserSetLocked() {
	n.userSet = make(map[int64]struct{}, len(n.userList))
	for _, id := range n.userList {
		n.userSet[id] = struct{}{}
	}
}

//go:noinline
func (n *anValue) RemoveUser(u User) {
	id := u.GetId()
	n.relationsMu.Lock()
	if n.userSet != nil {
		if _, ok := n.userSet[id]; !ok {
			n.relationsMu.Unlock()
			return
		}
		delete(n.userSet, id)
	} else if len(n.userList) == 0 || !slices.Contains(n.userList, id) {
		n.relationsMu.Unlock()
		return
	}
	n.userList = utils.RemoveSliceItem(append([]int64(nil), n.userList...), id)
	n.markPersistenceDirty()
	n.relationsMu.Unlock()
}
