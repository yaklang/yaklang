// Memory tests: one Java memory rule over error and normal samples.

package java

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const javaMemoryRule = `*<uninitializedRead()> as $hit`
const javaOOBRule = `*<oob()> as $hit`

func TestJavaMemoryRule(t *testing.T) {
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "error-uninitialized-read.java"), javaMemoryRule, ssaconfig.JAVA)
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "normal-uninitialized-read.java"), javaMemoryRule, ssaconfig.JAVA)
}

func TestJavaOOBRule(t *testing.T) {
	memorytest.ExpectHit(t, memorytest.LoadSample(t, "error-out-of-bounds-read.java"), javaOOBRule, ssaconfig.JAVA)
	memorytest.ExpectClean(t, memorytest.LoadSample(t, "normal-out-of-bounds-read.java"), javaOOBRule, ssaconfig.JAVA)
}
