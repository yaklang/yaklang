// Memory tests: normal Java memory use.

package java

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

func javaFacts(t *testing.T, file string) *memorytest.Facts {
	t.Helper()
	return memorytest.CollectFacts(memorytest.Parse(t, memorytest.LoadSample(t, file), ssaconfig.JAVA))
}

func TestNormalHeapObject(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-heap-object.java")
	facts := memorytest.CollectFacts(memorytest.Parse(t, code, ssaconfig.JAVA))

	require.True(t, facts.HasMakeType("ClassBluePrint: Node"), "object aggregate missing: %v", facts.Makes)
	require.Equal(t, 2, facts.CallTextCount("<Node-constructor>"), "two object constructions expected: %v", facts.Calls)
	require.True(t, facts.HasCallText("<Node-constructor>"))
	require.True(t, facts.HasConst("value"), "field name must survive: %v", facts.Consts)
	require.True(t, facts.HasConst("next"), "field name must survive: %v", facts.Consts)
	require.Zero(t, memorytest.Query(t, code, `*<uninitializedRead()> as $u`, ssaconfig.JAVA).GetValues("u").Len())
	// TODO(模型): value and next are name constants. The two Node objects are
	// not linked by a field edge, so head.next.value is not resolved as a
	// two-level projection.
}

func TestNormalArrayBounds(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-array-bounds.java")
	facts := memorytest.CollectFacts(memorytest.Parse(t, code, ssaconfig.JAVA))

	require.True(t, facts.HasMakeType("[]number"), "array aggregate missing: %v", facts.Makes)
	require.True(t, facts.HasMakeType("[][]number"), "matrix aggregate missing: %v", facts.Makes)
	require.True(t, facts.HasConst("4"), "array length must survive as a constant: %v", facts.Consts)
	require.True(t, facts.HasConst("3"), "last index must survive: %v", facts.Consts)
	require.Zero(t, memorytest.Query(t, code, `*<uninitializedRead()> as $u`, ssaconfig.JAVA).GetValues("u").Len())
	// TODO(模型): Make carries Len=0 for Java arrays, and the [2][2] shape is
	// only a nested slice type. Bounds and row stride are not attached to the
	// array object.
}

func TestNormalAlias(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-alias.java")
	facts := memorytest.CollectFacts(memorytest.Parse(t, code, ssaconfig.JAVA))

	require.Equal(t, 1, facts.MakeCount("ClassBluePrint: Box"),
		"both references must resolve to one object: %v", facts.Makes)
	require.True(t, facts.HasConst("5"), "stored value must survive: %v", facts.Consts)
	require.Zero(t, memorytest.Query(t, code, `*<uninitializedRead()> as $u`, ssaconfig.JAVA).GetValues("u").Len())
	// TODO(模型): one aggregate proves a shared allocation site, not that
	// first and second alias. Java has no points-to query yet.
}

func TestNormalNestedFields(t *testing.T) {
	facts := javaFacts(t, "normal-nested-fields.java")

	require.True(t, facts.HasMakeType("ClassBluePrint: Outer"))
	require.True(t, facts.HasMakeType("ClassBluePrint: Inner"))
	require.True(t, facts.HasCallText("<Outer-constructor>"))
	require.True(t, facts.HasCallText("<Inner-constructor>"))
	for _, key := range []string{"inner", "tag", "a", "b"} {
		require.True(t, facts.HasConst(key), "member %s must survive: %v", key, facts.Consts)
	}
	// TODO(模型): outer.inner.a is a chain of name constants, not a
	// Place{Field} projection with offsets.
}

func TestNormalTryWithResources(t *testing.T) {
	facts := javaFacts(t, "normal-try-with-resources.java")

	require.True(t, facts.HasMakeType("ClassBluePrint: ByteArrayInputStream"))
	require.True(t, facts.HasCallText("<ByteArrayInputStream-constructor>"))
	require.True(t, facts.HasCallText("<ByteArrayInputStream-destructor>"))
	require.True(t, facts.HasCallText("<#28.read>"))
	require.True(t, facts.HasConst("close"), "close call must survive: %v", facts.Consts)
	// TODO(模型): the destructor call is the scope-exit close. There is no
	// resource state, so a missing close cannot be distinguished from a
	// closed one yet.
}

func TestNormalPhi(t *testing.T) {
	facts := javaFacts(t, "normal-phi.java")

	require.True(t, facts.HasCallText("Main_pick_"), "cross-function call missing: %v", facts.Calls)
	require.Equal(t, 1, facts.Returns)
	// TODO(模型): Java does not emit a Phi for this if/else merge. The chosen
	// reference is resolved by variable versioning, so phi edges and a merged
	// memory state are not assertable.
	require.Zero(t, facts.PhiCount())
}
