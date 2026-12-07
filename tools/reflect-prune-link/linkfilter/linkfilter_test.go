package linkfilter

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

type stubSym struct {
	name string
	pkg  string
}

type stubLoader map[uint32]stubSym

func (s stubLoader) SymName(sym uint32) string { return s[sym].name }
func (s stubLoader) SymPkg(sym uint32) string  { return s[sym].pkg }

func (s stubLoader) add(sym uint32, name, pkg string) {
	s[sym] = stubSym{name: name, pkg: pkg}
}

func mustRules(t *testing.T, raw string) []KeepRule {
	t.Helper()
	rules, err := ParseKeepAllowlist(raw)
	if err != nil {
		t.Fatalf("ParseKeepAllowlist(%q): %v", raw, err)
	}
	return rules
}

func TestParseKeepAllowlist(t *testing.T) {
	rules := mustRules(t, `
# comment line
type:example.com/mod/pkg.KeepType
example.com/mod/plain.PlainType
pkg:example.com/mod/exact
example.com/mod/dotstar.*
pkg:example.com/mod/tree/...
example.com/mod/plaintree/...
!type:example.com/mod/legacy.Guarded
type:example.com/mod/generic.Box[go.shape.int]

# duplicate entries must be deduplicated
type:example.com/mod/pkg.KeepType
example.com/mod/pkg.KeepType
`)

	want := []string{
		"type:example.com/mod/pkg.KeepType",
		"type:example.com/mod/plain.PlainType",
		"pkg:example.com/mod/exact",
		"pkg:example.com/mod/dotstar",
		"pkg:example.com/mod/tree/...",
		"pkg:example.com/mod/plaintree/...",
		"type:example.com/mod/legacy.Guarded",
		"type:example.com/mod/generic.Box",
	}
	var got []string
	for _, rule := range rules {
		got = append(got, rule.String())
	}
	if len(got) != len(want) {
		t.Fatalf("parsed %d rules, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("rule %d = %q, want %q", i, got[i], want[i])
		}
	}

	// Round-trip through the canonical format.
	again := mustRules(t, FormatKeepAllowlist(rules))
	if len(again) != len(rules) {
		t.Fatalf("format round-trip lost rules: %d != %d", len(again), len(rules))
	}
	for i := range rules {
		if again[i].String() != rules[i].String() {
			t.Errorf("round-trip rule %d = %q, want %q", i, again[i].String(), rules[i].String())
		}
	}

	// A bare package path (no type-like trailing element) stays a package rule.
	if r, err := ParseKeepRule("github.com/yaklang/yaklang/common/yak/yaklib"); err != nil || r.Kind != KeepRulePackage {
		t.Errorf("bare package path parsed as %v/%v, want package rule", r, err)
	}
	if r, err := ParseKeepRule("fmt"); err != nil || r.Kind != KeepRulePackage || r.Package != "fmt" {
		t.Errorf("stdlib package parsed as %v/%v, want pkg:fmt", r, err)
	}
}

func TestParseKeepAllowlistRejectsInvalidRules(t *testing.T) {
	for _, raw := range []string{
		"type:example.com/mod",          // missing type name
		"type:.NoPackage",               // missing package
		"pkg:",                          // empty package
		"pkg:has space/x",               // invalid package
		"pkg:*",                         // wildcard package
		"type:example.com/mod.Bad/Type", // slash in type name
		"type:example.com/mod.*",        // wildcard type name
		"pkg:example.com/mod/*",         // wildcard in the middle
	} {
		if _, err := ParseKeepAllowlist(raw); err == nil {
			t.Errorf("expected %q to be rejected", raw)
		}
	}
}

