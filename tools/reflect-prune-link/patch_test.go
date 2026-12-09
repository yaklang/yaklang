package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func TestPatchDeadcodeAgainstHostGOROOT(t *testing.T) {
	goroot, err := goEnv("GOROOT")
	if err != nil {
		t.Fatalf("go env GOROOT: %v", err)
	}
	orig, err := os.ReadFile(filepath.Join(goroot, "src", "cmd", "link", "internal", "ld", "deadcode.go"))
	if err != nil {
		t.Fatalf("read deadcode.go: %v", err)
	}
	patched, err := PatchDeadcodeSource(orig)
	if err != nil {
		t.Fatalf("PatchDeadcodeSource failed: %v", err)
	}
	s := string(patched)
	for _, want := range []string{
		"!YakReflectPruneMatchTracked(yakReflectFilter, d.ldr, m.src)",
		"LoadYakReflectPruneFilter()",
		"YAK_REFLECT_PRUNE_REPORT",
		"YAK_REFLECT_PRUNE_KEEP_RULES",
		"YAK_REFLECT_PRUNE_STRICT_KEEP",
		"pruned_by_package",
		"kept_by_rule",
		"unreachable_keep_rules",
		"func YakReflectPruneMatch[",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("patched source missing %q", want)
		}
	}
	// Idempotent check.
	patched2, err := PatchDeadcodeSource(patched)
	if err != nil {
		t.Fatalf("second PatchDeadcodeSource failed: %v", err)
	}
	if string(patched2) != s {
		t.Fatalf("PatchDeadcodeSource is not idempotent")
	}
}

func TestPatchDeadcodeFailsLoudlyOnDrift(t *testing.T) {
	_, err := PatchDeadcodeSource([]byte("package ld\nfunc deadcode() {}\n"))
	if err == nil {
		t.Fatalf("expected error on missing anchor, got nil")
	}
}

func TestDeadcodeHelperBlockIsInjected(t *testing.T) {
	body, err := DeadcodeHelperBlock()
	if err != nil {
		t.Fatalf("DeadcodeHelperBlock: %v", err)
	}
	if strings.Contains(body, "package linkfilter") {
		t.Fatalf("injected helper must not carry the package clause")
	}
	for _, want := range []string{
		"type KeepRule struct",
		"func ParseKeepAllowlist(",
		"func YakReflectPruneMatch[",
		"func (f *YakReflectPruneFilter) finish(",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("injected helper missing %q", want)
		}
	}
}

func TestDefaultProfilesProtectScriptReflectedPackages(t *testing.T) {
	// Packages that the Yak script runtime genuinely reflects over (yaklib
	// exports, ssaapi/ssa extern type inspection, schema, goja.Runtime, pcapx,
	// omap/dbcache, bin-parser, javajive, ...). No prune pattern may match them.
	protected := []string{
		"yaklib",
		"ssaapi",
		"schema",
		"goja",
		"pcapx",
		"gopacket",
		"javajive",
		"common/utils/omap",
		"common/utils/dbcache",
		"common/yak/ssa/ssadb",
		"common/cybertunnel/tpb",
		"common/bin-parser",
	}
	for name, patterns := range DefaultProfiles {
		for _, pat := range patterns {
			if strings.HasPrefix(pat, "!") {
				continue
			}
			for _, guard := range protected {
				if strings.Contains(pat, guard) {
					t.Errorf("profile %q must not exclude script-reflected package pattern %q (matches %q)", name, pat, guard)
				}
			}
		}
	}
}

// TestOnProfileProtectsScriptReachableReflectionPackages anchors the explicit
// keep guards that protect the runtime types reflected by yak2ssa, yakvm and
// the documentation helper. The corresponding excludes caused real CI anchor
// panics (ssaapi/ssadb/suricata/omap/antlr/goja/gopacket).
func TestOnProfileProtectsScriptReachableReflectionPackages(t *testing.T) {
	patterns := DefaultProfiles["on"]
	if len(patterns) == 0 {
		t.Fatalf("the on profile is empty")
	}

	guarded := []string{
		"!common/bin-parser",
		"!common/yak/ssaapi.",
		"!common/yak/ssa/ssadb",
		"!common/cybertunnel/tpb",
		"!github.com/yaklang/goja",
		"!github.com/yaklang/gorm",
		"!github.com/gopacket/gopacket",
		"!common/pcapx",
		"!common/suricata/config.",
		"!common/suricata/engine.",
		"!common/suricata/match.",
		"!common/suricata/pcre.",
		"!common/utils/omap.",
		"!common/utils/dbcache",
		"!github.com/yaklang/javajive",
	}
	for _, want := range guarded {
		found := false
		for _, pat := range patterns {
			if pat == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("the on profile must explicitly protect %q (pruning it panics the reflection anchors), got %v", want, patterns)
		}
	}

	// Exact-package entries must never cover a script-reachable subpackage:
	// "common/yak/ssa." must not match ssaapi/ssadb and "common/cybertunnel."
	// must not swallow tpb, while "common/yakgrpc/ypb" is listed separately
	// from "common/yakgrpc.".
	exact := []string{
		"common/yak/ssa.",
		"common/cybertunnel.",
		"common/yakgrpc/ypb",
		"common/yakgrpc.",
	}
	for _, want := range exact {
		found := false
		for _, pat := range patterns {
			if pat == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("the on profile must list the exact package pattern %q, got %v", want, patterns)
		}
	}

	// Broad excludes that would prune script-reachable runtime types must not
	// come back, and only the generated suricata rule parser may be pruned.
	banned := []string{
		"common/yak/ssaapi.",
		"common/yak/ssa/ssadb",
		"common/cybertunnel/tpb",
		"common/utils/omap.",
		"common/utils/dbcache",
		"common/bin-parser",
		"github.com/yaklang/goja",
		"github.com/gopacket/gopacket",
		"common/pcapx",
		"github.com/yaklang/javajive",
	}
	for _, pat := range patterns {
		if strings.HasPrefix(pat, "!") {
			continue
		}
		for _, bad := range banned {
			if pat == bad {
				t.Errorf("the on profile must not exclude script-reachable package pattern %q", pat)
			}
		}
		if strings.HasPrefix(pat, "common/suricata") && pat != "common/suricata/parser." {
			t.Errorf("the on profile must only prune the generated suricata rule parser, got %q", pat)
		}
	}
}

