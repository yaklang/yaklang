//go:build !irify_exclude

package ruby_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestRubyInterproceduralFlow(t *testing.T) {
	const script = `
def origin
  13
end
def observe(value)
  nil
end
def leaf(x)
  x + 1
end
def relay(x)
  leaf(x)
end
def choose(n, x, y)
  if n > 0
    x
  else
    y
  end
end
def accumulate(n, x)
  total = 0
  i = 0
  while i < n
    total = total + leaf(x)
    i = i + 1
  end
  total
end
def route(k, x, y)
  case k
  when 1 then 3
  when 2 then x
  else y
  end
end
class Pair
  attr_reader :item
  def initialize(item, other)
    @item = item
    @other = other
  end
end
input = origin()
left = relay(input)
right = relay(7)
`
	for _, tc := range []struct {
		name, expr string
		want       bool
	}{
		{"nested implicit return", "left", true},
		{"sibling call", "right", false},
		{"if true", "choose(1, input, 7)", true},
		{"if false", "choose(0, input, 7)", false},
		{"else return", "choose(0, 7, input)", true},
		{"loop back edge", "accumulate(3, input)", true},
		{"zero iterations", "accumulate(0, input)", false},
		{"case first", "route(1, input, 7)", false},
		{"case second", "route(2, input, 7)", true},
		{"case default", "route(9, 7, input)", true},
		{"unselected default", "route(2, 7, input)", false},
		{"attr reader", "Pair.new(input, 7).item", true},
		{"unrelated field", "Pair.new(7, input).item", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.RUBY, "main.rb", script+"observe("+tc.expr+")\n", tc.want, flow.Backward, flow.Forward)
		})
	}
}
