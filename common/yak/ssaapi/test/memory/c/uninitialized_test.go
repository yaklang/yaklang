// Memory tests: object-member initialization state.

package c

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

func TestCUninitializedMember(t *testing.T) {
	normal := memorytest.LoadSample(t, "normal-initialized-member.c")
	require.Zero(t, memorytest.Query(t, normal, `*<uninitializedRead()> as $u`, ssaconfig.C).GetValues("u").Len())

	errorCode := memorytest.LoadSample(t, "error-uninitialized-member.c")
	require.NotZero(t, memorytest.Query(t, errorCode, `*<uninitializedRead()> as $u`, ssaconfig.C).GetValues("u").Len())
}
