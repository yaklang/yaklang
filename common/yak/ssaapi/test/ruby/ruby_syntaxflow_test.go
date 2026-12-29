//go:build !irify_exclude

package ruby_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestRubyValueFlow(t *testing.T) {
	const script = `
def origin
  13
end
def observe(value)
  nil
end
module Selection
  def pick(first, second)
    second
  end
end
class Picker
  include Selection
end
input = origin()
`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"mixin implicit return", `observe(Picker.new.pick(7, input))`, true},
		{"unused mixin parameter", `observe(Picker.new.pick(input, 7))`, false},
		{"hash pattern", `record = {item: input, other: 7}
record => {item:}
observe(item)`, true},
		{"different hash entry", `record = {item: input, other: 7}
observe(record[:other])`, false},
		{"array update", `items = [5, 7]
items[0] = input
observe(items[0])`, true},
		{"read before overwrite", `items = [input, 7]
saved = items[0]
items[0] = 5
observe(saved)`, true},
		{"overwritten hash entry", `record = {item: input}
record[:item] = 5
observe(record[:item])`, false},
		{"overwritten slot", `items = [input, 7]
items[0] = 5
observe(items[0])`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.RUBY, "main.rb", script+tc.body+"\n", tc.want, flow.Backward, flow.Forward)
		})
	}
}
