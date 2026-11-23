package java

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

// AA tests: points-to and may-alias behavior on Java source.

func TestAAliasReferences(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-alias.java")
	result := memorytest.Query(t, code, `first as $first
second as $second
$first<pointsTo()> as $object
$first<aliases(target=$second)> as $alias`, ssaconfig.JAVA)
	require.Equal(t, 1, result.GetValues("object").Len())
	require.Equal(t, 1, result.GetValues("alias").Len(),
		"two references to one object must alias")
}

func TestAAliasDistinctObjects(t *testing.T) {
	code := memorytest.LoadSample(t, "normal-heap-object.java")
	result := memorytest.Query(t, code, `head as $head
$head<getMemberByKey(key="next")> as $next
$head<aliases(target=$next)> as $alias`, ssaconfig.JAVA)
	require.NotZero(t, result.GetValues("next").Len(), "next member must be found")
	require.Zero(t, result.GetValues("alias").Len(),
		"head and head.next are different objects")
}
