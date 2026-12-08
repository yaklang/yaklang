package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/tools/reflect-prune-link/linkfilter"
)

func TestScanRepositoryDirectivesAndGormHooks(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, "go.mod", "module example.com/testmod\n\ngo 1.22\n")
	writeFile(t, repo, "pkg/a.go", `// Package pkg exercises the co-located directives.
//
//yak:reflect-keep pkg:github.com/acme/widget/... # raw reflection bridge
package pkg

//yak:reflect-keep: public script API crossing an any boundary
type Kept struct{}

//yak:reflect-keep type:os.ProcessState -- process state exposed by exec.Cmd
type KeptRule struct{}

//yak:reflect-deny: engine internals must never leak
type Denied struct{}

type Model struct{}

func (Model) BeforeSave() error                     { return nil }
func (*Model) TableName() string                    { return "models" }
func (Model) NotAHook()                             {}
func (m *Model) AfterCreate() error                  { return nil }
func (m *Model) beforeSaveUnexported()               {}
`)
	writeFile(t, repo, "engine/engine.go", `//yak:reflect-deny-pkg subtree # raw bytecode engine
package engine
`)
	writeFile(t, repo, "engine/isolated/doc.go", `package isolated

//yak:reflect-deny-pkg
type node struct{}
`)
	writeFile(t, repo, "pkg/skip_test.go", `package pkg

//yak:reflect-keep: test files are skipped
type TestOnly struct{}
`)
	writeFile(t, repo, "tools/skip.go", `package tools

//yak:reflect-keep: tools are skipped
type ToolType struct{}
`)

	scan, err := ScanRepository(repo, "example.com/testmod")
	if err != nil {
		t.Fatalf("ScanRepository: %v", err)
	}

	if _, ok := scan.Types["type:example.com/testmod/pkg.Kept"]; !ok {
		t.Fatalf("Kept type declaration not indexed: %#v", scan.Types)
	}
	if len(scan.Types) != 5 {
		t.Fatalf("expected 5 type declarations (Kept, KeptRule, Denied, Model, node), got %d: %#v", len(scan.Types), scan.Types)
	}
	if _, ok := scan.Types["type:example.com/testmod/pkg.TestOnly"]; ok {
		t.Errorf("test files must be skipped")
	}
	if _, ok := scan.Types["type:example.com/testmod/tools.ToolType"]; ok {
		t.Errorf("tools/ must be skipped")
	}

	if !scan.Directives.Kept("example.com/testmod/pkg", "Kept") {
		t.Errorf("//yak:reflect-keep not detected")
	}
	dir, ok := scan.Directives.Lookup("example.com/testmod/pkg", "Kept")
	if !ok || !strings.Contains(dir.Reason, "public script API") {
		t.Errorf("directive reason not captured: %#v", dir)
	}
	// A `//yak:reflect-keep <rule>` comment keeps the rule, never the annotated
	// type implicitly.
	if scan.Directives.Kept("example.com/testmod/pkg", "KeptRule") {
		t.Errorf("rule-form directive must not keep the annotated type")
	}
	if !scan.Directives.Denied("example.com/testmod/pkg", "Denied") {
		t.Errorf("//yak:reflect-deny not detected")
	}

	keepRules := scan.Directives.KeepRules()
	byKey := make(map[string]Rule, len(keepRules))
	for _, rule := range keepRules {
		byKey[rule.Key()] = rule
	}
	for _, want := range []string{
		"type:example.com/testmod/pkg.Kept",
		"type:os.ProcessState",
		"pkg:github.com/acme/widget/...",
	} {
		rule, ok := byKey[want]
		if !ok {
			t.Fatalf("missing keep rule %q in %#v", want, byKey)
		}
		if len(rule.Details) == 0 || !strings.Contains(rule.Details[0], "pkg/") && want == "type:example.com/testmod/pkg.Kept" {
			t.Errorf("rule %q missing source location: %#v", want, rule.Details)
		}
		if rule.Source != SourceDirective {
			t.Errorf("rule %q source = %s", want, rule.Source)
		}
	}
	if len(keepRules) != 3 {
		t.Fatalf("keep rules = %d, want 3: %#v", len(keepRules), byKey)
	}
	// The `--`/`#` suffix is the human reason and the file:line is recorded.
	processState := byKey["type:os.ProcessState"]
	detail := strings.Join(processState.Details, "; ")
	if !strings.Contains(detail, "process state exposed by exec.Cmd") || !strings.Contains(detail, "pkg/a.go:") {
		t.Errorf("rule detail = %q, want reason + file:line", detail)
	}
	widget := byKey["pkg:github.com/acme/widget/..."]
	if detail := strings.Join(widget.Details, "; "); !strings.Contains(detail, "raw reflection bridge") {
		t.Errorf("package rule detail = %q, want the # reason", detail)
	}

	// //yak:reflect-deny-pkg [subtree] declarations are indexed per package.
	if len(scan.DenyPackages) != 2 {
		t.Fatalf("deny packages = %#v, want 2", scan.DenyPackages)
	}
	denies := make(map[string]PackageDeny, len(scan.DenyPackages))
	for _, deny := range scan.DenyPackages {
		denies[deny.Package] = deny
	}
	if deny, ok := denies["example.com/testmod/engine"]; !ok || !deny.Subtree {
		t.Errorf("subtree deny not detected: %#v", scan.DenyPackages)
	} else if !strings.Contains(deny.Describe(), "subtree") || !strings.Contains(deny.Describe(), "raw bytecode engine") {
		t.Errorf("deny describe = %q", deny.Describe())
	}
	if deny, ok := denies["example.com/testmod/engine/isolated"]; !ok || deny.Subtree {
		t.Errorf("exact deny not detected: %#v", scan.DenyPackages)
	}

	// Explicit keeps override the self-declared deny.
	wall := NewBoundaryWall("example.com/testmod", scan.DenyPackages...)
	if !wall.Blocks("example.com/testmod/engine/isolated") {
		t.Errorf("self-declared deny must block the package")
	}
	override := DirectiveSet{explicit: map[string]*ExplicitKeep{
		"type:example.com/testmod/engine/isolated.node": {
			Rule: linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: "example.com/testmod/engine/isolated", Type: "node"},
		},
	}}
	if !override.Kept("example.com/testmod/engine/isolated", "node") {
		t.Fatalf("explicit keep must be reported as kept")
	}

	hooks := scan.GormHookTypes["type:example.com/testmod/pkg.Model"]
	if len(hooks) != 3 {
		t.Fatalf("gorm hooks = %v, want BeforeSave/TableName/AfterCreate", hooks)
	}
	for _, want := range []string{"BeforeSave", "TableName", "AfterCreate"} {
		if !containsString(hooks, want) {
			t.Errorf("gorm hooks %v missing %q", hooks, want)
		}
	}
	if containsString(hooks, "NotAHook") || containsString(hooks, "beforeSaveUnexported") {
		t.Errorf("non-hook methods must not be detected: %v", hooks)
	}

	rules := scan.GormHookRules()
	if len(rules) != 1 || rules[0].Key() != "type:example.com/testmod/pkg.Model" {
		t.Fatalf("gorm rules = %#v", rules)
	}
}

