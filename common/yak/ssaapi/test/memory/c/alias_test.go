package c

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

// AA tests: points-to and may-alias behavior on C source.

func TestAAliasSameObject(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-alias-pointers.c")
	result := memorytest.Query(t, code, `p as $p
q as $q
$p<pointsTo()> as $p_obj
$q<pointsTo()> as $q_obj
$q<aliases(target=$p)> as $alias`, ssaconfig.C)
	require.Equal(t, 1, result.GetValues("p_obj").Len())
	require.Equal(t, 1, result.GetValues("q_obj").Len())
	require.Equal(t, 1, result.GetValues("alias").Len())
}

func TestAAliasDistinctObjects(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-two-allocations.c")
	result := memorytest.Query(t, code, `p as $p
q as $q
$p<pointsTo()> as $p_obj
$q<pointsTo()> as $q_obj
$q<aliases(target=$p)> as $alias`, ssaconfig.C)
	require.Equal(t, 1, result.GetValues("p_obj").Len())
	require.Equal(t, 1, result.GetValues("q_obj").Len())
	require.Zero(t, result.GetValues("alias").Len(),
		"two independent allocations must not alias")
}

func TestAAliasFreeThroughAlias(t *testing.T) {
	code := memorytest.LoadSample(t, "error-free-through-alias.c")
	require.NotZero(t,
		memorytest.Query(t, code, `q as $q
$q<uaf()> as $uaf`, ssaconfig.C).GetValues("uaf").Len(),
		"free(p) must invalidate q when q aliases p")
}

func TestAAliasFieldMembers(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-struct-fields.c")
	result := memorytest.Query(t, code, `pair as $pair
$pair<getMemberByKey(key="x")> as $x
$pair<getMemberByKey(key="y")> as $y
$x<aliases(target=$y)> as $alias`, ssaconfig.C)
	require.NotZero(t, result.GetValues("x").Len(), "x member must be found")
	require.NotZero(t, result.GetValues("y").Len(), "y member must be found")
	require.Zero(t, result.GetValues("alias").Len(),
		"distinct fields of one struct must not alias")
}

func TestAAliasArrayIndexes(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-stack-array.c")
	result := memorytest.Query(t, code, `values as $values
$values<getMemberByKey(key="0")> as $zero
$values<getMemberByKey(key="3")> as $three
$zero<aliases(target=$three)> as $alias`, ssaconfig.C)
	require.NotZero(t, result.GetValues("zero").Len())
	require.NotZero(t, result.GetValues("three").Len())
	require.Zero(t, result.GetValues("alias").Len(),
		"different constant indexes must not alias")
}
