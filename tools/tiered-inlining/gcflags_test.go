package main

import (
	"strings"
	"testing"
)

// PatternCovers reports whether a `go list` package pattern would match
// importPath. It mirrors the subset of semantics used by Profiles (`...`
// wildcards plus exact import paths).
func PatternCovers(pattern, importPath string) bool {
	if pattern == "all" {
		return true
	}
	base := strings.TrimSuffix(pattern, "/...")
	if pattern == base {
		return pattern == importPath
	}
	return importPath == base || strings.HasPrefix(importPath, base+"/")
}

func TestHotPathsProtectedFromNoinline(t *testing.T) {
	// These hot-path package prefixes MUST remain at Go's default inlining level
	// to preserve YakVM, SSA, SyntaxFlow, ANTLR runtime, HTTP/codec throughput,
	// and the pcapx packet-capture path.
	protectedHotPaths := []string{
		"all",
		"std",
		"runtime",
		"github.com/yaklang/antlr/v4",
		"github.com/yaklang/yaklang/common/yak/yakvm",
		"github.com/yaklang/yaklang/common/yak/ssa",
		"github.com/yaklang/yaklang/common/yak/yaklib",
		"github.com/yaklang/yaklang/common/syntaxflow/sfvm",
		"github.com/yaklang/yaklang/common/utils",
		"github.com/yaklang/yaklang/common/pcapx",
	}

	for name, pkgs := range Profiles {
		for _, pkg := range pkgs {
			if pkg == "all" {
				t.Errorf("profile %q uses -gcflags=all=-l, which disables inlining on every hot path", name)
			}
			for _, hot := range protectedHotPaths {
				if PatternCovers(pkg, hot) {
					t.Errorf("profile %q disables inlining on protected hot-path package %q (pattern %q covers it)", name, hot, pkg)
				}
			}
			// No profile pattern may accidentally cover any concrete subpackage
			// of a protected hot path (e.g. common/pcapx/arphandler).
			for _, hot := range protectedHotPaths {
				if hot == "all" || hot == "std" || hot == "runtime" {
					continue
				}
				if PatternCovers(pkg, hot+"/child") {
					t.Errorf("profile %q pattern %q covers hot-path child package %q", name, pkg, hot+"/child")
				}
			}
		}
	}
}

func TestPCAPXNotCoveredByProfiles(t *testing.T) {
	const pcapx = "github.com/yaklang/yaklang/common/pcapx"
	for name, pkgs := range Profiles {
		for _, pkg := range pkgs {
			if PatternCovers(pkg, pcapx) {
				t.Errorf("profile %q pattern %q disables inlining on pcapx", name, pkg)
			}
		}
	}
	// Sanity check the helper itself.
	if !PatternCovers("github.com/yaklang/yaklang/common/pcapx/...", pcapx+"/arphandler") {
		t.Fatal("PatternCovers failed to match a wildcard child")
	}
	if PatternCovers("github.com/yaklang/yaklang/common/pcapx", pcapx+"/arphandler") {
		t.Fatal("PatternCovers must not treat an exact pattern as a prefix")
	}
}

func TestGCFlagsFormatting(t *testing.T) {
	for _, name := range []string{"tierA", "tierB"} {
		flags, err := GCFlags(name)
		if err != nil {
			t.Fatalf("GCFlags(%q) failed: %v", name, err)
		}
		if len(flags) == 0 {
			t.Fatalf("GCFlags(%q) returned empty slice", name)
		}
		for _, f := range flags {
			if !strings.HasPrefix(f, "-gcflags=") || !strings.HasSuffix(f, "=-l") {
				t.Errorf("unexpected flag format in %q: %q", name, f)
			}
		}
	}

	offFlags, err := GCFlags("off")
	if err != nil || len(offFlags) != 0 {
		t.Fatalf("GCFlags(off) = (%v, %v), want (nil, nil)", offFlags, err)
	}
}

func TestProfilePatternsCopyIsolation(t *testing.T) {
	patterns, err := ProfilePatterns("tierA")
	if err != nil {
		t.Fatal(err)
	}
	patterns[0] = "mutated"
	fresh, err := ProfilePatterns("tierA")
	if err != nil {
		t.Fatal(err)
	}
	if fresh[0] == "mutated" {
		t.Fatal("ProfilePatterns exposes the internal Profiles slice")
	}
}
