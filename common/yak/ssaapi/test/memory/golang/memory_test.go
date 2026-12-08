// Memory tests for Go: bounds rules and the sample inventory.

package golang

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const goOOBRule = `*<oob()> as $hit`

func TestGoMemoryRules(t *testing.T) {
	memorytest.RunRules(t, ssaconfig.GO, []memorytest.RuleSpec{
		{Name: "oob", Rule: goOOBRule, Pairs: []memorytest.SamplePair{
			{Error: "error-out-of-bounds-read.go", Normal: "normal-out-of-bounds-read.go"},
			{Error: "error-out-of-bounds-write.go", Normal: "normal-out-of-bounds-write.go"},
		}},
	})
}

// TestGoNormalSamplesStayClean keeps every normal Go sample under the bounds
// rule: slices, escapes, pointers, phis and stack structs must not be reported.
func TestGoNormalSamplesStayClean(t *testing.T) {
	for _, name := range []string{
		"normal-alias-slices.go",
		"normal-escape.go",
		"normal-heap-alloc.go",
		"normal-out-of-bounds-read.go",
		"normal-out-of-bounds-write.go",
		"normal-phi.go",
		"normal-pointer-alias.go",
		"normal-slice-bounds.go",
		"normal-stack-struct.go",
	} {
		name := name
		t.Run(name, func(t *testing.T) {
			memorytest.ExpectClean(t, memorytest.LoadSample(t, name), goOOBRule, ssaconfig.GO)
		})
	}
}

func TestGoSampleCoverage(t *testing.T) {
	memorytest.RequireSampleCoverage(t, []memorytest.SampleUse{
		{Name: "error-out-of-bounds-read.go", Why: "oob rule"},
		{Name: "error-out-of-bounds-write.go", Why: "oob rule"},
		{Name: "normal-out-of-bounds-read.go", Why: "oob rule must stay clean"},
		{Name: "normal-out-of-bounds-write.go", Why: "oob rule must stay clean"},
		{Name: "normal-alias-slices.go", Why: "oob rule must stay clean"},
		{Name: "normal-escape.go", Why: "oob rule must stay clean"},
		{Name: "normal-heap-alloc.go", Why: "oob rule must stay clean"},
		{Name: "normal-phi.go", Why: "oob rule must stay clean"},
		{Name: "normal-pointer-alias.go", Why: "oob rule must stay clean"},
		{Name: "normal-slice-bounds.go", Why: "oob rule must stay clean"},
		{Name: "normal-stack-struct.go", Why: "oob rule must stay clean"},
	})
}