func TestBoundaryWallIsGeneric(t *testing.T) {
	module := "github.com/example/app"
	wall := NewBoundaryWall(module,
		PackageDeny{Package: module + "/common/engine", File: "common/engine/doc.go", Line: 3},
		PackageDeny{Package: module + "/common/transport/proto", Subtree: true, File: "common/transport/proto/doc.go", Line: 2},
	)

	blocked := []string{
		module + "/common/engine",                         // self-declared exact
		module + "/common/transport/proto",                // self-declared subtree root
		module + "/common/transport/proto/nested/v1",      // subtree
		module + "/common/yak/antlr4go/parser",            // structural: generated parser
		module + "/common/yak/antlr4go/parser/internal/x", // structural
		module + "/common/utils/internal",                 // structural: internal
		module + "/common/utils/internal/deep",            // structural
		"github.com/third-party/lib",                      // external module
		"github.com/third-party/lib/sub",                  // external module
		"golang.org/x/text/encoding",                      // external module
		"gopkg.in/yaml.v3",                                // external module
		"google.golang.org/protobuf/reflect/protoreflect", // external module
	}
	for _, pkg := range blocked {
		if !wall.Blocks(pkg) {
			t.Errorf("expected wall to block %q", pkg)
		}
		if reason := wall.BlockReason(pkg); reason == "" {
			t.Errorf("expected a block reason for %q", pkg)
		}
	}
	allowed := []string{
		module,
		module + "/common/utils",
		module + "/common/engine/sub", // exact deny does not cover subpackages
		module + "/common/yak/ssaapi",
		"time",
		"os",
		"net/http",
		"regexp",
		"bytes",
		"reflect",
		"internal/abi",
	}
	for _, pkg := range allowed {
		if wall.Blocks(pkg) {
			t.Errorf("expected wall to allow %q (%s)", pkg, wall.BlockReason(pkg))
		}
	}

	// A `//yak:reflect-keep <rule>` declaration overrides every wall entry,
	// including a self-declared deny and an external third-party module.
	directives := DirectiveSet{explicit: map[string]*ExplicitKeep{
		"pkg:github.com/acme/widget/...": {
			Rule: linkfilter.KeepRule{Kind: linkfilter.KeepRulePackageSubtree, Package: "github.com/acme/widget"},
		},
		"type:" + module + "/common/engine.Blocked": {
			Rule: linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: module + "/common/engine", Type: "Blocked"},
		},
	}}
	if !directives.Kept("github.com/acme/widget/sub", "Widget") {
		t.Errorf("package keep must override an external-module block")
	}
	if !directives.Kept(module+"/common/engine", "Blocked") {
		t.Errorf("type keep must override a self-declared deny")
	}
	if directives.Kept(module+"/common/engine", "Other") {
		t.Errorf("type keep must not keep unrelated types")
	}
}

