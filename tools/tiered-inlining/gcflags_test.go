package main

import (
	"fmt"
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

// protectedHotPaths MUST keep Go's default inlining level. Empirically proven
// hot paths that regress when `-l` is applied are listed here so no future
// profile edit can silently disable inlining on them.
var protectedHotPaths = []string{
	"all",
	"std",
	"runtime",
	"github.com/yaklang/antlr/v4",
	"github.com/yaklang/yaklang/common/yak/antlr4yak/yakvm",
	"github.com/yaklang/yaklang/common/yak/ssa",
	"github.com/yaklang/yaklang/common/yak/ssaapi",
	"github.com/yaklang/yaklang/common/yak/yaklib",
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm",
	"github.com/yaklang/yaklang/common/utils",
	"github.com/yaklang/yaklang/common/pcapx",
	// Empirically regressed +4.96%~+36.61% and guards the #5646 pcap hot path.
	"github.com/yaklang/yaklang/common/bin-parser",
	// Empirically regressed +8.03%~+35.51%.
	"github.com/yaklang/yaklang/common/ai/ytoken",
	// Empirically regressed +144%~+194% raw / +4.1% prod API.
	"github.com/yaklang/yaklang/common/ai/rag/hnsw",
}

// metaHotPaths are package-pattern meta entries rather than concrete packages,
// so they have no `go list` directory of their own.
func isMetaHotPath(p string) bool {
	switch p {
	case "all", "std", "runtime":
		return true
	}
	return false
}

// hotPathViolations returns every way patterns disable inlining on (or inside)
// a protected hot path. Both directions are enforced:
//   - the profile pattern covers the hot path or one of its children; and
//   - the profile pattern is itself a package inside a protected hot path
//     (e.g. common/pcapx/pcapdb, common/ai/ytoken).
func hotPathViolations(profile string, patterns []string) []string {
	var violations []string
	for _, pkg := range patterns {
		if pkg == "all" {
			violations = append(violations, fmt.Sprintf("profile %q uses -gcflags=all=-l, which disables inlining on every hot path", profile))
			continue
		}
		trimmed := strings.TrimSuffix(pkg, "/...")
		for _, hot := range protectedHotPaths {
			if PatternCovers(pkg, hot) {
				violations = append(violations, fmt.Sprintf("profile %q disables inlining on protected hot-path package %q (pattern %q covers it)", profile, hot, pkg))
			}
			if isMetaHotPath(hot) {
				continue
			}
			// No profile pattern may accidentally cover any concrete subpackage
			// of a protected hot path (e.g. common/pcapx/arphandler).
			if PatternCovers(pkg, hot+"/child") {
				violations = append(violations, fmt.Sprintf("profile %q pattern %q covers hot-path child package %q", profile, pkg, hot+"/child"))
			}
			// ...and no profile pattern may itself be a package inside a hot path.
			if PatternCovers(hot+"/...", trimmed) {
				violations = append(violations, fmt.Sprintf("profile %q pattern %q disables inlining on a subpackage of protected hot path %q", profile, pkg, hot))
			}
		}
	}
	return violations
}

func TestHotPathsProtectedFromNoinline(t *testing.T) {
	for name, pkgs := range Profiles {
		for _, violation := range hotPathViolations(name, pkgs) {
			t.Error(violation)
		}
	}
}

func TestHotPathBidirectionalGuardCatchesViolations(t *testing.T) {
	const (
		pkgPrefix = "github.com/yaklang/yaklang/common/"
		yakvm     = pkgPrefix + "yak/antlr4yak/yakvm"
		pcapx     = pkgPrefix + "pcapx"
	)
	// Direction 1: a broad profile pattern that covers the hot path (or a child)
	// must be rejected.
	for _, pattern := range []string{
		pkgPrefix + "yak/antlr4yak/...",
		pkgPrefix + "yak/antlr4yak/yakvm",
		pkgPrefix + "yak/antlr4yak/yakvm/...",
	} {
		if !PatternCovers(pattern, yakvm) {
			t.Fatalf("PatternCovers(%q, %q) = false, want true", pattern, yakvm)
		}
		if got := hotPathViolations("synthetic", []string{pattern}); len(got) == 0 {
			t.Errorf("hot-path guard accepted %q, which covers protected package %q", pattern, yakvm)
		}
	}

	// Direction 2: a profile pattern that is itself a subpackage of a protected
	// hot path must be rejected even though it is narrower than the hot path.
	for _, pattern := range []string{
		pkgPrefix + "pcapx/pcapdb",
		pkgPrefix + "pcapx/arphandler/...",
		pkgPrefix + "ai/ytoken",
		pkgPrefix + "ai/rag/hnsw",
		pkgPrefix + "bin-parser/codec",
	} {
		if got := hotPathViolations("synthetic", []string{pattern}); len(got) == 0 {
			t.Errorf("hot-path guard accepted subpackage pattern %q of a protected hot path", pattern)
		}
	}

	// The reverse-direction helper itself: a protected `...` pattern covers a
	// narrower profile subpackage.
	if !PatternCovers(pcapx+"/...", pcapx+"/pcapdb") {
		t.Fatalf("PatternCovers(%q, %q) = false, want true", pcapx+"/...", pcapx+"/pcapdb")
	}

	// Sanity: an unprotected peripheral package is still allowed.
	if got := hotPathViolations("synthetic", []string{pkgPrefix + "openapi/..."}); len(got) != 0 {
		t.Errorf("hot-path guard rejected legitimate cold pattern common/openapi/...: %v", got)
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

// TestProtectedHotPathsExist is the anti-rot self-check: every concrete entry in
// protectedHotPaths must resolve to a real package, so a typo or rename can
// never silently guard thin air.
func TestProtectedHotPathsExist(t *testing.T) {
	root := moduleRoot(t)

	// Repository packages must appear in `go list ./...`. `-e` keeps listing
	// after unbuildable packages (e.g. embed assets that are only generated for
	// release builds), which must not make this anti-rot check flaky.
	repoOut, err := runGo(t, root, "list", "-e", "./...")
	if err != nil {
		t.Fatalf("go list -e ./... failed: %v\n%s", err, repoOut)
	}
	repoPkgs := make(map[string]struct{})
	for _, line := range strings.Split(repoOut, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			repoPkgs[line] = struct{}{}
		}
	}
	if len(repoPkgs) == 0 {
		t.Fatal("go list -e ./... returned no packages")
	}

	const repoPrefix = "github.com/yaklang/yaklang/"
	for _, hot := range protectedHotPaths {
		if isMetaHotPath(hot) {
			continue
		}
		if strings.HasPrefix(hot, repoPrefix) {
			if _, ok := repoPkgs[hot]; !ok {
				t.Errorf("protected hot path %q does not exist in this repository (go list ./... has no such package)", hot)
			}
			continue
		}
		// External dependency (e.g. github.com/yaklang/antlr/v4): assert it
		// resolves to a real directory in the module graph.
		dirOut, err := runGo(t, root, "list", "-e", "-f", "{{.Dir}}", hot)
		if err != nil {
			t.Errorf("go list %q failed: %v\n%s", hot, err, dirOut)
			continue
		}
		if strings.TrimSpace(dirOut) == "" {
			t.Errorf("protected hot path %q does not resolve to an existing package/module directory", hot)
		}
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
