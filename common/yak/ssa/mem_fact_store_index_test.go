package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func memTestOp(site, kind, ordinal, target, fn int64) ssadb.IrMemOp {
	return ssadb.IrMemOp{
		SiteID:     site,
		OpKind:     kind,
		ArgOrdinal: ordinal,
		TargetID:   target,
		FuncID:     fn,
	}
}

// A conversion records memory operations while it repeatedly queries the
// secondary indexes. Each query must not rebuild every index from the full
// fact set; that turns one function's conversion into quadratic work.
func TestMemFactStoreIndexesUpdateWithoutRebuild(t *testing.T) {
	store := newMemFactStore(ProgramCacheMemory, "mem-index-incremental", nil)
	store.RecordOp(memTestOp(10, int64(ssadb.MemOpLoad), 0, 100, 1))
	require.Len(t, store.OpsBySite(10), 1)
	builds := store.memIndexRebuilds
	require.EqualValues(t, 1, builds)

	expectedByFunc := map[int64]int{1: 1}
	for i := int64(0); i < 64; i++ {
		fn := 1 + i%4
		store.RecordOp(memTestOp(100+i, int64(ssadb.MemOpLoad), 0, 1000+i, fn))
		expectedByFunc[fn]++
		require.Len(t, store.OpsBySite(100+i), 1)
		require.Len(t, store.OpsByTarget(1000+i), 1)
	}
	for fn, want := range expectedByFunc {
		require.Len(t, store.OpsByFunc(fn), want)
	}
	require.EqualValues(t, builds, store.memIndexRebuilds,
		"index queries must reuse incrementally maintained indexes")
}

func TestMemFactStoreIncrementalIndexesKeepOrderAndUpdates(t *testing.T) {
	store := newMemFactStore(ProgramCacheMemory, "mem-index-order", nil)
	// Build the indexes once so every later record takes the incremental path.
	require.Empty(t, store.OpsBySite(1))

	store.RecordOp(memTestOp(7, int64(ssadb.MemOpStore), 2, 70, 3))
	store.RecordOp(memTestOp(7, int64(ssadb.MemOpLoad), 1, 71, 3))
	store.RecordOp(memTestOp(7, int64(ssadb.MemOpLoad), 0, 72, 3))

	ops := store.OpsBySite(7)
	require.Len(t, ops, 3)
	for i := 1; i < len(ops); i++ {
		prev, cur := ops[i-1], ops[i]
		ordered := prev.OpKind < cur.OpKind ||
			(prev.OpKind == cur.OpKind && prev.ArgOrdinal <= cur.ArgOrdinal)
		require.Truef(t, ordered, "OpsBySite must stay ordered by (kind, ordinal): %v then %v", prev, cur)
	}

	// Re-recording one key replaces the row and moves it between target and
	// function buckets instead of leaving a stale pointer behind.
	store.RecordOp(memTestOp(7, int64(ssadb.MemOpLoad), 0, 99, 4))
	require.Empty(t, store.OpsByTarget(72))
	require.Len(t, store.OpsByTarget(99), 1)
	require.Len(t, store.OpsByFunc(3), 2)
	require.Len(t, store.OpsByFunc(4), 1)
	require.Len(t, store.OpsBySite(7), 3)

	store.RecordAliasEdge(ssadb.IrAliasEdge{
		DstID: 50, SrcID: 60, EdgeKind: int64(ssadb.AliasEdgePtrOffset), ConstOffset: 8, FuncID: 1,
	})
	store.RecordAliasEdge(ssadb.IrAliasEdge{
		DstID: 50, SrcID: 55, EdgeKind: int64(ssadb.AliasEdgePtrOffset), ConstOffset: 4, FuncID: 1,
	})
	edges := store.AliasEdgesByDst(50)
	require.Len(t, edges, 2)
	require.EqualValues(t, 55, edges[0].SrcID, "AliasEdgesByDst must stay ordered by (src, offset)")
	require.EqualValues(t, 60, edges[1].SrcID)

	store.RecordAliasEdge(ssadb.IrAliasEdge{
		DstID: 50, SrcID: 60, EdgeKind: int64(ssadb.AliasEdgePtrOffset), ConstOffset: 8, FuncID: 2,
	})
	require.Len(t, store.AliasEdgesByDst(50), 2)
	require.Len(t, store.AliasEdgesBySrc(60), 1)
	require.Len(t, store.AliasEdgesByFunc(1), 1)
	require.Len(t, store.AliasEdgesByFunc(2), 1)

	require.EqualValues(t, 1, store.memIndexRebuilds)
}