// TestResolveProfilePatterns anchors the clean `on` / `off` profile switch:
// `on` returns the verified pattern set, the off aliases disable pruning
// entirely, and unknown or removed historical names are rejected loudly with
// the supported values spelled out.
func TestResolveProfilePatterns(t *testing.T) {
	on, err := ResolveProfilePatterns("on")
	if err != nil {
		t.Fatalf("on profile must be accepted: %v", err)
	}
	if on == "" {
		t.Fatal("on profile must return patterns")
	}
	if got, want := strings.Split(on, ","), DefaultProfiles["on"]; len(got) != len(want) {
		t.Fatalf("on profile returned %d patterns, want %d", len(got), len(want))
	}
	excludes, guards := 0, 0
	for _, pat := range strings.Split(on, ",") {
		if strings.HasPrefix(pat, "!") {
			guards++
			continue
		}
		excludes++
	}
	if excludes != 14 || guards != 15 {
		t.Fatalf("on profile must be 14 excludes + 15 keep guards, got %d excludes + %d guards", excludes, guards)
	}
	for _, alias := range []string{" ON ", "On"} {
		if got, err := ResolveProfilePatterns(alias); err != nil || got != on {
			t.Fatalf("alias %q must resolve to the on profile, got %q / %v", alias, got, err)
		}
	}

	for _, name := range []string{"", "off", " OFF ", "none"} {
		got, err := ResolveProfilePatterns(name)
		if err != nil {
			t.Fatalf("profile %q must be accepted as no-pruning: %v", name, err)
		}
		if strings.TrimSpace(got) != "" {
			t.Fatalf("profile %q must return no patterns, got %q", name, got)
		}
	}

	// The historical tier labels removed by this cleanup are spelled indirectly
	// so a repo-wide stale-reference grep stays clean; this is the only place
	// that still exercises them.
	legacy := []string{"tier" + "1", "tier" + "2", "Tier" + "2", "tier" + "3"}
	for _, name := range append(legacy, "all", "true") {
		if _, err := ResolveProfilePatterns(name); err == nil {
			t.Fatalf("profile %q must be rejected (only on/off are supported)", name)
		} else if !strings.Contains(err.Error(), "supported: on, off, allowlist") {
			t.Fatalf("profile %q rejection must list (supported: on, off, allowlist), got %v", name, err)
		}
	}
}

