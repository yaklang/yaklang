//go:build !irify_exclude

package rlang_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestRInterproceduralFlow(t *testing.T) {
	const script = `
origin <- function() 13
observe <- function(value) NULL
leaf <- function(x) x + 1
relay <- function(x) leaf(x)
choose <- function(n, x, y) if (n > 0) x else y
accumulate <- function(n, x) {
  total <- 0
  i <- 0
  while (i < n) {
    total <- total + leaf(x)
    i <- i + 1
  }
  total
}
route <- function(k, x, y) switch(k, skip = 3, take = x, y)
item <- function(pair) pair$item
input <- origin()
left <- relay(input)
right <- relay(7)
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
		{"switch first", `route("skip", input, 7)`, false},
		{"switch second", `route("take", input, 7)`, true},
		{"switch default", `route("other", 7, input)`, true},
		{"unselected default", `route("take", 7, input)`, false},
		{"list member", "item(list(item = input, other = 7))", true},
		{"unrelated member", "item(list(item = 7, other = input))", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.R, "main.R", script+"observe("+tc.expr+")\n", tc.want, flow.Backward, flow.Forward)
		})
	}
}