func TestKeepRuleMatcher(t *testing.T) {
	ldr := stubLoader{}
	ldr.add(1, "type:example.com/mod/pkg.KeepType", "example.com/mod/pkg")
	ldr.add(2, "type:*example.com/mod/pkg.KeepType", "example.com/mod/pkg")
	ldr.add(3, "type:example.com/mod/pkg.KeepType[go.shape.int]", "example.com/mod/pkg")
	ldr.add(4, "type:*example.com/mod/pkg.OtherType", "example.com/mod/pkg")
	ldr.add(5, "type:example.com/mod/pkg/sub.SubType", "example.com/mod/pkg/sub")
	ldr.add(6, "type:example.com/mod/exact.ExactOnly", "example.com/mod/exact")
	ldr.add(7, "type:example.com/mod/tree.Needle", "example.com/mod/tree")
	ldr.add(8, "type:example.com/mod/tree/sub.Deep", "example.com/mod/tree/sub")
	ldr.add(9, "type:example.com/mod/treehouse.NotUnder", "example.com/mod/treehouse")

	t.Run("exact type rule keeps T, *T and generics but not siblings", func(t *testing.T) {
		f := newTestFilter("type:example.com/mod/pkg.KeepType")
		for _, sym := range []uint32{1, 2, 3} {
			if YakReflectPruneMatch(f, ldr, sym) {
				t.Errorf("%q: exact type rule did not keep the receiver type", ldr.SymName(sym))
			}
		}
		if !YakReflectPruneMatch(f, ldr, 4) {
			t.Errorf("%q: sibling type in the same package must be pruned", ldr.SymName(4))
		}
	})

	t.Run("exact package rule does not leak into subpackages", func(t *testing.T) {
		f := newTestFilter("pkg:example.com/mod/pkg")
		if YakReflectPruneMatch(f, ldr, 1) {
			t.Errorf("exact package rule pruned a kept package symbol")
		}
		if !YakReflectPruneMatch(f, ldr, 5) {
			t.Errorf("exact package rule must not keep subpackage symbols")
		}
	})

	t.Run("package subtree rule covers subpackages", func(t *testing.T) {
		f := newTestFilter("pkg:example.com/mod/tree/...")
		for _, sym := range []uint32{7, 8} {
			if YakReflectPruneMatch(f, ldr, sym) {
				t.Errorf("%q: subtree rule did not keep the package", ldr.SymName(sym))
			}
		}
		if !YakReflectPruneMatch(f, ldr, 9) {
			t.Errorf("subtree rule leaked to a prefix-similar package %q", ldr.SymName(9))
		}
	})

	t.Run("all methods prune by default", func(t *testing.T) {
		f := newTestFilter("")
		if f == nil {
			t.Fatal("filter is nil")
		}
		for i := uint32(1); i <= 9; i++ {
			if !YakReflectPruneMatch(f, ldr, i) {
				t.Errorf("%q: unlisted symbol must be pruned in allowlist mode", ldr.SymName(i))
			}
		}
	})

	t.Run("legacy exclude patterns still work", func(t *testing.T) {
		t.Setenv("YAK_REFLECT_PRUNE_EXCLUDE", "/parser.,!example.com/mod/pkg.")
		f := LoadYakReflectPruneFilter()
		if f == nil {
			t.Fatal("legacy exclude filter is nil")
		}
		parser := stubLoader{}
		parser.add(1, "example.com/mod/parser.(*Rule).Parse", "example.com/mod/parser")
		if !YakReflectPruneMatch(f, parser, 1) {
			t.Error("legacy exclude pattern did not prune the parser symbol")
		}
		if YakReflectPruneMatch(f, ldr, 4) {
			t.Error("legacy allow override was ignored")
		}
	})
}

