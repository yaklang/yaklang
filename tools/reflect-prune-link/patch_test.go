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
	if !strings.Contains(s, "yakReflectFilter.match(d.ldr, m.src)") {
		t.Fatalf("patched source missing yakReflectFilter.match call")
	}
	if !strings.Contains(s, "loadYakReflectPruneFilter()") {
		t.Fatalf("patched source missing loadYakReflectPruneFilter()")
	}
	if !strings.Contains(s, "YAK_REFLECT_PRUNE_REPORT") {
		t.Fatalf("patched source missing YAK_REFLECT_PRUNE_REPORT support")
	}
	if !strings.Contains(s, "pruned_by_package") {
		t.Fatalf("patched source missing per-package prune report")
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

func TestDefaultProfilesProtectScriptReflectedPackages(t *testing.T) {
	protected := []string{
		"yaklib",
		"ssaapi",
		"schema",
		"ypb",
		"goja",
		"pcapx",
		"gopacket",
		"gvisor",
		"javajive",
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

// TestTier2ProtectsScriptReachableReflectionPackages anchors the explicit
// allowlist guards that keep the runtime types reflected by yak2ssa, yakvm and
// the documentation helper reflectable. The corresponding excludes caused real
// CI anchor panics (ssa/ssaapi/suricata/omap/antlr/go-rod).
func TestTier2ProtectsScriptReachableReflectionPackages(t *testing.T) {
	patterns := DefaultProfiles["tier2"]
	if len(patterns) == 0 {
		t.Fatalf("tier2 profile is empty")
	}

	guarded := []string{
		"!common/yak/ssa.",
		"!common/yak/ssaapi.",
		"!common/suricata/config.",
		"!common/suricata/engine.",
		"!common/suricata/match.",
		"!common/suricata/pcre.",
		"!common/utils/omap.",
		"!github.com/yaklang/antlr/v4.",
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
			t.Errorf("tier2 must explicitly protect %q (pruning it panics the reflection anchors), got %v", want, patterns)
		}
	}

	// Broad excludes that previously pruned script-reachable runtime types must
	// not come back (only the generated suricata rule parser may be pruned).
	banned := []string{
		"common/yak/ssa.",
		"common/suricata",
		"common/utils/omap",
		"common/utils/dbcache",
		"common/bin-parser",
		"github.com/go-rod/rod",
		"github.com/yaklang/antlr/v4.",
	}
	for _, pat := range patterns {
		if strings.HasPrefix(pat, "!") {
			continue
		}
		for _, bad := range banned {
			if pat == bad {
				t.Errorf("tier2 must not exclude script-reachable package pattern %q", pat)
			}
		}
		if strings.HasPrefix(pat, "common/suricata") && pat != "common/suricata/parser." {
			t.Errorf("tier2 must only prune the generated suricata rule parser, got %q", pat)
		}
	}
}

// TestInjectedMatcherStripsGenericArgs compiles the *injected* linker helper
// (deadcodeHelperBlock) against stub loader types and verifies the matching
// semantics that the deadcode patch relies on:
//
//   - generic type arguments inside "[...]" never trigger exclude matches, and
//   - an allowlisted package (by symbol name or SymPkg) is never pruned.
func TestInjectedMatcherStripsGenericArgs(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain is required to exercise the injected matcher")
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
	write("loader/loader.go", `package loader

type Sym int

type Loader struct {
	names map[Sym]string
	pkgs  map[Sym]string
}

func New() *Loader { return &Loader{names: map[Sym]string{}, pkgs: map[Sym]string{}} }

func (l *Loader) Add(i Sym, name, pkg string) {
	l.names[i] = name
	l.pkgs[i] = pkg
}

func (l *Loader) SymName(i Sym) string { return l.names[i] }
func (l *Loader) SymPkg(i Sym) string  { return l.pkgs[i] }
`)

	// The helper block is the exact source appended to cmd/link's deadcode.go.
	write("main.go", `package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"example.com/matcher/loader"
)

`+deadcodeHelperBlock+`

func main() {
	ldr := loader.New()
	ldr.Add(1, "github.com/yaklang/yaklang/common/utils/omap.(*OrderedMap[string,*github.com/yaklang/yaklang/common/yak/ssa.Function]).Get", "github.com/yaklang/yaklang/common/utils/omap")
	ldr.Add(2, "github.com/yaklang/yaklang/common/yak/php/parser.(*Foo[string,*github.com/yaklang/yaklang/common/yak/ssa.Function]).Visit", "github.com/yaklang/yaklang/common/yak/php/parser")
	ldr.Add(3, "github.com/yaklang/yaklang/common/yak/ssaapi.(*Program).Program", "github.com/yaklang/yaklang/common/yak/ssaapi")
	ldr.Add(4, "github.com/yaklang/yaklang/common/yak/ssa.(*Function).GetBlocks", "github.com/yaklang/yaklang/common/yak/ssa")
	ldr.Add(5, "github.com/yaklang/yaklang/common/suricata/match.(*Matcher).Match", "github.com/yaklang/yaklang/common/suricata/match")
	ldr.Add(6, "github.com/yaklang/yaklang/common/suricata/parser.(*RuleParser).Parse", "github.com/yaklang/yaklang/common/yak/suricata/parser")
	ldr.Add(7, "github.com/yaklang/yaklang/common/yak/yaklib.Kept", "github.com/yaklang/yaklang/common/yak/yaklib")

	if got := stripGenericArgs(ldr.SymName(1)); got != "github.com/yaklang/yaklang/common/utils/omap.(*OrderedMap).Get" {
		fmt.Printf("stripGenericArgs(omap.Gen) = %q\\n", got)
		os.Exit(1)
	}
	if got := stripGenericArgs("a.(*B[c,d[E[F]]]).G"); got != "a.(*B).G" {
		fmt.Printf("stripGenericArgs(nested) = %q\\n", got)
		os.Exit(1)
	}

	os.Setenv("YAK_REFLECT_PRUNE_EXCLUDE", "/parser.,common/yak/ssa.,!common/yak/ssaapi.")
	f := loadYakReflectPruneFilter()
	if f == nil {
		fmt.Println("filter unexpectedly nil")
		os.Exit(1)
	}
	cases := []struct {
		sym  loader.Sym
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
		if got := f.match(ldr, c.sym); got != c.want {
			fmt.Printf("match(%q, pkg=%q) = %v, want %v (%s)\\n", ldr.SymName(c.sym), ldr.SymPkg(c.sym), got, c.want, c.why)
			os.Exit(1)
		}
	}

	// A package-level allow must win even when the symbol name looks excluded.
	ldr.Add(8, "github.com/yaklang/yaklang/common/yak/ssa.(*Waiter).Wait", "github.com/yaklang/yaklang/common/yak/ssaapi")
	if f.match(ldr, 8) {
		fmt.Println("SymPkg allowlist override was ignored")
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

func TestEndToEndReflectPrune(t *testing.T) {
	tmp := t.TempDir()
	exeSuffix := ""
	if runtime.GOOS == "windows" {
		exeSuffix = ".exe"
	}

	// 1. Build this wrapper binary.
	wrapperBin := filepath.Join(tmp, "reflect-prune-link"+exeSuffix)
	buildWrapper := exec.Command("go", "build", "-o", wrapperBin, ".")
	if out, err := buildWrapper.CombinedOutput(); err != nil {
		t.Fatalf("build wrapper: %v\n%s", err, out)
	}

	// 2. Prepare patched linker.
	patchedLink := filepath.Join(tmp, "patched-link"+exeSuffix)
	prep := exec.Command(wrapperBin, "prepare", "-o", patchedLink)
	if out, err := prep.CombinedOutput(); err != nil {
		t.Fatalf("prepare patched linker: %v\n%s", err, out)
	}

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
	if err := os.MkdirAll(filepath.Join(modDir, "prunedpkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(modDir, "keptpkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(modDir, "genericpkg"), 0o755); err != nil {
		t.Fatal(err)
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
