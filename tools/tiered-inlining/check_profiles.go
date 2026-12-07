package main

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strings"
)

// ProfileCheck is the result of resolving one profile pattern against both the
// module package universe (go list <pattern>) and the exact linked dependency
// universe of the target binary (go list -deps <target>).
type ProfileCheck struct {
	Pattern string
	// Matches is every package the pattern resolves to via `go list`.
	Matches []string
	// Linked is the subset of Matches that is actually linked into the target.
	Linked []string
}

// Inert reports whether the pattern matches no package in the linked universe,
// i.e. the `-gcflags` rule is dead weight in this build configuration.
func (c ProfileCheck) Inert() bool {
	return len(c.Linked) == 0
}

// IntersectLinked returns the sorted intersection of matches and the linked
// dependency universe.
func IntersectLinked(matches []string, linked map[string]struct{}) []string {
	out := make([]string, 0, len(matches))
	seen := make(map[string]struct{}, len(matches))
	for _, m := range matches {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		if _, ok := linked[m]; !ok {
			continue
		}
		if _, dup := seen[m]; dup {
			continue
		}
		seen[m] = struct{}{}
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// EvaluateChecks returns ok=false and the sorted inert patterns when any check
// resolved to zero linked packages.
func EvaluateChecks(checks []ProfileCheck) (bool, []string) {
	var inert []string
	for _, c := range checks {
		if c.Inert() {
			inert = append(inert, c.Pattern)
		}
	}
	sort.Strings(inert)
	return len(inert) == 0, inert
}

// goList runs `go list` and returns non-empty stdout lines. Diagnostics on
// stderr (for example "matched no packages") are intentionally ignored.
func goList(args ...string) ([]string, error) {
	cmd := exec.Command("go", append([]string{"list", "-e"}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go list %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	var out []string
	for _, line := range strings.Split(stdout.String(), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out, nil
}

// LinkedDeps returns the exact dependency universe linked into target with the
// given build tags. `go list -e -deps` only reads build metadata, so it does
// not require generated embed assets (*.tar.gz) to exist.
func LinkedDeps(target string, tags []string) (map[string]struct{}, error) {
	args := []string{"-deps"}
	if len(tags) > 0 {
		args = append(args, "-tags", strings.Join(tags, ","))
	}
	args = append(args, target)
	lines, err := goList(args...)
	if err != nil {
		return nil, err
	}
	linked := make(map[string]struct{}, len(lines))
	for _, l := range lines {
		linked[l] = struct{}{}
	}
	if len(linked) == 0 {
		return nil, fmt.Errorf("go list -deps %s returned no packages", target)
	}
	return linked, nil
}

// PatternMatches resolves a package pattern to concrete import paths.
func PatternMatches(pattern string) ([]string, error) {
	lines, err := goList("-f", "{{.ImportPath}}", pattern)
	if err != nil {
		return nil, err
	}
	sort.Strings(lines)
	return lines, nil
}

// CheckProfiles resolves every pattern in the profile and intersects it with
// the linked dependency universe of target.
func CheckProfiles(profile string, tags []string, target string) ([]ProfileCheck, error) {
	patterns, err := ProfilePatterns(profile)
	if err != nil {
		return nil, err
	}
	linked, err := LinkedDeps(target, tags)
	if err != nil {
		return nil, err
	}
	checks := make([]ProfileCheck, 0, len(patterns))
	for _, pattern := range patterns {
		matches, err := PatternMatches(pattern)
		if err != nil {
			// A pattern that cannot be resolved is treated as inert so the
			// gate fails loudly instead of silently skipping the rule.
			checks = append(checks, ProfileCheck{Pattern: pattern})
			continue
		}
		checks = append(checks, ProfileCheck{
			Pattern: pattern,
			Matches: matches,
			Linked:  IntersectLinked(matches, linked),
		})
	}
	return checks, nil
}

// WriteProfileCheckTable renders the check results as a fixed-width table.
func WriteProfileCheckTable(w io.Writer, checks []ProfileCheck, tags []string, target string) {
	tagLabel := "(none)"
	if len(tags) > 0 {
		tagLabel = strings.Join(tags, ",")
	}
	fmt.Fprintf(w, "=== Tiered-inlining profile check (target=%s tags=%s) ===\n", target, tagLabel)
	fmt.Fprintf(w, "%-72s %10s %10s %s\n", "PATTERN", "GO_LIST", "LINKED", "STATUS")
	for _, c := range checks {
		status := "linked"
		if c.Inert() {
			status = "INERT"
		}
		fmt.Fprintf(w, "%-72s %10d %10d %s\n", c.Pattern, len(c.Matches), len(c.Linked), status)
	}
}

// RunCheckProfiles is the CLI entry point for --check-profiles. It returns the
// process exit code (0 = every pattern is live, 1 = inert patterns found).
func runCheckProfiles(w io.Writer, profile string, tags []string, target string) int {
	checks, err := CheckProfiles(profile, tags, target)
	if err != nil {
		fmt.Fprintf(w, "tiered-inlining: check-profiles failed: %v\n", err)
		return 2
	}
	WriteProfileCheckTable(w, checks, tags, target)
	ok, inert := EvaluateChecks(checks)
	if ok {
		fmt.Fprintf(w, "\nRESULT: PASS — all %d profile patterns match at least one linked package.\n", len(checks))
		return 0
	}
	fmt.Fprintf(w, "\nRESULT: FAIL — %d/%d profile patterns are INERT (matched no linked package):\n", len(inert), len(checks))
	for _, pattern := range inert {
		fmt.Fprintf(w, "  - %s\n", pattern)
	}
	fmt.Fprintln(w, "\nThese rules disable inlining on packages that are not even linked into the target binary:")
	fmt.Fprintln(w, "they only add build noise/confusion and should be removed or re-scoped.")
	return 1
}
