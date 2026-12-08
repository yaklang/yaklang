// Command reflect-prune-allowlist-gen generates the reflection-prune keep
// allowlist for the Yak script runtime **exclusively from this repository**.
//
// It is the project-owned counterpart of `tools/reflect-prune-link`: the
// linker wrapper consumes the generated `keep_allowlist.txt`, while this tool
// derives every keep rule from three in-repo sources:
//
//  1. the live script-engine API surface (`yaklang.New().GetFntable()`),
//     walked with a bounded method-return closure (no struct-field crawling);
//  2. co-located source directives (`//yak:reflect-keep`, `//yak:reflect-deny`,
//     `//yak:reflect-deny-pkg [subtree]`);
//  3. the GORM model hook scanner.
//
// The tool names no business package and no third-party dependency: the
// boundary wall is derived from go.mod, generic package structure
// (`*/parser`, `*/internal/*`, external modules) and the in-repo
// `//yak:reflect-deny-pkg` declarations. A third-party type reaches scripts
// only because the in-repo wrapper that exposes it declares it with
// `//yak:reflect-keep <rule>`.
//
// The tool never reads or executes community scripts. A separate read-only
// audit can use the produced allowlist as a ruler, but the allowlist itself
// depends on nothing but this repository.
//
// Usage:
//
//	go run ./tools/reflect-prune-allowlist-gen -repo . \
//	    -out tools/reflect-prune-link/keep_allowlist.txt
//
//	# Two-pass generation: drop rules that protected 0 reachable methods.
//	go run ./tools/reflect-prune-allowlist-gen \
//	    -prune-with-report /path/to/YAK_REFLECT_PRUNE_REPORT.json -out -
package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	var opts Options
	flag.StringVar(&opts.Repo, "repo", ".", "repository root to scan for directives, GORM hooks and the script-engine API surface")
	flag.StringVar(&opts.Out, "out", "tools/reflect-prune-link/keep_allowlist.txt", "output path for the generated allowlist ('-' writes to stdout)")
	flag.IntVar(&opts.Depth, "depth", 2, "method-return hop depth from the script-engine global table roots (0 = roots only)")
	var pruneReports stringListFlag
	flag.Var(&pruneReports, "prune-with-report", "optional YAK_REFLECT_PRUNE_REPORT JSON (repeatable / comma separated); rules with 0 kept methods in ANY report are removed")
	flag.BoolVar(&opts.Verbose, "verbose", false, "print a rule breakdown by source to stderr")
	flag.Parse()

	opts.PruneReports = pruneReports
	if opts.Depth < 0 {
		fmt.Fprintln(os.Stderr, "reflect-prune-allowlist-gen: -depth must be >= 0")
		os.Exit(2)
	}
	if opts.Repo == "" {
		fmt.Fprintln(os.Stderr, "reflect-prune-allowlist-gen: -repo must not be empty")
		os.Exit(2)
	}

	doc, err := Generate(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "reflect-prune-allowlist-gen: %v\n", err)
		os.Exit(1)
	}

	text := doc.Render()
	if opts.Out == "-" {
		if _, err := os.Stdout.WriteString(text); err != nil {
			fmt.Fprintf(os.Stderr, "reflect-prune-allowlist-gen: write stdout: %v\n", err)
			os.Exit(1)
		}
	} else if err := os.WriteFile(opts.Out, []byte(text), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "reflect-prune-allowlist-gen: write %s: %v\n", opts.Out, err)
		os.Exit(1)
	} else if opts.Verbose {
		fmt.Fprintf(os.Stderr, "reflect-prune-allowlist-gen: wrote %d rules to %s\n", doc.RuleCount(), opts.Out)
	}

	if opts.Verbose {
		doc.PrintVerbose(os.Stderr)
	}
}
