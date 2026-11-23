package ssa

import (
	"testing"
	"unsafe"
)

// A yaklang batch holds millions of values at once, so the per-value header is
// a first-order memory cost. Cold state (mask, pointer edges, compact name
// list) lives behind one pointer; keep the hot struct bounded so a new field
// does not silently add megabytes to a run.
func TestAnValueSizeBudget(t *testing.T) {
	const budget = 288
	if size := unsafe.Sizeof(anValue{}); size > budget {
		t.Fatalf("anValue grew to %d bytes, budget is %d; move rarely used fields into anValueCold", size, budget)
	}
}
