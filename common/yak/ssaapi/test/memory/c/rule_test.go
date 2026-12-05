// Memory tests: one C memory rule over error and normal samples.

package c

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const cMemoryRule = `*<uaf()> as $hit`
const cOOBRule = `*<oob()> as $hit`
const cUninitRule = `*<uninitializedRead()> as $hit`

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

func TestCUninitializedRule(t *testing.T) {
	cases := []struct {
		error  string
		normal string
	}{
		{"error-uninitialized-member.c", "normal-initialized-member.c"},
	}
	for _, testCase := range cases {
		t.Run(testCase.error, func(t *testing.T) {
			errorCode := memorytest.LoadSample(t, testCase.error)
			memorytest.ExpectHit(t, errorCode, cUninitRule, ssaconfig.C)
			prog, err := ssaapi.Parse(errorCode, ssaapi.WithLanguage(ssaconfig.C))
			require.NoError(t, err)
			res, err := prog.SyntaxFlowWithError(cUninitRule)
			require.NoError(t, err)
			require.Equal(t, 1, res.GetValues("hit").Len(),
				"only the unread field y must be reported, not the written x")
			memorytest.ExpectClean(t, memorytest.LoadSample(t, testCase.normal), cUninitRule, ssaconfig.C)
		})
	}
}
