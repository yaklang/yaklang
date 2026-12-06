// Memory tests: one C++ memory rule over error and normal samples.

package cpp

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const cppMemoryRule = `*<uaf()> as $hit`

func TestCppMemoryRule(t *testing.T) {
	cases := []struct {
		error  string
		normal string
	}{
		{"error-use-after-free.cpp", "normal-new-delete.cpp"},
		{"error-double-delete.cpp", "normal-new-delete.cpp"},
	}
	for _, testCase := range cases {
		t.Run(testCase.error, func(t *testing.T) {
			memorytest.ExpectHit(t, memorytest.LoadSample(t, testCase.error), cppMemoryRule, ssaconfig.CPP)
			memorytest.ExpectClean(t, memorytest.LoadSample(t, testCase.normal), cppMemoryRule, ssaconfig.CPP)
		})
	}
	for _, name := range []string{
		"normal-new-delete.cpp",
		"normal-nested-union.cpp",
		"normal-raii-unique-ptr.cpp",
		"normal-vector-index.cpp",
	} {
		t.Run(name, func(t *testing.T) {
			memorytest.ExpectClean(t, memorytest.LoadSample(t, name), cppMemoryRule, ssaconfig.CPP)
		})
	}
}