// Synthetic type graph: Root -> (method) -> Hop1 -> (method) -> Hop2 -> (method) -> Hop3.
// Root also has an exported struct field of type FieldOnly, which must never
// be emitted (the generator must not crawl struct fields).
type genDepth3 struct{}

func (*genDepth3) Hop3() {}

type genDepth2 struct{}

func (*genDepth2) Hop2() *genDepth3 { return nil }

type genDepth1 struct{}

func (*genDepth1) Hop1() *genDepth2 { return nil }

type genFieldOnly struct{}

func (*genFieldOnly) NotReached() {}

type genDepth0 struct {
	Field genFieldOnly
}

func (*genDepth0) Hop0() *genDepth1 { return nil }

// genCallbackArg is only reachable as a callback parameter type.
type genCallbackArg struct{}

func (*genCallbackArg) Arg() {}

// genCallbackReturn is a callback return type and must not be treated as a
// callback parameter.
type genCallbackReturn struct{}

func (*genCallbackReturn) Ret() {}

type genDenied struct{}

func (*genDenied) Denied() {}

func TestRuntimeDepthLimitAndNoStructFieldCrawling(t *testing.T) {
	directives := DirectiveSet{byKey: map[string]*Directive{
		"type:" + reflect.TypeOf(genDenied{}).PkgPath() + ".genDenied": {
			TypeKey: "type:" + reflect.TypeOf(genDenied{}).PkgPath() + ".genDenied",
			Deny:    true,
			Reason:  "test deny",
		},
	}}
	collector := &runtimeCollector{
		opts: RuntimeOptions{
			Depth:      1,
			Wall:       NewBoundaryWall("github.com/yaklang/yaklang"),
			Directives: directives,
		},
		seen:       make(map[reflect.Type]struct{}),
		depth:      make(map[reflect.Type]int),
		rules:      make(map[string]Rule),
		ifaces:     make(map[reflect.Type]struct{}),
		candidates: make(map[reflect.Type]struct{}),
		ifaceDepth: make(map[reflect.Type]int),
		astImpls:   make(map[reflect.Type]map[string]struct{}),
		stats:      Stats{BlockedTypes: make(map[string]int)},
	}

	collector.enqueue(reflect.TypeOf(&genDepth0{}), 0, "test root")
	callback := reflect.FuncOf(
		[]reflect.Type{reflect.TypeOf(&genCallbackArg{})},
		[]reflect.Type{reflect.TypeOf(&genCallbackReturn{})},
		false,
	)
	collector.enqueueFunc(
		reflect.FuncOf([]reflect.Type{callback}, nil, false),
		0, "test func", false,
	)
	collector.enqueue(reflect.TypeOf(&genDenied{}), 0, "test denied")
	collector.drain()

	expectRule := func(typ reflect.Type, want bool) {
		t.Helper()
		pkg, name, ok := typeRuleIdentity(typ)
		if !ok {
			t.Fatalf("type identity for %v", typ)
		}
		_, got := collector.rules[typeRuleKey(pkg, name)]
		if got != want {
			t.Errorf("rule for %s.%s = %v, want %v", pkg, name, got, want)
		}
	}
	// Depth 0 root and depth 1 method-return hop are emitted.
	expectRule(reflect.TypeOf(genDepth0{}), true)
	expectRule(reflect.TypeOf(genDepth1{}), true)
	// Depth 2 is beyond -depth 1 and must be pruned from the rule set.
	expectRule(reflect.TypeOf(genDepth2{}), false)
	expectRule(reflect.TypeOf(genDepth3{}), false)
	// Struct fields are never crawled.
	expectRule(reflect.TypeOf(genFieldOnly{}), false)
	// Callback parameter types are part of the API surface; callback returns are not.
	expectRule(reflect.TypeOf(genCallbackArg{}), true)
	expectRule(reflect.TypeOf(genCallbackReturn{}), false)
	// //yak:reflect-deny suppresses the type rule.
	expectRule(reflect.TypeOf(genDenied{}), false)
}

