package golang

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

// AA tests: points-to and may-alias behavior on Go source.

func TestAAliasHeapObjectIdentity(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-pointer-alias.go")
	result := memorytest.Query(t, code, `n as $n
p as $p
$n<pointsTo()> as $object
$p<aliases(target=$n)> as $alias`, ssaconfig.GO)
	require.Equal(t, 1, result.GetValues("object").Len())
	require.Equal(t, 1, result.GetValues("alias").Len(),
		"p := n must keep the same object identity")
}

func TestAAliasDistinctHeapObjects(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-heap-alloc.go")
	result := memorytest.Query(t, code, `head as $head
$head<getMemberByKey(key="next")> as $next
$head<aliases(target=$next)> as $alias`, ssaconfig.GO)
	require.NotZero(t, result.GetValues("next").Len(), "next member must be found")
	require.Zero(t, result.GetValues("alias").Len(),
		"head and head.next are different objects")
}

func TestAAliasNestedFields(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-stack-struct.go")
	result := memorytest.Query(t, code, `o as $o
$o<getMemberByKey(key="in")> as $in
$in<getMemberByKey(key="a")> as $a
$in<getMemberByKey(key="b")> as $b
$a<aliases(target=$b)> as $alias`, ssaconfig.GO)
	require.NotZero(t, result.GetValues("a").Len())
	require.NotZero(t, result.GetValues("b").Len())
	require.Zero(t, result.GetValues("alias").Len(),
		"different fields of one object must not alias")
}
