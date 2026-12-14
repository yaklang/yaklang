package structrecover

import "testing"

func TestWS4UnionFindIterativeReadOnlyMiss(t *testing.T) {
	uf := newUnionFind()
	// Read-only lookups must not populate u.parent.
	for i := int64(1); i <= 1000; i++ {
		if got := uf.find(i); got != i {
			t.Fatalf("find(%d) = %d, want %d", i, got, i)
		}
	}
	if len(uf.parent) != 0 {
		t.Fatalf("read-only find mutated parent map: len=%d", len(uf.parent))
	}
	// Chain 2000 unions and verify path compression + smallest-root determinism.
	for i := int64(2); i <= 2000; i++ {
		uf.union(i-1, i)
	}
	for i := int64(1); i <= 2000; i++ {
		if got := uf.find(i); got != 1 {
			t.Fatalf("find(%d) = %d, want 1", i, got)
		}
	}
	if uf.parent[2000] != 1 {
		t.Fatalf("expected path compression parent[2000]=1, got %d", uf.parent[2000])
	}
}
