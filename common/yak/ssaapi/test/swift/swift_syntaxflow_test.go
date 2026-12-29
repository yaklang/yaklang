//go:build !irify_exclude

package swift_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestSwiftValueFlow(t *testing.T) {
	const helpers = `
func origin() -> Int { return 13 }
func observe(_ value: Int) {}
func pick(first: Int = 0, second: Int = 0) -> Int { return second }
`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"second label skips default", `observe(pick(second: origin()))`, true},
		{"unused first label", `observe(pick(first: origin()))`, false},
		{"closure result", `let f = { (x: Int) -> Int in return x + 1 }
observe(f(origin()))`, true},
		{"array slot", `let items = [0, origin()]
observe(items[1])`, true},
		{"overwritten slot", `var items = [0, origin()]
items[1] = 7
observe(items[1])`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckFiles(t, ssaconfig.SWIFT, map[string]string{
				"Sources/Helpers.swift": helpers,
				"Sources/main.swift":    tc.body + "\n",
			}, tc.want, flow.Backward, flow.Forward)
		})
	}
}
