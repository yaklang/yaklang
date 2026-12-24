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

// UserIDs returns the immutable published snapshot of a value's direct user
// instruction IDs. Callers that only classify callers by ID avoid resolving
// every user object, which is expensive for widely used constants.
func UserIDs(value Value) []int64 {
	if utils.IsNil(value) {
		return nil
	}
	n := value.getAnValue()
	if n == nil {
		return nil
	}
	return n.snapshotUserIDs()
}

// HasUserID checks one use in the value's own instruction store. Avoid
// resolving the whole list for each call consuming the same receiver.
func HasUserID(value Value, id int64) bool {
	if utils.IsNil(value) || id <= 0 {
		return false
	}
	n := value.getAnValue()
	if n == nil {
		return false
	}
	n = n.relationOwner(false)
	n.relationsMu.Lock()
	defer n.relationsMu.Unlock()
	if n.userSet != nil {
		_, ok := n.userSet[id]
		return ok
	}
	return slices.Contains(n.userList, id)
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
	n = n.relationOwner(false)
	n.relationsMu.Lock()
	ids := n.userList
	n.relationsMu.Unlock()
	return ids
}

// for Value
//
//go:noinline
func (n *anValue) AddUser(u User) {
	n = n.relationOwner(true)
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

// BatchRemoveUsersEnabled toggles PERF-06 single-pass batch user removal in
// ReplaceValue. Keep exposed so benchmarks and rollback checks can compare
// batch removal against the historical per-user loop.
var BatchRemoveUsersEnabled = true

//go:noinline
func (n *anValue) RemoveUser(u User) {
	n = n.relationOwner(true)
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

// RemoveUsersByID removes a batch of user IDs in a single copy, preserving the
// immutability of any previously published snapshotUserIDs() slice.
func (n *anValue) RemoveUsersByID(ids []int64) {
	if n == nil || len(ids) == 0 {
		return
	}
	// Prepare the removal set outside relationsMu so lock hold time stays minimal.
	removeSet := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id > 0 {
			removeSet[id] = struct{}{}
		}
	}
	if len(removeSet) == 0 {
		return
	}

	n = n.relationOwner(true)
	n.relationsMu.Lock()
	if len(n.userList) == 0 {
		n.relationsMu.Unlock()
		return
	}
	removed := 0
	for _, existing := range n.userList {
		if _, drop := removeSet[existing]; drop {
			removed++
		}
	}
	if removed == 0 {
		n.relationsMu.Unlock()
		return
	}
	remaining := len(n.userList) - removed
	var next []int64
	if remaining > 0 {
		next = make([]int64, 0, remaining)
		for _, existing := range n.userList {
			if _, drop := removeSet[existing]; !drop {
				next = append(next, existing)
			}
		}
	}
	n.userList = next
	if len(next) < relationIndexBuildThreshold {
		n.userSet = nil
	} else if n.userSet != nil {
		for id := range removeSet {
			delete(n.userSet, id)
		}
	} else {
		n.rebuildUserSetLocked()
	}
	n.markPersistenceDirty()
	n.relationsMu.Unlock()
}

// UserCount reads the current number of direct uses without materializing
// the instructions, even for a value with many users.
func UserCount(value Value) int {
	if utils.IsNil(value) {
		return 0
	}
	n := value.getAnValue()
	if n == nil {
		return 0
	}
	return len(n.snapshotUserIDs())
}
