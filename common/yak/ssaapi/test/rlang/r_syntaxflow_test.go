//go:build !irify_exclude

package rlang_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestRValueFlow(t *testing.T) {
	const script = `
origin <- function() 13
observe <- function(value) NULL
pick <- function(first, second) second
input <- origin()
`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"pipe to second parameter", `7 |> pick(input) |> observe()`, true},
		{"unused pipe input", `input |> pick(7) |> observe()`, false},
		{"piped first element", `items <- input |> c(7)
observe(items[1])`, true},
		{"named entry", `items <- list(other = 7, item = input)
observe(items$item)`, true},
		{"different named entry", `items <- list(other = 7, item = input)
observe(items[["other"]])`, false},
		{"one based index", `items <- c(7, input)
observe(items[[2]])`, true},
		{"read before overwrite", `items <- c(7, input)
saved <- items[2]
items[2] <- 5
observe(saved)`, true},
		{"overwritten index", `items <- c(7, input)
items[2] <- 5
observe(items[2])`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.R, "main.R", script+tc.body+"\n", tc.want, flow.Backward, flow.Forward)
		})
	}
}
