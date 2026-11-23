// Memory tests: normal C memory use.

package c

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

func countValues(t *testing.T, code, rule, name string) int {
	t.Helper()
	return memorytest.Query(t, code, rule, ssaconfig.C).GetValues(name).Len()
}

func TestNormalMallocFree(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-malloc-free.c")
	facts := memorytest.CollectFacts(memorytest.Parse(t, code, ssaconfig.C))

	require.Equal(t, 1, countValues(t, code, `*<heapAlloc()> as $alloc`, "alloc"))
	require.Equal(t, 1, countValues(t, code, `*<freeCall()> as $free`, "free"))
	require.Equal(t, 1, countValues(t, code, `p as $p
$p<pointsTo()> as $object`, "object"))
	require.Zero(t, countValues(t, code, `*<memLeak()> as $leak`, "leak"))
	require.Zero(t, countValues(t, code, `*<uaf()> as $uaf`, "uaf"))

	require.True(t, facts.HasCall("memset"))
	require.True(t, facts.HasCall("memcpy"))
	require.True(t, facts.HasCall("free"))
	require.True(t, facts.HasConst("len"), "field name must survive: %v", facts.Consts)
	require.True(t, facts.HasConst("data"), "field name must survive: %v", facts.Consts)
	require.True(t, facts.HasConst("16"), "field size must survive: %v", facts.Consts)
}

func TestNormalStackArray(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-stack-array.c")
	facts := memorytest.CollectFacts(memorytest.Parse(t, code, ssaconfig.C))

	require.Zero(t, countValues(t, code, `*<heapAlloc()> as $alloc`, "alloc"))
	require.Contains(t, facts.Functions, "main")
	for _, index := range []string{"0", "2", "3", "4"} {
		require.True(t, facts.HasConst(index), "array index %s must survive: %v", index, facts.Consts)
	}
	// TODO(模型): the stack array has no object identity. The indices are plain
	// constants and the element type is not attached to them.
}

func TestNormalStructNestedUnion(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-struct-nested-union.c")
	facts := memorytest.CollectFacts(memorytest.Parse(t, code, ssaconfig.C))

	require.Zero(t, countValues(t, code, `*<heapAlloc()> as $alloc`, "alloc"))
	for _, key := range []string{"origin", "size", "id", "x", "y", "tag"} {
		require.True(t, facts.HasConst(key), "member %s must survive: %v", key, facts.Consts)
	}
	require.True(t, facts.HasMakeType("struct {struct {number,number},struct {number,number},any}"),
		"nested struct layout must survive: %v", facts.Makes)
	// TODO(模型): fields are name constants, not Place projections. The union
	// member shares no tag with its storage, so the active arm is not tracked.
}

func TestNormalAliasPointers(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-alias-pointers.c")
	rules := `p as $p
q as $q
$p<pointsTo()> as $object
$q<aliases(target=$p)> as $alias`
	result := memorytest.Query(t, code, rules, ssaconfig.C)
	require.Equal(t, 1, result.GetValues("object").Len())
	require.Equal(t, 1, result.GetValues("alias").Len())
	// The full-scan leak form also returns stored constants in this sample.
	// The focus form keeps the finding tied to the allocation.
	require.Zero(t, countValues(t, code, `p as $p
$p<memLeak()> as $leak`, "leak"))
	require.Zero(t, countValues(t, code, `*<uaf()> as $uaf`, "uaf"))
	require.Equal(t, 1, countValues(t, code, `*<freeCall()> as $free`, "free"))
}

func TestNormalPointerArithmetic(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-pointer-arith.c")
	facts := memorytest.CollectFacts(memorytest.Parse(t, code, ssaconfig.C))

	require.Equal(t, 1, countValues(t, code, `*<heapAlloc()> as $alloc`, "alloc"))
	require.Equal(t, 1, countValues(t, code, `*<freeCall()> as $free`, "free"))
	require.Zero(t, countValues(t, code, `*<memLeak()> as $leak`, "leak"))
	require.Zero(t, countValues(t, code, `*<uaf()> as $uaf`, "uaf"))
	require.True(t, facts.HasConst("4"), "element size must survive: %v", facts.Consts)
	require.True(t, facts.HasConst("3"), "last index must survive: %v", facts.Consts)
	// TODO(模型): p+1 is a plain add. The base allocation and the element
	// count are not related, so an in-bounds proof is not available.
}

func TestNormalBufferStrings(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-buffer-strings.c")
	facts := memorytest.CollectFacts(memorytest.Parse(t, code, ssaconfig.C))

	require.Zero(t, countValues(t, code, `*<heapAlloc()> as $alloc`, "alloc"))
	require.True(t, facts.HasCall("memset"))
	require.True(t, facts.HasCall("strcpy"))
	require.True(t, facts.HasCall("memcpy"))
	for _, size := range []string{"16", "6"} {
		require.True(t, facts.HasConst(size), "buffer size %s must survive: %v", size, facts.Consts)
	}
	// TODO(模型): the copy length and the destination capacity are separate
	// constants; no API relates them, so a matching-size proof is not available.
}
