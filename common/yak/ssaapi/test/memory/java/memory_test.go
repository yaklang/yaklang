// Memory tests: error and normal Java memory samples.

package java

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

func TestUninitializedRead(t *testing.T) {
	rule := `*<uninitializedRead()> as $hit`
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "error-uninitialized-read.java"), rule, ssaconfig.JAVA, "hit")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "normal-uninitialized-read.java"), rule, ssaconfig.JAVA, "hit")
}

// These assertions lock down the indexed constants emitted by Java SSA. They
// do not claim that the index is proven out of bounds; that analyzer is pending.
func TestOutOfBoundsReadIndexFixtures(t *testing.T) {
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "error-out-of-bounds-read.java"), `*?{opcode:const && have:'4'} as $index`, ssaconfig.JAVA, "index")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "normal-out-of-bounds-read.java"), `*?{opcode:const && have:'4'} as $index`, ssaconfig.JAVA, "index")
}
