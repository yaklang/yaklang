// Memory tests for Rust: use-after-move/drop rules and the sample inventory.

package rust

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const rustUAFRule = `*<uaf()> as $hit`

func TestRustMemoryRules(t *testing.T) {
	memorytest.RunRules(t, ssaconfig.RUST, []memorytest.RuleSpec{
		{Name: "uaf", Rule: rustUAFRule, Pairs: []memorytest.SamplePair{
			{Error: "error-drop-use-after-drop.rs", Normal: "normal-drop-use-after-drop.rs"},
			{Error: "error-ownership-move.rs", Normal: "normal-ownership-move.rs"},
		}},
	})
}

func TestRustNormalSamplesStayClean(t *testing.T) {
	for _, name := range []string{
		"normal-borrow.rs",
		"normal-box.rs",
		"normal-drop.rs",
		"normal-drop-use-after-drop.rs",
		"normal-ownership-move.rs",
		"normal-ownership-move-basic.rs",
		"normal-struct-array.rs",
	} {
		name := name
		t.Run(name, func(t *testing.T) {
			memorytest.ExpectClean(t, memorytest.LoadSample(t, name), rustUAFRule, ssaconfig.RUST)
		})
	}
}

func TestRustSampleCoverage(t *testing.T) {
	memorytest.RequireSampleCoverage(t, []memorytest.SampleUse{
		{Name: "error-drop-use-after-drop.rs", Why: "uaf rule"},
		{Name: "error-ownership-move.rs", Why: "uaf rule"},
		{Name: "normal-drop-use-after-drop.rs", Why: "uaf rule must stay clean"},
		{Name: "normal-ownership-move.rs", Why: "uaf rule must stay clean"},
		{Name: "normal-borrow.rs", Why: "uaf rule must stay clean"},
		{Name: "normal-box.rs", Why: "uaf rule must stay clean"},
		{Name: "normal-drop.rs", Why: "uaf rule must stay clean"},
		{Name: "normal-ownership-move-basic.rs", Why: "uaf rule must stay clean"},
		{Name: "normal-struct-array.rs", Why: "uaf rule must stay clean"},
	})
}
