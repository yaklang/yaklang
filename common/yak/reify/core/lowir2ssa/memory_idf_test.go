package lowir2ssa

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// A function with no dominance frontier joins returns an empty, writable map.
// planMemoryJoins adds back-edge blocks to the frontier; a nil map panicked on
// real Objective-C functions with register-written loop bodies.
func TestMemoryIDFReturnsWritableEmptyMap(t *testing.T) {
	conv := &converter{idf: &idfTree{}}
	frontier := conv.computeMemoryIDF([]core.BlockID{1})
	if frontier == nil {
		t.Fatal("memory IDF returned nil for a CFG without joins")
	}
	frontier[1] = true
	if !frontier[1] {
		t.Fatal("memory IDF map is not writable")
	}
}
