// Memory tests: error and normal Go memory samples.

package golang

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

// These assertions lock down that the frontend and SyntaxFlow retain the
// indexed constants. They do not claim that the index is proven out of bounds;
// the bounds analyzer is not implemented yet.
func TestOutOfBoundsReadIndexFixtures(t *testing.T) {
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "error-out-of-bounds-read.go"), `*?{opcode:const && have:'4'} as $index`, ssaconfig.GO, "index")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "normal-out-of-bounds-read.go"), `*?{opcode:const && have:'4'} as $index`, ssaconfig.GO, "index")
}

func TestOutOfBoundsWriteIndexFixtures(t *testing.T) {
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "error-out-of-bounds-write.go"), `*?{opcode:const && have:'4'} as $index`, ssaconfig.GO, "index")
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "normal-out-of-bounds-write.go"), `*?{opcode:const && have:'4'} as $index`, ssaconfig.GO, "index")
}
