// Memory tests: error and normal C memory samples.

package c

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

func TestMemoryLeak(t *testing.T) {
	rule := `p as $focus
$focus<memLeak()> as $hit`
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "error-memory-leak.c"), rule, ssaconfig.C, "hit")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "normal-memory-leak.c"), rule, ssaconfig.C, "hit")
}

func TestDoubleFree(t *testing.T) {
	rule := `*<doubleFree()> as $hit`
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "error-double-free.c"), rule, ssaconfig.C, "hit")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "normal-double-free.c"), rule, ssaconfig.C, "hit")
}

func TestUseAfterFree(t *testing.T) {
	rule := `*<uaf()> as $hit`
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "error-use-after-free.c"), rule, ssaconfig.C, "hit")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "normal-use-after-free.c"), rule, ssaconfig.C, "hit")
}

func TestReleaseAfterFreeReturn(t *testing.T) {
	// The existing UAF analysis includes return instructions among object uses.
	rule := `*<uaf()> as $hit`
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "error-release-after-return.c"), rule, ssaconfig.C, "hit")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "normal-release-after-return.c"), rule, ssaconfig.C, "hit")
}
