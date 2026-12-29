//go:build !irify_exclude

package swift_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestSwiftInterproceduralFlow(t *testing.T) {
	const program = `
func origin() -> Int { return 13 }
func observe(_ x: Int) {}
func leaf(_ x: Int) -> Int { return x + 1 }
func relay(_ x: Int) -> Int { return leaf(x) }
func choose(_ n: Int, _ x: Int, _ y: Int) -> Int {
    var result = 0
    if n > 0 { result = x } else { result = y }
    return result
}
func accumulate(_ n: Int, _ x: Int) -> Int {
    var total = 0
    var i = 0
    while i < n {
        total = total + leaf(x)
        i = i + 1
    }
    return total
}
func route(_ k: Int, _ x: Int, _ y: Int) -> Int {
    var result = 0
    switch k {
    case 1: result = 3
    case 2: result = x
    default: result = y
    }
    return result
}
struct Pair {
    let item: Int
    let other: Int
    func read() -> Int { return item }
}
let input = origin()
let left = relay(input)
let right = relay(7)
`
	for _, tc := range []struct {
		name, expr string
		want       bool
	}{
		{"nested return", "left", true},
		{"sibling call", "right", false},
		{"if true", "choose(1, input, 7)", true},
		{"if false", "choose(0, input, 7)", false},
		{"else return", "choose(0, 7, input)", true},
		{"loop back edge", "accumulate(3, input)", true},
		{"zero iterations", "accumulate(0, input)", false},
		{"switch first", "route(1, input, 7)", false},
		{"switch second", "route(2, input, 7)", true},
		{"switch default", "route(9, 7, input)", true},
		{"unselected default", "route(2, 7, input)", false},
		{"receiver field", "Pair(item: input, other: 7).read()", true},
		{"unrelated field", "Pair(item: 7, other: input).read()", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.SWIFT, "main.swift", program+"observe("+tc.expr+")\n", tc.want, flow.Backward, flow.Forward)
		})
	}
}
