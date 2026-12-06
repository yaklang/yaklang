package cli

import (
	"io"
	"strings"
	"testing"
)

// A string flag with a default accepts the bare form and keeps the following
// flag separate. This is the generic capability --all-language relies on.
func TestStringFlagWithDefaultAcceptsBareForm(t *testing.T) {
	cases := []struct {
		name        string
		args        []string
		wantName    string
		wantVerbose bool
	}{
		{name: "bare at end", args: []string{"app", "--name"}, wantName: "fallback"},
		{name: "bare before flag", args: []string{"app", "--name", "--verbose"}, wantName: "fallback", wantVerbose: true},
		{name: "explicit value", args: []string{"app", "--name", "custom"}, wantName: "custom"},
		{name: "explicit value before flag", args: []string{"app", "--name", "custom", "--verbose"}, wantName: "custom", wantVerbose: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotName string
			var gotVerbose bool
			app := NewApp()
			app.Writer = io.Discard
			app.Flags = []Flag{
				StringFlag{Name: "name", Value: "fallback"},
				BoolFlag{Name: "verbose"},
			}
			app.Action = func(c *Context) error {
				gotName = c.String("name")
				gotVerbose = c.Bool("verbose")
				return nil
			}

			if err := app.Run(tc.args); err != nil {
				t.Fatalf("run %v: %v", tc.args, err)
			}
			if gotName != tc.wantName {
				t.Fatalf("name = %q, want %q", gotName, tc.wantName)
			}
			if gotVerbose != tc.wantVerbose {
				t.Fatalf("verbose = %v, want %v", gotVerbose, tc.wantVerbose)
			}
		})
	}
}

// A string flag without a default keeps requiring an argument.
func TestStringFlagWithoutDefaultStillRequiresArgument(t *testing.T) {
	app := NewApp()
	app.Writer = io.Discard
	app.Flags = []Flag{StringFlag{Name: "name"}}
	app.Action = func(*Context) error { return nil }

	err := app.Run([]string{"app", "--name"})
	if err == nil || !strings.Contains(err.Error(), "flag needs an argument") {
		t.Fatalf("expected a missing-argument error, got %v", err)
	}
}

// The bare form must not swallow operands after the -- delimiter.
func TestStringFlagBareFormKeepsPositionalArguments(t *testing.T) {
	var gotName string
	app := NewApp()
	app.Writer = io.Discard
	app.Flags = []Flag{StringFlag{Name: "name", Value: "fallback"}}
	app.Action = func(c *Context) error {
		gotName = c.String("name")
		if c.NArg() != 1 || c.Args().First() != "--name" {
			t.Fatalf("args = %v, want [--name]", c.Args())
		}
		return nil
	}

	if err := app.Run([]string{"app", "--name", "--", "--name"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if gotName != "fallback" {
		t.Fatalf("name = %q, want fallback", gotName)
	}
}

// Command flags take the same path through reorderArgs and the iterative
// parser, so the bare form must work there too (code-scan is a subcommand).
func TestCommandStringFlagWithDefaultAcceptsBareForm(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantName string
	}{
		{name: "bare before flag", args: []string{"app", "scan", "--name", "--verbose"}, wantName: "fallback"},
		{name: "explicit value", args: []string{"app", "scan", "--name", "custom"}, wantName: "custom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotName string
			var gotVerbose bool
			app := NewApp()
			app.Writer = io.Discard
			app.Commands = []Command{{
				Name: "scan",
				Flags: []Flag{
					StringFlag{Name: "name", Value: "fallback"},
					BoolFlag{Name: "verbose"},
				},
				Action: func(c *Context) error {
					gotName = c.String("name")
					gotVerbose = c.Bool("verbose")
					return nil
				},
			}}

			if err := app.Run(tc.args); err != nil {
				t.Fatalf("run %v: %v", tc.args, err)
			}
			if gotName != tc.wantName {
				t.Fatalf("name = %q, want %q", gotName, tc.wantName)
			}
			if tc.name == "bare before flag" && !gotVerbose {
				t.Fatal("verbose flag was consumed as the value")
			}
		})
	}
}