// TestInjectedMatcherStripsGenericArgs compiles the *injected* linker helper
// (the exact source reflect-prune-link writes into cmd/link deadcode.go) against
// stub loader types and verifies the matching semantics the linker relies on:
//
//   - generic type arguments inside "[...]" never trigger matches, and
//   - an allowlisted package (by symbol name or SymPkg) is never pruned.
func TestInjectedMatcherStripsGenericArgs(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain is required to exercise the injected matcher")
	}
	helper, err := DeadcodeHelperBlock()
	if err != nil {
		t.Fatalf("DeadcodeHelperBlock: %v", err)
	}
	tmp := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(tmp, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("go.mod", "module example.com/matcher\n\ngo 1.22\n")
	write("main.go", `package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode"
)

`+helper+`

type Loader struct {
	names map[uint32]string
	pkgs  map[uint32]string
}

func New() *Loader { return &Loader{names: map[uint32]string{}, pkgs: map[uint32]string{}} }

func (l *Loader) Add(i uint32, name, pkg string) {
	l.names[i] = name
	l.pkgs[i] = pkg
}

func (l *Loader) SymName(i uint32) string { return l.names[i] }
func (l *Loader) SymPkg(i uint32) string  { return l.pkgs[i] }

func main() {
	ldr := New()
	ldr.Add(1, "type:github.com/yaklang/yaklang/common/utils/omap.OrderedMap[go.shape.string,*github.com/yaklang/yaklang/common/yak/ssa.Function]", "github.com/yaklang/yaklang/common/utils/omap")
	ldr.Add(2, "type:*github.com/yaklang/yaklang/common/yak/php/parser.Foo[go.shape.string,*github.com/yaklang/yaklang/common/yak/ssa.Function]", "github.com/yaklang/yaklang/common/yak/php/parser")
	ldr.Add(3, "type:*github.com/yaklang/yaklang/common/yak/ssaapi.Program", "github.com/yaklang/yaklang/common/yak/ssaapi")
	ldr.Add(4, "type:*github.com/yaklang/yaklang/common/yak/ssa.Function", "github.com/yaklang/yaklang/common/yak/ssa")
	ldr.Add(5, "type:*github.com/yaklang/yaklang/common/suricata/match.Matcher", "github.com/yaklang/yaklang/common/suricata/match")
	ldr.Add(6, "type:*github.com/yaklang/yaklang/common/yak/suricata/parser.RuleParser", "github.com/yaklang/yaklang/common/yak/suricata/parser")
	ldr.Add(7, "type:github.com/yaklang/yaklang/common/yak/yaklib.Kept", "github.com/yaklang/yaklang/common/yak/yaklib")

	if got := stripGenericArgs(ldr.SymName(1)); got != "type:github.com/yaklang/yaklang/common/utils/omap.OrderedMap" {
		fmt.Printf("stripGenericArgs(omap.Gen) = %q\n", got)
		os.Exit(1)
	}
	if got := stripGenericArgs("a.(*B[c,d[E[F]]]).G"); got != "a.(*B).G" {
		fmt.Printf("stripGenericArgs(nested) = %q\n", got)
		os.Exit(1)
	}

	os.Setenv("YAK_REFLECT_PRUNE_EXCLUDE", "/parser.,common/yak/ssa.,!common/yak/ssaapi.")
	f := LoadYakReflectPruneFilter()
	if f == nil {
		fmt.Println("filter unexpectedly nil")
		os.Exit(1)
	}
	cases := []struct {
		sym  uint32
		want bool
		why  string
	}{
		{1, false, "generic args referencing excluded packages must not match"},
		{2, true, "owning parser package must be pruned"},
		{3, false, "allowlisted package must never be pruned"},
		{4, true, "excluded ssa package must be pruned"},
		{5, false, "suricata runtime is not excluded"},
		{6, true, "parser package must be pruned via SymPkg"},
		{7, false, "unrelated package must not be pruned"},
	}
	for _, c := range cases {
		if got := YakReflectPruneMatch(f, ldr, c.sym); got != c.want {
			fmt.Printf("match(%q, pkg=%q) = %v, want %v (%s)\n", ldr.SymName(c.sym), ldr.SymPkg(c.sym), got, c.want, c.why)
			os.Exit(1)
		}
	}

	// The keep allowlist (allowlist mode) must keep exactly the listed receiver
	// types, including pointer and generic instantiations.
	os.Setenv("YAK_REFLECT_PRUNE_EXCLUDE", "")
	os.Setenv("YAK_REFLECT_PRUNE_KEEP_RULES", "type:github.com/yaklang/yaklang/common/yak/ssaapi.Program\npkg:github.com/yaklang/yaklang/common/yak/yaklib")
	kf := LoadYakReflectPruneFilter()
	if kf == nil {
		fmt.Println("keep allowlist filter unexpectedly nil")
		os.Exit(1)
	}
	keepCases := []struct {
		sym  uint32
		want bool
		why  string
	}{
		{1, true, "type not in allowlist must be pruned"},
		{2, true, "parser type not in allowlist must be pruned"},
		{3, false, "allowlisted pointer receiver type must be kept"},
		{4, true, "ssa type not in allowlist must be pruned"},
		{5, true, "suricata matcher package not in allowlist must be pruned"},
		{6, true, "suricata parser package not in allowlist must be pruned"},
		{7, false, "allowlisted package must be kept"},
	}
	for _, c := range keepCases {
		if got := YakReflectPruneMatch(kf, ldr, c.sym); got != c.want {
			fmt.Printf("allowlist match(%q, pkg=%q) = %v, want %v (%s)\n", ldr.SymName(c.sym), ldr.SymPkg(c.sym), got, c.want, c.why)
			os.Exit(1)
		}
	}
	// Tracked matching must count one hit for the kept type rule and report an
	// unreachable rule for the ones that matched nothing.
	if kf.finish(0, map[string]int{}) == nil {
		fmt.Println("finish did not report unreachable rules")
		os.Exit(1)
	}

	fmt.Println("MATCHER_OK")
}
`)

	cmd := exec.Command("go", "run", ".")
	cmd.Dir = tmp
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run injected matcher: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "MATCHER_OK") {
		t.Fatalf("injected matcher output: %s", out)
	}
}