func TestStrictKeepReportsUnreachableRules(t *testing.T) {
	ldr := stubLoader{}
	ldr.add(1, "type:example.com/mod/pkg.KeepType", "example.com/mod/pkg")

	tmp := t.TempDir()
	reportPath := filepath.Join(tmp, "report.json")
	t.Setenv("YAK_REFLECT_PRUNE_KEEP_RULES", FormatKeepAllowlist(mustRules(t, `
type:example.com/mod/pkg.KeepType
pkg:example.com/mod/unreachable
pkg:example.com/mod/dead/...
`)))
	t.Setenv("YAK_REFLECT_PRUNE_REPORT", reportPath)
	t.Setenv("YAK_REFLECT_PRUNE_STRICT_KEEP", "1")

	f := LoadYakReflectPruneFilter()
	if f == nil {
		t.Fatal("allowlist filter is nil")
	}
	if !f.all {
		t.Fatal("allowlist mode must imply prune-all")
	}
	if YakReflectPruneMatchTracked(f, ldr, 1) {
		t.Fatal("keep rule did not keep the reachable type")
	}

	unreachable := f.finish(0, map[string]int{"example.com/mod/pkg": 0})
	if len(unreachable) != 2 {
		t.Fatalf("unreachable = %v, want 2 entries", unreachable)
	}
	if unreachable[0] != "pkg:example.com/mod/dead/..." || unreachable[1] != "pkg:example.com/mod/unreachable" {
		t.Fatalf("unreachable = %v", unreachable)
	}

	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var report struct {
		Mode                 string         `json:"mode"`
		KeepRules            int            `json:"keep_rules"`
		KeptByRule           map[string]int `json:"kept_by_rule"`
		UnreachableKeepRules []string       `json:"unreachable_keep_rules"`
		StrictKeep           bool           `json:"strict_keep"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("parse report %q: %v", data, err)
	}
	if report.Mode != "allowlist" || report.KeepRules != 3 || !report.StrictKeep {
		t.Fatalf("unexpected report header: %+v", report)
	}
	if report.KeptByRule["type:example.com/mod/pkg.KeepType"] != 1 {
		t.Errorf("kept_by_rule = %v, want 1 hit for the reachable rule", report.KeptByRule)
	}
	if report.KeptByRule["pkg:example.com/mod/unreachable"] != 0 {
		t.Errorf("kept_by_rule = %v, want 0 hits for the unreachable rule", report.KeptByRule)
	}
	if len(report.UnreachableKeepRules) != 2 {
		t.Errorf("unreachable_keep_rules = %v", report.UnreachableKeepRules)
	}

	// FilterReachableKeepRules exposes the same validation to allowlist
	// generators without running the linker.
	reachable, dead := FilterReachableKeepRules(f.keepRules, report.KeptByRule)
	if len(reachable) != 1 || reachable[0].String() != "type:example.com/mod/pkg.KeepType" {
		t.Errorf("reachable = %v", reachable)
	}
	if len(dead) != 2 {
		t.Errorf("dead = %v", dead)
	}
}

func TestLoadYakReflectPruneFilterKeepFile(t *testing.T) {
	dir := t.TempDir()
	keepFile := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(keepFile, []byte("pkg:example.com/mod/pkg\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YAK_REFLECT_PRUNE_KEEP_FILE", keepFile)
	f := LoadYakReflectPruneFilter()
	if f == nil || len(f.keepRules) != 1 || f.keepRules[0].String() != "pkg:example.com/mod/pkg" {
		t.Fatalf("keep file rules not loaded: %+v", f)
	}
	if !f.all {
		t.Fatal("keep-file mode must imply prune-all")
	}
}

func TestFilterReachableKeepRulesOrdering(t *testing.T) {
	rules := mustRules(t, "pkg:a.example/x\npkg:b.example/y\n")
	reachable, unreachable := FilterReachableKeepRules(rules, map[string]int{"pkg:b.example/y": 3})
	var got []string
	for _, r := range reachable {
		got = append(got, r.String())
	}
	sort.Strings(got)
	if len(got) != 1 || got[0] != "pkg:b.example/y" {
		t.Fatalf("reachable = %v", got)
	}
	if len(unreachable) != 1 || unreachable[0].String() != "pkg:a.example/x" {
		t.Fatalf("unreachable = %v", unreachable)
	}
}

func newTestFilter(rawRules ...string) *YakReflectPruneFilter {
	rules, err := ParseKeepAllowlist(joinLines(rawRules))
	if err != nil || len(rules) == 0 {
		// An empty rule list still means "prune all" in allowlist mode, which is
		// what these sub-tests exercise for the default-prune-all case.
		rules = nil
	}
	return &YakReflectPruneFilter{
		all:       true,
		keepRules: rules,
		ruleHits:  make([]int, len(rules)),
	}
}

func joinLines(lines []string) string {
	out := ""
	for _, line := range lines {
		out += line + "\n"
	}
	return out
}

// ---------------------------------------------------------------------------
// Reflection-time allowlist view (documentation / autocomplete filtering).
//
// These tests pin AllowsReflectType to the exact linker semantics: T and *T,
// generic instantiations, exact package rules and package subtree rules. A
// drift here would make doc.gob.zst advertise methods that the released
// `-profile allowlist` binary prunes.
// ---------------------------------------------------------------------------

// KeepAllowlistBox is a generic test type so generic-argument stripping can be
// verified against a real reflect.Type identity.
type KeepAllowlistBox[T any] struct {
	Value T
}

func testPkgPath(t *testing.T, typ reflect.Type) string {
	t.Helper()
	pkg := typ.PkgPath()
	if pkg == "" {
		t.Fatalf("%s has no package path", typ)
	}
	return pkg
}

func TestReflectAllowlistTypeRules(t *testing.T) {
	self := reflect.TypeOf(KeepAllowlistBox[int]{})
	pkgPath := testPkgPath(t, self)

	allowlist := NewReflectAllowlist(mustRules(t, "type:"+pkgPath+".KeepAllowlistBox"))
	if allowlist == nil {
		t.Fatal("allowlist is nil")
	}
	for _, typ := range []reflect.Type{
		self,
		reflect.PointerTo(self),
		reflect.TypeOf(KeepAllowlistBox[string]{}),
		reflect.PointerTo(reflect.TypeOf(KeepAllowlistBox[string]{})),
	} {
		if !allowlist.AllowsReflectType(typ) {
			t.Errorf("%s: type rule must keep T, *T and generic instantiations", typ)
		}
	}
	if allowlist.AllowsReflectType(reflect.TypeOf(time.Time{})) {
		t.Error("type rule leaked to an unrelated named type")
	}
}

func TestReflectAllowlistPackageRules(t *testing.T) {
	httpHeader := reflect.TypeOf(http.Header{})
	urlValue := reflect.TypeOf(url.URL{})

	t.Run("exact package rule", func(t *testing.T) {
		allowlist := NewReflectAllowlist(mustRules(t, "pkg:net/http"))
		if !allowlist.AllowsReflectType(httpHeader) {
			t.Error("exact package rule must keep net/http types")
		}
		if !allowlist.AllowsReflectType(reflect.PointerTo(httpHeader)) {
			t.Error("exact package rule must keep *T")
		}
		if allowlist.AllowsReflectType(urlValue) {
			t.Error("exact package rule must not leak into subpackages")
		}
		if !allowlist.AllowsPackage("net/http") || allowlist.AllowsPackage("net/http/httputil") {
			t.Error("AllowsPackage(exact) semantics drifted")
		}
	})

	t.Run("subtree package rule", func(t *testing.T) {
		allowlist := NewReflectAllowlist(mustRules(t, "pkg:net/..."))
		for _, typ := range []reflect.Type{httpHeader, urlValue, reflect.TypeOf(net.IP{})} {
			if !allowlist.AllowsReflectType(typ) {
				t.Errorf("%s: subtree rule must keep the package and subpackages", typ)
			}
		}
		if allowlist.AllowsReflectType(reflect.TypeOf(time.Time{})) {
			t.Error("subtree rule leaked to an unrelated package")
		}
		if !allowlist.AllowsPackage("net/http") || allowlist.AllowsPackage("network") {
			t.Error("AllowsPackage(subtree) semantics drifted")
		}
	})
}

func TestReflectAllowlistAlwaysKeepsInterfacesAndUnnamedTypes(t *testing.T) {
	allowlist := NewReflectAllowlist(mustRules(t, "pkg:net/http"))
	for _, typ := range []reflect.Type{
		reflect.TypeOf((*error)(nil)).Elem(),
		reflect.TypeOf((*io.Reader)(nil)).Elem(),
		reflect.TypeOf((*http.RoundTripper)(nil)).Elem(),
		reflect.PointerTo(reflect.TypeOf((*io.Reader)(nil)).Elem()),
		reflect.TypeOf([]string{}),
		reflect.TypeOf(map[string]int{}),
		reflect.TypeOf(func() string { return "" }),
		reflect.TypeOf(struct{ A int }{}),
		nil,
	} {
		if !allowlist.AllowsReflectType(typ) {
			t.Errorf("%v: interfaces and unnamed types must never be filtered", typ)
		}
	}
}

func TestReflectAllowlistDisabledAllowsEverything(t *testing.T) {
	var nilAllowlist *ReflectAllowlist
	if nilAllowlist.Len() != 0 || nilAllowlist.Rules() != nil {
		t.Error("nil allowlist must be inert")
	}
	if NewReflectAllowlist(nil) != nil || NewReflectAllowlist([]KeepRule{}) != nil {
		t.Error("empty rule set must disable filtering")
	}
	typ := reflect.TypeOf(time.Time{})
	for _, allowlist := range []*ReflectAllowlist{nilAllowlist, NewReflectAllowlist(nil)} {
		if !allowlist.AllowsReflectType(typ) || !allowlist.AllowsPackage("time") {
			t.Error("disabled allowlist must allow every type/package")
		}
	}
}

func TestLoadReflectAllowlistFile(t *testing.T) {
	dir := t.TempDir()
	keepFile := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(keepFile, []byte("# comment\npkg:net/http\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	allowlist, err := LoadReflectAllowlist(keepFile)
	if err != nil {
		t.Fatalf("LoadReflectAllowlist: %v", err)
	}
	if allowlist.Len() != 1 {
		t.Fatalf("rules = %d, want 1", allowlist.Len())
	}
	if !allowlist.AllowsReflectType(reflect.TypeOf(http.Header{})) {
		t.Error("loaded package rule did not keep net/http types")
	}
	if _, err := LoadReflectAllowlist(filepath.Join(dir, "missing.txt")); err == nil {
		t.Error("missing allowlist file must be an error")
	}
}
