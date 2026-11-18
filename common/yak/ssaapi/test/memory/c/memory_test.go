package c

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

func TestMemoryLeak(t *testing.T) {
	rule := `p as $focus
$focus<memLeak()> as $hit`
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "memory-leak-positive.c"), rule, ssaconfig.C, "hit")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "memory-leak-negative.c"), rule, ssaconfig.C, "hit")
}

func TestDoubleFree(t *testing.T) {
	rule := `*<doubleFree()> as $hit`
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "double-free-positive.c"), rule, ssaconfig.C, "hit")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "double-free-negative.c"), rule, ssaconfig.C, "hit")
}

func TestUseAfterFree(t *testing.T) {
	rule := `*<uaf()> as $hit`
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "use-after-free-positive.c"), rule, ssaconfig.C, "hit")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "use-after-free-negative.c"), rule, ssaconfig.C, "hit")
}

func TestReleaseAfterFreeReturn(t *testing.T) {
	// The existing UAF analysis includes return instructions among object uses.
	rule := `*<uaf()> as $hit`
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "release-after-return-positive.c"), rule, ssaconfig.C, "hit")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "release-after-return-negative.c"), rule, ssaconfig.C, "hit")
}