func TestPruneByReports(t *testing.T) {
	rules := []Rule{
		{Keep: linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: "example.com/p", Type: "Keep"}},
		{Keep: linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: "example.com/p", Type: "FullOnly"}},
		{Keep: linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: "example.com/p", Type: "SlimOnly"}},
		{Keep: linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: "example.com/p", Type: "Dead"}},
	}
	full := &pruneReport{KeptByRule: map[string]int{
		"type:example.com/p.Keep":     10,
		"type:example.com/p.FullOnly": 5,
		"type:example.com/p.SlimOnly": 0,
		"type:example.com/p.Dead":     0,
	}}
	slim := &pruneReport{KeptByRule: map[string]int{
		"type:example.com/p.Keep":     3,
		"type:example.com/p.FullOnly": 0,
		"type:example.com/p.SlimOnly": 7,
		"type:example.com/p.Dead":     0,
	}}

	kept, removed, names := pruneByReports(rules, []*pruneReport{full, slim})
	if removed != 3 {
		t.Fatalf("removed = %d, want 3 (%v)", removed, names)
	}
	if len(kept) != 1 || kept[0].Key() != "type:example.com/p.Keep" {
		t.Fatalf("intersection kept = %#v", kept)
	}
	if len(names) != 3 {
		t.Fatalf("removed names = %v", names)
	}

	// Single report keeps only the rules with hits > 0.
	kept, removed, _ = pruneByReports(rules, []*pruneReport{full})
	if removed != 2 || len(kept) != 2 {
		t.Fatalf("single-report prune: kept=%#v removed=%d", kept, removed)
	}

	// A rule missing from a report counts as 0 hits (intersection semantics).
	partial := &pruneReport{KeptByRule: map[string]int{"type:example.com/p.Keep": 1}}
	kept, removed, _ = pruneByReports(rules, []*pruneReport{full, partial})
	if removed != 3 || len(kept) != 1 || kept[0].Key() != "type:example.com/p.Keep" {
		t.Fatalf("missing-key intersection: kept=%#v removed=%d", kept, removed)
	}
}

