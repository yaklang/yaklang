package ssa

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A shared value can collect millions of users. Before the membership set this
// path was quadratic: the yaklang compile profile spent 94% of its samples in
// slices.Index over userList. 200k distinct users finish in well under a second
// with the set and never finish in a test timeout without it.
func TestAddUserIDStaysLinearPastThreshold(t *testing.T) {
	v := &anValue{}
	const n = 200_000

	started := time.Now()
	for id := int64(1); id <= n; id++ {
		require.True(t, v.addUserID(id), "id %d must be new", id)
	}
	elapsed := time.Since(started)
	t.Logf("added %d users in %s", n, elapsed)
	require.Equal(t, n, len(v.userList))
	require.NotNil(t, v.userSet, "the set must take over past the threshold")
	require.Less(t, elapsed, 5*time.Second, "membership lookup must not be quadratic")

	// Re-adding never grows the list, which is what keeps the persisted use
	// list free of duplicates.
	for id := int64(1); id <= 100; id++ {
		require.False(t, v.addUserID(id), "id %d must be a duplicate", id)
	}
	require.Equal(t, n, len(v.userList))
}

func TestRemoveUserKeepsMemberShipSetInSync(t *testing.T) {
	v := &anValue{}
	for id := int64(1); id <= userSetIndexThreshold*3; id++ {
		require.True(t, v.addUserID(id))
	}
	require.NotNil(t, v.userSet)

	v.relationsMu.Lock()
	v.userSet.remove(7)
	v.userList = removeInt64(v.userList, 7)
	v.relationsMu.Unlock()

	require.True(t, v.addUserID(7), "a removed id must be addable again")
	require.False(t, v.addUserID(7), "and deduped right after")

	// Rebuild on restore must agree with the list contents.
	v.relationsMu.Lock()
	v.userSet = nil
	v.rebuildUserSetLocked()
	set := v.userSet
	v.relationsMu.Unlock()
	require.NotNil(t, set)
	for _, id := range v.userList {
		require.True(t, set.has(id), fmt.Sprintf("id %d", id))
	}
}

func removeInt64(list []int64, id int64) []int64 {
	out := list[:0]
	for _, v := range list {
		if v != id {
			out = append(out, v)
		}
	}
	return out
}
