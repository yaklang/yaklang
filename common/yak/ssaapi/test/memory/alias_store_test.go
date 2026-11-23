// AA tests: alias and points-to store behavior.

package memtest

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa/alias"
	"github.com/yaklang/yaklang/common/yak/ssa/memory"
)

func TestAliasStoreAssignPhiAndReference(t *testing.T) {
	objects := memory.NewStore()
	objects.NewObject(1, memory.ObjectHeap, 4, "int")
	objects.NewObject(2, memory.ObjectHeap, 4, "int")
	objects.MarkAlloc(100, 1)
	objects.MarkAlloc(101, 2)

	store := alias.NewStore()
	store.Assign(200, 100)
	store.Phi(300, []int64{200, 101})
	objects.SetReference(400, 300)

	points := store.PointsTo(objects, 400)
	require.Len(t, points, 2)
	require.Contains(t, points, int64(1))
	require.Contains(t, points, int64(2))
}

func TestAliasStoreFieldSensitivity(t *testing.T) {
	objects := memory.NewStore()
	objects.NewObject(1, memory.ObjectAggregate, 16, "Pair")
	store := alias.NewStore()
	store.Member(10, 1, "x", 0, 4, true)
	store.Member(11, 1, "y", 4, 4, true)

	require.Equal(t, alias.NoAlias, store.Alias(objects, 10, 11),
		"different fields of one object must not alias")
}

func TestAliasStoreDistinctObjects(t *testing.T) {
	objects := memory.NewStore()
	objects.NewObject(1, memory.ObjectHeap, 4, "int")
	objects.NewObject(2, memory.ObjectHeap, 4, "int")
	objects.MarkAlloc(100, 1)
	objects.MarkAlloc(101, 2)
	store := alias.NewStore()

	require.Equal(t, alias.NoAlias, store.Alias(objects, 100, 101))
}

func TestAliasStoreUnknownIsMayAlias(t *testing.T) {
	objects := memory.NewStore()
	store := alias.NewStore()

	require.Equal(t, alias.MayAlias, store.Alias(objects, 100, 101),
		"unknown values must not be reported as NoAlias")
	require.True(t, store.MayAlias(objects, 100, 101))
}

func TestAliasStoreIndexes(t *testing.T) {
	objects := memory.NewStore()
	objects.NewObject(1, memory.ObjectAggregate, 16, "[4]int")
	store := alias.NewStore()
	store.Member(10, 1, "", 0, 4, true)
	store.Member(11, 1, "", 8, 4, true)

	require.Equal(t, alias.NoAlias, store.Alias(objects, 10, 11),
		"known disjoint bytes must not alias")
}