func TestRenderRoundTripPreservesGrouping(t *testing.T) {
	rules := []Rule{
		{
			Keep:    linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: "example.com/p", Type: "Kept"},
			Source:  SourceDirective,
			Details: []string{"explicit //yak:reflect-keep: public"},
		},
		{
			Keep:    linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: "example.com/db", Type: "Model"},
			Source:  SourceGormHook,
			Details: []string{"gorm hook: BeforeSave"},
		},
		{
			Keep:    linkfilter.KeepRule{Kind: linkfilter.KeepRulePackageSubtree, Package: "github.com/yaklang/goja"},
			Source:  SourceDirective,
			Details: []string{"//yak:reflect-keep at common/yak/yaklib/js.go:12: goja bridges JS values via reflection"},
		},
		{
			Keep:    linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: "example.com/api", Type: "Value"},
			Source:  SourceSignature,
			Details: []string{"global str.Value"},
		},
	}
	doc := &Allowlist{
		Header:   Header{Depth: 2},
		Sections: buildSections(rules),
		Stats:    Stats{DerivedBySource: map[Source]int{SourceDirective: 2, SourceGormHook: 1, SourceSignature: 1}},
	}
	text := doc.Render()

	parsed, err := linkfilter.ParseKeepAllowlist(text)
	if err != nil {
		t.Fatalf("generated allowlist does not parse: %v\n%s", err, text)
	}
	if len(parsed) != len(rules) {
		t.Fatalf("round trip rules = %d, want %d\n%s", len(parsed), len(rules), text)
	}
	for _, want := range []string{
		"# Source 2: explicit source directives",
		"# Source 3: GORM model hooks",
		"# Source 1: script-engine API signature closure",
		"//yak:reflect-keep at common/yak/yaklib/js.go:12",
		"gorm hook: BeforeSave",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rendered allowlist missing %q\n%s", want, text)
		}
	}
	// Rendering is stable for a fixed document.
	if text != doc.Render() {
		t.Errorf("allowlist rendering is not deterministic")
	}
}

func TestSourceOrderPrecedence(t *testing.T) {
	rule := Rule{
		Keep:    linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: "example.com/p", Type: "T"},
		Details: []string{"signature origin"},
	}
	merger := newRuleMerger()
	merger.add(SourceSignature, rule)
	merger.add(SourceGormHook, rule)
	merged := merger.rules()
	if len(merged) != 1 {
		t.Fatalf("merged rules = %d", len(merged))
	}
	if merged[0].Source != SourceGormHook {
		t.Errorf("source precedence = %s, want %s", merged[0].Source, SourceGormHook)
	}
	if len(merged[0].Details) != 1 {
		t.Errorf("details = %v", merged[0].Details)
	}
}

func TestGenerateProjectOwned(t *testing.T) {
	if testing.Short() {
		t.Skip("full generation links the script engine")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "go.mod")); err != nil {
		t.Skipf("repository root not found: %v", err)
	}
	doc, err := Generate(Options{Repo: repo, Depth: 2})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if doc.RuleCount() < 50 {
		t.Fatalf("generated only %d rules", doc.RuleCount())
	}
	text := doc.Render()
	parsed, err := linkfilter.ParseKeepAllowlist(text)
	if err != nil {
		t.Fatalf("generated allowlist does not parse: %v", err)
	}
	if len(parsed) != doc.RuleCount() {
		t.Fatalf("rules = %d, parsed = %d", doc.RuleCount(), len(parsed))
	}
	// Source 2 directives must be present, and every rule must name a project
	// (or stdlib) package rather than an external corpus.
	var sawDirective bool
	for _, rule := range parsed {
		if rule.Kind != linkfilter.KeepRuleType {
			continue
		}
		if strings.Contains(rule.Package, "community") {
			t.Errorf("unexpected corpus package %q", rule.Package)
		}
	}
	for _, section := range doc.Sections {
		if section.Source == SourceDirective && len(section.Rules) > 0 {
			sawDirective = true
		}
	}
	if !sawDirective {
		t.Error("expected at least one //yak:reflect-keep rule (public types crossing an any boundary)")
	}
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
