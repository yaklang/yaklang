// Memory tests: one C memory rule over error and normal samples.

package c

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const cMemoryRule = `*<uaf()> as $hit`
const cOOBRule = `*<oob()> as $hit`

func TestCMemoryRule(t *testing.T) {
	cases := []struct {
		error  string
		normal string
	}{
		{"error-use-after-free.c", "normal-use-after-free.c"},
		{"error-free-through-alias.c", "normal-alias-pointers.c"},
		{"error-double-free.c", "normal-double-free.c"},
		{"error-release-after-return.c", "normal-release-after-return.c"},
	}
	for _, testCase := range cases {
		t.Run(testCase.error, func(t *testing.T) {
			memorytest.ExpectHit(t, memorytest.LoadSample(t, testCase.error), cMemoryRule, ssaconfig.C)
			memorytest.ExpectClean(t, memorytest.LoadSample(t, testCase.normal), cMemoryRule, ssaconfig.C)
		})
	}
}

func TestCOOBRule(t *testing.T) {
	cases := []struct {
		error  string
		normal string
	}{
		{"error-out-of-bounds-read.c", "normal-out-of-bounds-read.c"},
		{"error-out-of-bounds-write.c", "normal-out-of-bounds-write.c"},
	}
	for _, testCase := range cases {
		t.Run(testCase.error, func(t *testing.T) {
			memorytest.ExpectHit(t, memorytest.LoadSample(t, testCase.error), cOOBRule, ssaconfig.C)
			memorytest.ExpectClean(t, memorytest.LoadSample(t, testCase.normal), cOOBRule, ssaconfig.C)
		})
	}
}
