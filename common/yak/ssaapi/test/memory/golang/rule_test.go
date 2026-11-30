// Memory tests: one Go memory rule over error and normal samples.

package golang

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const goMemoryRule = `*?{opcode:const && have:'4'} as $hit`

func TestGoMemoryRule(t *testing.T) {
	cases := []struct {
		error  string
		normal string
	}{
		{"error-out-of-bounds-read.go", "normal-out-of-bounds-read.go"},
		{"error-out-of-bounds-write.go", "normal-out-of-bounds-write.go"},
	}
	for _, testCase := range cases {
		t.Run(testCase.error, func(t *testing.T) {
			memorytest.ExpectHit(t, memorytest.LoadSample(t, testCase.error), goMemoryRule, ssaconfig.GO)
			memorytest.ExpectClean(t, memorytest.LoadSample(t, testCase.normal), goMemoryRule, ssaconfig.GO)
		})
	}
}
