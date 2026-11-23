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
$n<pointsTo()> as $object`, ssaconfig.GO)
	require.Equal(t, 1, result.GetValues("object").Len())
	// TODO(AA): p := n currently emits a separate make(object{}), so the
	// pointer copy has no alias edge to n yet.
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