func buildReflectPruneToolchain(t *testing.T) (wrapperBin, patchedLink string) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain is required")
	}
	tmp := t.TempDir()
	suffix := exeSuffix()

	wrapperBin = filepath.Join(tmp, "reflect-prune-link"+suffix)
	buildWrapper := exec.Command("go", "build", "-o", wrapperBin, ".")
	if out, err := buildWrapper.CombinedOutput(); err != nil {
		t.Fatalf("build wrapper: %v\n%s", err, out)
	}

	patchedLink = filepath.Join(tmp, "patched-link"+suffix)
	prep := exec.Command(wrapperBin, "prepare", "-o", patchedLink)
	if out, err := prep.CombinedOutput(); err != nil {
		t.Fatalf("prepare patched linker: %v\n%s", err, out)
	}
	return wrapperBin, patchedLink
}

// TestLinkFilterCacheIdentity verifies that changing the legacy pattern, the
// keep-file contents or the canonical keep rules changes the linker's -V=full
// identity, so Go's build cache can never reuse a binary pruned with a
// different allowlist.
func TestLinkFilterCacheIdentity(t *testing.T) {
	wrapperBin, patchedLink := buildReflectPruneToolchain(t)
	suffix := exeSuffix()

	version := func(args []string, env ...string) string {
		t.Helper()
		cmd := exec.Command(wrapperBin, args...)
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if !strings.Contains(string(out), "buildID=yak-reflect-prune/") {
			t.Fatalf("unexpected version output: %q", out)
		}
		return string(out)
	}

	keepA := filepath.Join(t.TempDir(), "keep-a.txt")
	keepB := filepath.Join(t.TempDir(), "keep-b.txt")
	if err := os.WriteFile(keepA, []byte("pkg:example.com/a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keepB, []byte("pkg:example.com/b\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	toolDirOut, err := exec.Command("go", "env", "GOTOOLDIR").Output()
	if err != nil {
		t.Fatalf("go env GOTOOLDIR: %v", err)
	}
	stockLink := filepath.Join(strings.TrimSpace(string(toolDirOut)), "link"+suffix)
	if _, err := os.Stat(stockLink); err != nil {
		t.Skipf("stock go linker not found: %v", err)
	}

	probe := func(extra ...string) string {
		args := []string{"exec", "--link", patchedLink}
		args = append(args, extra...)
		args = append(args, "--", stockLink, "-V=full")
		return version(args)
	}

	base := probe("--keep-file", keepA)
	if base != probe("--keep-file", keepA) {
		t.Fatal("identical keep-file settings returned different versions")
	}
	if base == probe("--keep-file", keepB) {
		t.Fatal("different keep-file contents produced the same link cache identity")
	}
	onVersion := probe("--profile", "on")
	if onVersion != probe("--profile", "on") {
		t.Fatal("identical profile settings returned different versions")
	}
	if onVersion == base {
		t.Fatal("the on profile must keep a distinct link cache identity from keep-allowlist mode")
	}
	if probe("--profile", "allowlist") == probe("--profile", "on") {
		t.Fatal("the allowlist profile must not share the on-profile link cache identity")
	}
	if probe("--profile", "allowlist") == probe("--keep-file", keepA) {
		t.Fatal("the allowlist profile must not share a cache identity with a bare --keep-file")
	}
}

// TestAllowlistProfileUsesEmbeddedKeepAllowlist anchors the experimental
// default-prune-all profile on top of the `on` blacklist: `--profile allowlist`
// must resolve to the embedded keep_allowlist.txt rules (never to a pattern
// blacklist), while the on/off pattern profiles stay untouched.
func TestAllowlistProfileUsesEmbeddedKeepAllowlist(t *testing.T) {
	for _, key := range []string{
		"YAK_REFLECT_PRUNE_KEEP_RULES",
		"YAK_REFLECT_PRUNE_KEEP_FILE",
		"YAK_REFLECT_PRUNE_EXCLUDE",
		"YAK_REFLECT_PRUNE_EXCLUDE_FILE",
	} {
		t.Setenv(key, "")
	}

	rules, err := DefaultKeepAllowlist()
	if err != nil {
		t.Fatalf("embedded keep allowlist: %v", err)
	}
	if len(rules) == 0 {
		t.Fatal("embedded keep_allowlist.txt contains no rules")
	}
	if got := FormatKeepAllowlist(rules); got != FormatKeepAllowlist(mustParseKeepAllowlist(t, got)) {
		t.Fatal("embedded keep allowlist is not canonical")
	}

	s, err := resolveLinkFilter(" AllowList ", "")
	if err != nil {
		t.Fatalf("resolve allowlist profile: %v", err)
	}
	if !s.allowlist {
		t.Fatal("--profile allowlist must enable default-prune-all + keep allowlist mode")
	}
	if s.patterns != "" || s.filterFile != "" {
		t.Fatalf("--profile allowlist must not fall back to prune patterns, got %q", s.patterns)
	}
	if want := FormatKeepAllowlist(rules); s.keepRules != want {
		t.Fatal("--profile allowlist must use the embedded keep_allowlist.txt rules")
	}

	// The `on` profile must not regress: it stays pattern based, and allowlist is
	// not a pattern profile.
	for _, profile := range []string{"on"} {
		ts, err := resolveLinkFilter(profile, "")
		if err != nil {
			t.Fatalf("resolve %s: %v", profile, err)
		}
		if ts.allowlist || ts.keepRules != "" || ts.patterns == "" {
			t.Fatalf("%s must stay a pattern-based prune profile: %+v", profile, ts)
		}
	}
	if _, err := ResolveProfilePatterns("allowlist"); err == nil {
		t.Fatal("ResolveProfilePatterns must reject the allowlist profile: it is keep-rule based")
	}
}

func mustParseKeepAllowlist(t *testing.T, raw string) []KeepRule {
	t.Helper()
	rules, err := ParseKeepAllowlist(raw)
	if err != nil {
		t.Fatalf("parse keep allowlist: %v", err)
	}
	return rules
}

func TestEndToEndReflectPrune(t *testing.T) {
	wrapperBin, patchedLink := buildReflectPruneToolchain(t)
	tmp := t.TempDir()
	exeSuffix := exeSuffix()

	// Windows installs the prepared executable as link.exe without -toolexec.
	t.Run("direct linker cache identity", func(t *testing.T) {
		filterFile := filepath.Join(tmp, "direct-link-filter")
		version := func(patterns, fileContents string) string {
			t.Helper()
			if err := os.WriteFile(filterFile, []byte(fileContents), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(patchedLink, "-V=full")
			cmd.Args[0] = "link" + exeSuffix
			cmd.Env = append(os.Environ(), "YAK_REFLECT_PRUNE_EXCLUDE="+patterns, "YAK_REFLECT_PRUNE_EXCLUDE_FILE="+filterFile)
			out, err := cmd.CombinedOutput()
			if err != nil || !strings.HasPrefix(string(out), "link version ") {
				t.Fatalf("direct linker version: %v, %q", err, out)
			}
			return string(out)
		}
		base := version("example.com/first.", "")
		if base != version("example.com/first.", "") {
			t.Fatal("identical direct linker settings returned different versions")
		}
		if base == version("example.com/second.", "") || base == version("example.com/first.", "example.com/third.") {
			t.Fatal("the direct linker cache identity did not change with the effective filter")
		}
	})

	// 3. Create a tiny standalone module with:
	//    - prunedpkg.PrunedType: UnusedExported() (must be pruned) + IfaceMethod() (must survive)
	//    - keptpkg.KeptType: ReflectExported() (must survive and be callable via reflect)
	//    - genericpkg.Box[T].Get(): instantiated with *prunedpkg.PrunedType, so the
	//      linker symbol name carries the excluded package inside "[...]". It must
	//      NOT be pruned (generic type arguments never trigger exclude matches).
	modDir := filepath.Join(tmp, "samplemod")
	for _, dir := range []string{"prunedpkg", "keptpkg", "genericpkg"} {
		if err := os.MkdirAll(filepath.Join(modDir, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(modDir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/samplemod\n\ngo 1.22\n")
	write("prunedpkg/p.go", `package prunedpkg

type PrunedType struct{ V int }

//go:noinline
func (p *PrunedType) UnusedExported() int { return p.V + 42 }

//go:noinline
func (p *PrunedType) IfaceMethod() int { return p.V + 7 }
`)
	write("keptpkg/k.go", `package keptpkg

type KeptType struct{ V int }

//go:noinline
func (k *KeptType) ReflectExported() int { return k.V + 99 }
`)
	write("genericpkg/g.go", `package genericpkg

// Box is a generic container: its instantiated method symbols carry the
// concrete type argument inside "[...]".
type Box[T any] struct{ V T }

//go:noinline
func (b *Box[T]) Get() T { return b.V }
`)
	write("main.go", `package main

import (
	"fmt"
	"os"
	"reflect"

	"example.com/samplemod/genericpkg"
	"example.com/samplemod/keptpkg"
	"example.com/samplemod/prunedpkg"
)

type runner interface {
	IfaceMethod() int
}

//go:noinline
func box(v any) any { return v }

func main() {
	r := box(&prunedpkg.PrunedType{V: 10}).(runner)
	if r.IfaceMethod() != 17 {
		os.Exit(11)
	}
	k := &keptpkg.KeptType{V: 1}
	name := "ReflectExported"
	if len(os.Args) > 99 {
		name = os.Args[99]
	}
	m := reflect.ValueOf(k).MethodByName(name)
	if !m.IsValid() {
		os.Exit(12)
	}
	res := m.Call(nil)
	if res[0].Int() != 100 {
		os.Exit(13)
	}
	// The instantiated generic method must survive pruning: the excluded
	// package only appears inside the generic type argument "[...]".
	gen := &genericpkg.Box[*prunedpkg.PrunedType]{V: &prunedpkg.PrunedType{V: 5}}
	genName := "Get"
	if len(os.Args) > 98 {
		genName = os.Args[98]
	}
	gm := reflect.ValueOf(gen).MethodByName(genName)
	if !gm.IsValid() {
		os.Exit(14)
	}
	if got := gm.Call(nil); got[0].Elem().FieldByName("V").Int() != 5 {
		os.Exit(15)
	}
	fmt.Println("OK")
}
`)

	sampleBin := filepath.Join(tmp, "sample"+exeSuffix)
	reportPath := filepath.Join(tmp, "prune-report.json")
	toolexec := wrapperBin + " exec --link " + patchedLink + " --verbose --"
	buildSample := exec.Command("go", "build", "-toolexec="+toolexec, "-o", sampleBin, ".")
	buildSample.Dir = modDir
	buildSample.Env = append(os.Environ(),
		"YAK_REFLECT_PRUNE_EXCLUDE=example.com/samplemod/prunedpkg.",
		"YAK_REFLECT_PRUNE_REPORT="+reportPath,
	)
	out, err := buildSample.CombinedOutput()
	if err != nil {
		t.Fatalf("build sample with patched linker: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "[reflect-prune] pruned 1 reflect-only exported methods") {
		t.Fatalf("expected verbose prune count = 1, got:\n%s", out)
	}
	if !strings.Contains(string(out), "1  example.com/samplemod/prunedpkg") {
		t.Fatalf("expected per-package verbose prune summary, got:\n%s", out)
	}

	// Machine-readable per-package report: reviewable by CI without log parsing.
	reportBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read per-package prune report: %v", err)
	}
	var report struct {
		TotalPruned     int            `json:"total_pruned"`
		PrunedByPackage map[string]int `json:"pruned_by_package"`
	}
	if err := json.Unmarshal(reportBytes, &report); err != nil {
		t.Fatalf("parse per-package prune report %q: %v", string(reportBytes), err)
	}
	if report.TotalPruned != 1 {
		t.Fatalf("expected report total_pruned = 1, got %d (%s)", report.TotalPruned, string(reportBytes))
	}
	if report.PrunedByPackage["example.com/samplemod/prunedpkg"] != 1 {
		t.Fatalf("expected report pruned_by_package[prunedpkg] = 1, got %s", string(reportBytes))
	}

	// 4. Run sample binary: verifies interface dispatch on prunedpkg and reflect on keptpkg.
	runOut, err := exec.Command(sampleBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run sample binary: %v\n%s", err, runOut)
	}
	if strings.TrimSpace(string(runOut)) != "OK" {
		t.Fatalf("unexpected sample output: %q", string(runOut))
	}

	// Inspect symbols with `go tool nm`: UnusedExported must be gone, IfaceMethod & ReflectExported present.
	nmOut, err := exec.Command("go", "tool", "nm", sampleBin).CombinedOutput()
	if err != nil {
		t.Fatalf("go tool nm: %v\n%s", err, nmOut)
	}
	syms := string(nmOut)
	if strings.Contains(syms, "UnusedExported") {
		t.Fatalf("expected UnusedExported to be pruned, but found in nm output")
	}
	if !strings.Contains(syms, "IfaceMethod") {
		t.Fatalf("expected IfaceMethod to survive (interface method)")
	}
	if !strings.Contains(syms, "ReflectExported") {
		t.Fatalf("expected ReflectExported to survive (keptpkg)")
	}
	// The generic instantiation symbol must still carry the excluded package name
	// inside its type argument (otherwise this test would not exercise the bug).
	if !strings.Contains(syms, "genericpkg.(*Box[*example.com/samplemod/prunedpkg.PrunedType]).Get") {
		t.Fatalf("expected the instantiated generic method symbol to survive; nm output:\n%s", syms)
	}

	// Reuse the output path, wrapper, and Go cache with a different filter.
	restore := exec.Command("go", "build", "-toolexec="+toolexec, "-o", sampleBin, ".")
	restore.Dir = modDir
	restore.Env = append(os.Environ(), "YAK_REFLECT_PRUNE_EXCLUDE=example.com/unused.")
	if out, err := restore.CombinedOutput(); err != nil {
		t.Fatalf("rebuild with a different filter: %v\n%s", err, out)
	}
	nmOut, err = exec.Command("go", "tool", "nm", sampleBin).CombinedOutput()
	if err != nil || !strings.Contains(string(nmOut), "UnusedExported") {
		t.Fatalf("the rebuilt binary still uses the previous pruning filter: %v", err)
	}
}

// TestEndToEndReflectPruneKeepFile is the end-to-end proof for the
// keep-allowlist architecture (`--keep-file`, i.e. default-prune-all + keep
// rules), which is the shared foundation the generated allowlist plugs into:
//
//   - a keep-listed type's method survives reflect.MethodByName AND Method(i);
//   - a non-listed type in the SAME package has its reflect-only method pruned
//     (MethodByName panics, exactly the degradation common/utils.SafeReflect*
//     recovers from);
//   - the JSON report lists kept_by_rule hits and no unreachable rules;
//   - an unreachable keep entry fails the link under --strict-keep.
func TestEndToEndReflectPruneKeepFile(t *testing.T) {
	wrapperBin, patchedLink := buildReflectPruneToolchain(t)
	tmp := t.TempDir()
	suffix := exeSuffix()

	modDir := filepath.Join(tmp, "allowmod")
	if err := os.MkdirAll(filepath.Join(modDir, "allowpkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(modDir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/allowmod\n\ngo 1.22\n")
	write("allowpkg/p.go", `package allowpkg

type KeepType struct{ V int }

//go:noinline
func (k *KeepType) KeepMethod() int { return k.V + 1 }

type OtherType struct{ V int }

// OtherMethod shares KeepMethod's signature: its func-type descriptor survives
// (another kept method references it) but the method BODY is pruned. The linker
// then redirects it to runtime.unreachableMethod, which is the fatal (not
// recoverable) failure mode SafeReflectMethod must detect.
//go:noinline
func (o *OtherType) OtherMethod() int { return o.V + 2 }

type UniqueType struct{ V int }

// UniqueMethod has a unique signature, so pruning removes its method type
// descriptor too and reflect.Type.Method(i) panics with a nil *abi.FuncType.
//go:noinline
func (u *UniqueType) UniqueMethod(x *UniqueType) *UniqueType { return x }
`)
	write("main.go", `package main

import (
	"fmt"
	"os"
	"reflect"
	"runtime"

	"example.com/allowmod/allowpkg"
)

// methodName resolves method names at runtime: a constant string argument to
// MethodByName makes the compiler emit R_USENAMEDMETHOD, which would keep the
// method alive regardless of the keep allowlist.
func methodName(fallback string) string {
	if v := os.Getenv("YAK_SAMPLE_METHOD"); v != "" {
		return v
	}
	return fallback
}

func panics(fn func()) (panicked bool) {
	defer func() {
		if recover() != nil {
			panicked = true
		}
	}()
	fn()
	return false
}

func rawMethod(typ reflect.Type, i int) (m reflect.Method, panicked bool) {
	defer func() {
		if recover() != nil {
			panicked = true
		}
	}()
	return typ.Method(i), false
}

func main() {
	k := &allowpkg.KeepType{V: 1}
	km := reflect.ValueOf(k).MethodByName(methodName("KeepMethod"))
	if !km.IsValid() || km.Call(nil)[0].Int() != 2 {
		fmt.Println("keep method unavailable")
		return
	}
	kt := reflect.TypeOf(k)
	foundByIndex := false
	for i := 0; i < kt.NumMethod(); i++ {
		if kt.Method(i).Name == "KeepMethod" {
			foundByIndex = true
		}
	}
	if !foundByIndex {
		fmt.Println("keep method unavailable via Method(i)")
		return
	}

	// Sentinel case: metadata survives, body is runtime.unreachableMethod.
	ot := reflect.TypeOf(&allowpkg.OtherType{V: 1})
	om, panicked := rawMethod(ot, 0)
	if panicked || !om.Func.IsValid() {
		fmt.Println("expected OtherMethod metadata to survive (sentinel case)")
		return
	}
	fn := runtime.FuncForPC(om.Func.Pointer())
	if fn == nil || fn.Name() != "runtime.unreachableMethod" {
		fmt.Println("expected OtherMethod body to be replaced by runtime.unreachableMethod")
		return
	}
	// Note: calling OtherMethod here would throw the unrecoverable
	// "unreachable method called" error, which is exactly why
	// common/utils.SafeReflectMethod detects the sentinel before returning.

	// Nil-mtype case: Method(i) panics.
	ut := reflect.TypeOf(&allowpkg.UniqueType{V: 1})
	if !panics(func() { ut.Method(0) }) {
		fmt.Println("expected UniqueMethod metadata to be pruned (Method(i) panic)")
		return
	}
	fmt.Println("OK")
}
`)

	keepFile := filepath.Join(tmp, "keep.txt")
	if err := os.WriteFile(keepFile, []byte("# keep exactly one receiver type\n"+
		"type:example.com/allowmod/allowpkg.KeepType\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	reportPath := filepath.Join(tmp, "allowlist-report.json")
	toolexec := wrapperBin + " exec --link " + patchedLink + " --keep-file " + keepFile + " --strict-keep --verbose --"
	sampleBin := filepath.Join(tmp, "allow-sample"+suffix)
	buildSample := exec.Command("go", "build", "-toolexec="+toolexec, "-o", sampleBin, ".")
	buildSample.Dir = modDir
	buildSample.Env = append(os.Environ(),
		"YAK_REFLECT_PRUNE_KEEP_FILE="+keepFile,
		"YAK_REFLECT_PRUNE_REPORT="+reportPath,
	)
	out, err := buildSample.CombinedOutput()
	if err != nil {
		t.Fatalf("build allowlist sample: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "kept") {
		t.Fatalf("expected per-rule keep summary, got:\n%s", out)
	}

	reportBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read allowlist report: %v", err)
	}
	var report struct {
		Mode                 string         `json:"mode"`
		TotalPruned          int            `json:"total_pruned"`
		KeptByRule           map[string]int `json:"kept_by_rule"`
		UnreachableKeepRules []string       `json:"unreachable_keep_rules"`
	}
	if err := json.Unmarshal(reportBytes, &report); err != nil {
		t.Fatalf("parse allowlist report %q: %v", reportBytes, err)
	}
	if report.Mode != "allowlist" {
		t.Fatalf("report mode = %q, want allowlist (%s)", report.Mode, reportBytes)
	}
	if report.KeptByRule["type:example.com/allowmod/allowpkg.KeepType"] < 1 {
		t.Fatalf("expected the keep rule to protect a reachable method, got %s", reportBytes)
	}
	if len(report.UnreachableKeepRules) != 0 {
		t.Fatalf("expected no unreachable keep rules, got %s", reportBytes)
	}
	if report.TotalPruned < 1 {
		t.Fatalf("expected at least OtherMethod to be pruned, got %s", reportBytes)
	}

	runOut, err := exec.Command(sampleBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run allowlist sample: %v\n%s", err, runOut)
	}
	if strings.TrimSpace(string(runOut)) != "OK" {
		t.Fatalf("unexpected allowlist sample output: %q", runOut)
	}

	// An allowlist entry that matches nothing must fail the link loudly.
	deadKeepFile := filepath.Join(tmp, "dead-keep.txt")
	if err := os.WriteFile(deadKeepFile, []byte("type:example.com/allowmod/allowpkg.KeepType\n"+
		"pkg:example.com/allowmod/neverimported\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	strictBin := filepath.Join(tmp, "strict-sample"+suffix)
	strictBuild := exec.Command("go", "build", "-toolexec="+toolexec, "-o", strictBin, ".")
	strictBuild.Dir = modDir
	strictBuild.Env = append(os.Environ(),
		"YAK_REFLECT_PRUNE_KEEP_FILE="+deadKeepFile,
		"YAK_REFLECT_PRUNE_REPORT="+filepath.Join(tmp, "strict-report.json"),
	)
	out, err = strictBuild.CombinedOutput()
	if err == nil {
		t.Fatalf("expected --strict-keep to reject an unreachable keep rule; build succeeded:\n%s", out)
	}
	if !strings.Contains(string(out), "unreachable keep rule") ||
		!strings.Contains(string(out), "pkg:example.com/allowmod/neverimported") {
		t.Fatalf("expected a loud unreachable keep rule failure, got:\n%s", out)
	}
}

func TestCheckPruneReport(t *testing.T) {
	tmp := t.TempDir()
	writeReport := func(name, content string) string {
		t.Helper()
		p := filepath.Join(tmp, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	t.Run("valid report prints sorted top packages", func(t *testing.T) {
		p := writeReport("valid.json", `{
  "mode": "exclude",
  "total_pruned": 35,
  "pruned_by_package": {
    "example.com/b": 10,
    "example.com/a": 10,
    "example.com/top": 15
  }
}`)
		var buf strings.Builder
		if err := checkPruneReport(p, 1, 2, &buf); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		got := buf.String()
		want := "total pruned: 35 (packages: 3)\n      15  example.com/top\n      10  example.com/a\n"
		if got != want {
			t.Fatalf("output mismatch:\ngot:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("zero pruned fails default threshold", func(t *testing.T) {
		p := writeReport("zero.json", `{"mode":"exclude","total_pruned":0,"pruned_by_package":{}}`)
		var buf strings.Builder
		if err := checkPruneReport(p, 1, 10, &buf); err == nil {
			t.Fatal("expected error for total_pruned=0")
		}
		if err := checkPruneReport(p, 0, 10, &buf); err != nil {
			t.Fatalf("expected minPruned=0 to accept zero report, got: %v", err)
		}
	})

	t.Run("empty pruned_by_package fails when minPruned > 0", func(t *testing.T) {
		p := writeReport("empty-map.json", `{"mode":"exclude","total_pruned":5,"pruned_by_package":{}}`)
		var buf strings.Builder
		if err := checkPruneReport(p, 1, 10, &buf); err == nil {
			t.Fatal("expected error when pruned_by_package is empty")
		}
	})

	t.Run("invalid json and missing file fail", func(t *testing.T) {
		p := writeReport("bad.json", `{not json`)
		var buf strings.Builder
		if err := checkPruneReport(p, 1, 10, &buf); err == nil {
			t.Fatal("expected error for invalid JSON")
		}
		if err := checkPruneReport(filepath.Join(tmp, "missing.json"), 1, 10, &buf); err == nil {
			t.Fatal("expected error for missing file")
		}
	})

	t.Run("cli argument validation", func(t *testing.T) {
		if err := runCheckReport(nil); err == nil {
			t.Fatal("expected usage error when report path is omitted")
		}
	})
}
