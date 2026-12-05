// Memory tests: one Rust memory rule over error and normal samples.

package rust

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const rustMemoryRule = `*<uaf()> as $hit`

func TestRustMemoryRule(t *testing.T) {
	cases := []struct {
		error  string
		normal string
	}{
		{"error-drop-use-after-drop.rs", "normal-drop-use-after-drop.rs"},
		{"error-ownership-move.rs", "normal-ownership-move.rs"},
	}
	for _, testCase := range cases {
		t.Run(testCase.error, func(t *testing.T) {
			memorytest.ExpectHit(t, memorytest.LoadSample(t, testCase.error), rustMemoryRule, ssaconfig.RUST)
			memorytest.ExpectClean(t, memorytest.LoadSample(t, testCase.normal), rustMemoryRule, ssaconfig.RUST)
		})
	}
	for _, name := range []string{
		"normal-borrow.rs",
		"normal-box.rs",
		"normal-drop.rs",
		"normal-drop-use-after-drop.rs",
		"normal-ownership-move.rs",
		"normal-ownership-move-basic.rs",
		"normal-struct-array.rs",
	} {
		t.Run(name, func(t *testing.T) {
			memorytest.ExpectClean(t, memorytest.LoadSample(t, name), rustMemoryRule, ssaconfig.RUST)
		})
	}
}