// ForEachOpByFunc must walk the function bucket in place. Converting a whole
// image calls it once per function, so copying every op turns into gigabytes
// of garbage; the callback must also be able to stop at the first match.
func TestMemFactStoreForEachOpByFuncVisitsInPlace(t *testing.T) {
	store := newMemFactStore(ProgramCacheMemory, "mem-index-foreach", nil)
	store.RecordOp(memTestOp(20, int64(ssadb.MemOpLoad), 0, 200, 7))
	store.RecordOp(memTestOp(21, int64(ssadb.MemOpStore), 0, 201, 7))
	store.RecordOp(memTestOp(22, int64(ssadb.MemOpLoad), 0, 202, 8))

	seen := make(map[int64]bool)
	store.ForEachOpByFunc(7, func(op *ssadb.IrMemOp) bool {
		seen[op.SiteID] = true
		return true
	})
	require.Equal(t, map[int64]bool{20: true, 21: true}, seen)

	visited := 0
	store.ForEachOpByFunc(7, func(op *ssadb.IrMemOp) bool {
		visited++
		return false
	})
	require.Equal(t, 1, visited, "returning false must stop the walk")

	store.ForEachOpByFunc(9, func(op *ssadb.IrMemOp) bool {
		t.Fatalf("unexpected op for unknown function: %+v", op)
		return true
	})
}

func TestMemFactStoreLateIndexesSeeReplacements(t *testing.T) {
	store := newMemFactStore(ProgramCacheMemory, "late-index", nil)
	edge := ssadb.IrAliasEdge{DstID: 20, SrcID: 30, EdgeKind: int64(ssadb.AliasEdgePtrOffset), FuncID: 1}
	store.RecordAliasEdge(edge)
	kind := int64(ssadb.MemOpLoad)
	store.RecordOp(memTestOp(20, kind, 0, 50, 1))
	require.Len(t, store.OpsByFunc(1), 1)
	// A site or function lookup during conversion should not materialize
	// the analysis indexes.
	require.Nil(t, store.edgesByDst)
	require.Nil(t, store.opsByKind)
	require.Nil(t, store.opsByTarget)
	store.RecordOp(memTestOp(20, kind, 0, 60, 2))
	store.RecordOp(memTestOp(10, kind, 0, 60, 2))
	edge.FuncID = 2
	store.RecordAliasEdge(edge)
	require.Empty(t, store.AliasEdgesByFunc(1))
	require.Len(t, store.AliasEdgesByFunc(2), 1)
	require.Empty(t, store.OpsByTarget(50))
	ops := store.OpsByTarget(60)
	require.Len(t, ops, 2)
	require.EqualValues(t, 10, ops[0].SiteID)
	require.EqualValues(t, 20, ops[1].SiteID)
	require.Len(t, store.OpsByKinds(ssadb.MemOpLoad), 2)
	require.Empty(t, store.OpsByFunc(1))
	require.Len(t, store.OpsByFunc(2), 2)
	store.RecordOp(memTestOp(10, kind, 0, 70, 3))
	require.Len(t, store.OpsByTarget(60), 1)
	require.Len(t, store.OpsByTarget(70), 1)
	require.Len(t, store.OpsByKinds(ssadb.MemOpLoad), 2)
}

func TestMemFactStoreIndependentFirstLookup(t *testing.T) {
	store := newMemFactStore(ProgramCacheMemory, "edges-first", nil)
	store.RecordAliasEdge(ssadb.IrAliasEdge{DstID: 20, SrcID: 30, EdgeKind: int64(ssadb.AliasEdgePtrOffset)})
	require.Len(t, store.AliasEdgesBySrc(30), 1)
	store.RecordOp(memTestOp(1, int64(ssadb.MemOpLoad), 0, 50, 1))
	require.Len(t, store.OpsByKinds(ssadb.MemOpLoad), 1)
	store.RecordOp(memTestOp(1, int64(ssadb.MemOpLoad), 0, 51, 2))
	require.Empty(t, store.OpsByFunc(1))
	require.Empty(t, store.OpsByTarget(50))
	require.Len(t, store.OpsByTarget(51), 1)
	require.Len(t, store.OpsBySite(1), 1)
}
