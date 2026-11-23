// Memory tests: normal Go memory use.

package golang

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

func normalFacts(t *testing.T, file string) *memorytest.Facts {
	t.Helper()
	return memorytest.CollectFacts(memorytest.Parse(t, memorytest.LoadSample(t, file), ssaconfig.GO))
}

func TestNormalHeapAlloc(t *testing.T) {
	facts := normalFacts(t, "normal-heap-alloc.go")

	require.Contains(t, facts.Functions, "runHeapAlloc")
	require.True(t, facts.HasMakeType("node"), "heap struct aggregate missing: %v", facts.Makes)
	require.True(t, facts.HasMakeType("[]number"), "slice aggregate missing: %v", facts.Makes)
	for _, constant := range []string{"value", "next", "4", "8"} {
		require.True(t, facts.HasConst(constant), "constant %s must survive: %v", constant, facts.Consts)
	}
	// TODO(模型): make([]int, 4) keeps Len=0 in the Make instruction. The
	// length constant 4 survives separately, but the array object does not
	// own it, so bounds cannot be proven yet.
}

func TestNormalStackStruct(t *testing.T) {
	facts := normalFacts(t, "normal-stack-struct.go")

	require.True(t, facts.HasMakeType("inner"), "inner aggregate missing: %v", facts.Makes)
	require.True(t, facts.HasMakeType("outer"), "outer aggregate missing: %v", facts.Makes)
	for _, key := range []string{"in", "tag", "a", "b"} {
		require.True(t, facts.HasConst(key), "member %s must survive: %v", key, facts.Consts)
	}
	// TODO(模型): nested field access is a chain of name constants, not a
	// Place{Field} projection with an owner and an offset.
}

func TestNormalSliceBounds(t *testing.T) {
	facts := normalFacts(t, "normal-slice-bounds.go")

	require.True(t, facts.HasMakeType("[]number"), "slice aggregate missing: %v", facts.Makes)
	require.True(t, facts.HasMakeType("[][]number"), "matrix aggregate missing: %v", facts.Makes)
	require.True(t, facts.HasConst("3"), "last index must survive: %v", facts.Consts)
	require.True(t, facts.HasConst("4"), "slice length must survive as a constant: %v", facts.Consts)
	// TODO(模型): the [2][2] shape is a nested slice type. The row count and
	// the row stride are not attached to the aggregate.
}

func TestNormalAliasSlices(t *testing.T) {
	facts := normalFacts(t, "normal-alias-slices.go")

	require.Equal(t, 1, facts.MakeCount("[]number"),
		"both slice headers must resolve to one backing aggregate: %v", facts.Makes)
	require.True(t, facts.HasConst("5"), "stored value must survive: %v", facts.Consts)
	// TODO(模型): the test proves one aggregate, not that first and second
	// share it. There is no points-to query for Go slices yet.
}

func TestNormalPhi(t *testing.T) {
	facts := normalFacts(t, "normal-phi.go")

	require.Equal(t, 1, facts.CallCount("pick"), "cross-function call missing: %v", facts.Calls)
	require.Equal(t, 1, facts.Returns)
	// TODO(模型): the frontend does not emit a Phi for this if/else merge.
	// The chosen pointer is resolved by variable versioning, so the corpus
	// cannot yet assert phi edges or a merged memory state.
	require.Zero(t, facts.PhiCount())
}

func TestNormalEscape(t *testing.T) {
	facts := normalFacts(t, "normal-escape.go")

	require.True(t, facts.HasMakeType("box"), "escaping aggregate missing: %v", facts.Makes)
	require.Equal(t, 1, facts.CallCount("makeBox"), "factory call missing: %v", facts.Calls)
	// TODO(模型): there is no escape analysis. The returned box is visible as
	// a Make and a call result, but its Escape level is not recorded.
}
