package main

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/http2"

	"github.com/yaklang/yaklang/tools/reflect-prune-link/linkfilter"
)

func TestScanRepositoryDirectivesAndGormHooks(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, "go.mod", "module example.com/testmod\n\ngo 1.22\n")
	writeFile(t, repo, "pkg/a.go", `package pkg

// Public script API crossing an any boundary.
//yak:reflect-keep
type Kept struct{}

// os.ProcessState is read from exec.Cmd.ProcessState by scripts.
//yak:reflect-keep type:os.ProcessState
type KeptRule struct{}

// Engine internals must never leak.
//yak:reflect-deny
type Denied struct{}

// This type doc stays separate from the directive.
//
//yak:reflect-keep
type DocSeparated struct{}

type Model struct{}

func (Model) BeforeSave() error        { return nil }
func (*Model) TableName() string       { return "models" }
func (Model) NotAHook()                {}
func (m *Model) AfterCreate() error    { return nil }
func (m *Model) beforeSaveUnexported() {}
`)
	writeFile(t, repo, "pkg/rules.go", `package pkg

// go-git object structs are returned to scripts by the git export table.
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.Tree
//yak:reflect-keep type:github.com/go-git/go-git/v5/plumbing/object.File

// A package-wide reflection bridge for the widget host.
//yak:reflect-keep pkg:github.com/acme/widget/...
`)
	writeFile(t, repo, "engine/engine.go", `// Raw bytecode engine internals.
//yak:reflect-deny-pkg subtree
package engine
`)
	writeFile(t, repo, "engine/isolated/doc.go", `package isolated

// Engine node hidden from the script surface.
//yak:reflect-deny-pkg
type node struct{}
`)
	writeFile(t, repo, "pkg/skip_test.go", `package pkg

// test files are skipped
//yak:reflect-keep
type TestOnly struct{}
`)
	writeFile(t, repo, "tools/skip.go", `package tools

// tools are skipped
//yak:reflect-keep
type ToolType struct{}
`)

	scan, err := ScanRepository(repo, "example.com/testmod")
	if err != nil {
		t.Fatalf("ScanRepository: %v", err)
	}

	if _, ok := scan.Types["type:example.com/testmod/pkg.Kept"]; !ok {
		t.Fatalf("Kept type declaration not indexed: %#v", scan.Types)
	}
	if len(scan.Types) != 6 {
		t.Fatalf("expected 6 type declarations (Kept, KeptRule, Denied, DocSeparated, Model, node), got %d: %#v", len(scan.Types), scan.Types)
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
	if !ok || dir.Reason != "Public script API crossing an any boundary." {
		t.Errorf("directive reason not captured from preceding prose: %#v", dir)
	}
	// A `//yak:reflect-keep <rule>` comment keeps the rule, never the annotated
	// type implicitly.
	if scan.Directives.Kept("example.com/testmod/pkg", "KeptRule") {
		t.Errorf("rule-form directive must not keep the annotated type")
	}
	if !scan.Directives.Denied("example.com/testmod/pkg", "Denied") {
		t.Errorf("//yak:reflect-deny not detected")
	}
	if dir, ok := scan.Directives.Lookup("example.com/testmod/pkg", "Denied"); !ok || dir.Reason != "Engine internals must never leak." {
		t.Errorf("deny reason not captured: %#v", dir)
	}
	// A blank `//` line stops reason extraction, so the type doc comment above
	// the directive is not dragged into Reason.
	if !scan.Directives.Kept("example.com/testmod/pkg", "DocSeparated") {
		t.Errorf("bare keep on a type declaration must be detected")
	}
	if dir, _ := scan.Directives.Lookup("example.com/testmod/pkg", "DocSeparated"); dir.Reason != "" {
		t.Errorf("reason extraction must stop at a blank // line, got %q", dir.Reason)
	}

	keepRules := scan.Directives.KeepRules()
	byKey := make(map[string]Rule, len(keepRules))
	for _, rule := range keepRules {
		byKey[rule.Key()] = rule
	}
	for _, want := range []string{
		"type:example.com/testmod/pkg.Kept",
		"type:os.ProcessState",
		"type:github.com/go-git/go-git/v5/plumbing/object.Tree",
		"type:github.com/go-git/go-git/v5/plumbing/object.File",
		"pkg:github.com/acme/widget/...",
	} {
		rule, ok := byKey[want]
		if !ok {
			t.Fatalf("missing keep rule %q in %#v", want, byKey)
		}
		if len(rule.Details) == 0 {
			t.Errorf("rule %q missing source detail", want)
		}
		if rule.Source != SourceDirective {
			t.Errorf("rule %q source = %s", want, rule.Source)
		}
	}
	if len(keepRules) != 6 {
		t.Fatalf("keep rules = %d, want 6: %#v", len(keepRules), byKey)
	}
	// The preceding prose becomes the reason and the file:line is recorded.
	processState := byKey["type:os.ProcessState"]
	detail := strings.Join(processState.Details, "; ")
	if !strings.Contains(detail, "os.ProcessState is read from exec.Cmd.ProcessState by scripts.") || !strings.Contains(detail, "pkg/a.go:") {
		t.Errorf("rule detail = %q, want reason + file:line", detail)
	}
	// Grouped rules share the explanation directly above the block.
	for _, key := range []string{
		"type:github.com/go-git/go-git/v5/plumbing/object.Tree",
		"type:github.com/go-git/go-git/v5/plumbing/object.File",
	} {
		if detail := strings.Join(byKey[key].Details, "; "); !strings.Contains(detail, "go-git object structs are returned to scripts by the git export table.") {
			t.Errorf("grouped rule %q detail = %q, want the shared preceding prose", key, detail)
		}
	}
	widget := byKey["pkg:github.com/acme/widget/..."]
	if detail := strings.Join(widget.Details, "; "); !strings.Contains(detail, "A package-wide reflection bridge for the widget host.") {
		t.Errorf("package rule detail = %q, want the preceding prose", detail)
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
	} else if !strings.Contains(deny.Describe(), "subtree") || !strings.Contains(deny.Describe(), "Raw bytecode engine internals.") {
		t.Errorf("deny describe = %q", deny.Describe())
	}
	if deny, ok := denies["example.com/testmod/engine/isolated"]; !ok || deny.Subtree {
		t.Errorf("exact deny not detected: %#v", scan.DenyPackages)
	} else if !strings.Contains(deny.Describe(), "Engine node hidden from the script surface.") {
		t.Errorf("exact deny reason = %q", deny.Describe())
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

func TestScanRepositoryRejectsMalformedDirectives(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		content string
	}{
		{
			name: "keep inline hash reason",
			file: "pkg/a.go",
			content: `package pkg

//yak:reflect-keep type:os.ProcessState # inline reason
type A struct{}
`,
		},
		{
			name: "keep inline dash reason",
			file: "pkg/a.go",
			content: `package pkg

//yak:reflect-keep type:os.ProcessState -- inline reason
type A struct{}
`,
		},
		{
			name: "keep inline colon reason",
			file: "pkg/a.go",
			content: `package pkg

//yak:reflect-keep: inline reason
type A struct{}
`,
		},
		{
			name: "keep extra token",
			file: "pkg/a.go",
			content: `package pkg

//yak:reflect-keep type:os.ProcessState extra
type A struct{}
`,
		},
		{
			name: "keep invalid rule",
			file: "pkg/a.go",
			content: `package pkg

//yak:reflect-keep type:no-dot
var Exports = map[string]any{}
`,
		},
		{
			name: "keep non rule prefix",
			file: "pkg/a.go",
			content: `package pkg

//yak:reflect-keep example.com/x.Thing
var Exports = map[string]any{}
`,
		},
		{
			name: "bare keep not on type",
			file: "pkg/a.go",
			content: `package pkg

//yak:reflect-keep
var Exports = map[string]any{}
`,
		},
		{
			name: "deny inline colon reason",
			file: "pkg/a.go",
			content: `package pkg

//yak:reflect-deny: internals
type A struct{}
`,
		},
		{
			name: "deny extra token",
			file: "pkg/a.go",
			content: `package pkg

//yak:reflect-deny internals
type A struct{}
`,
		},
		{
			name: "bare deny not on type",
			file: "pkg/a.go",
			content: `package pkg

//yak:reflect-deny
var Exports = map[string]any{}
`,
		},
		{
			name: "deny-pkg inline colon reason",
			file: "pkg/a.go",
			content: `//yak:reflect-deny-pkg: internals
package pkg
`,
		},
		{
			name: "deny-pkg extra token",
			file: "pkg/a.go",
			content: `//yak:reflect-deny-pkg subtree extra
package pkg
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			writeFile(t, repo, "go.mod", "module example.com/testmod\n\ngo 1.22\n")
			writeFile(t, repo, tc.file, tc.content)
			_, err := ScanRepository(repo, "example.com/testmod")
			if err == nil {
				t.Fatalf("expected ScanRepository to reject %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.file+":") {
				t.Errorf("error %q must cite file:line", err)
			}
			if !strings.Contains(err.Error(), "ordinary // comment") {
				t.Errorf("error %q must explain where the human reason belongs", err)
			}
		})
	}
}

func TestPrecedingReasonExtraction(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{
			name: "prose directly above a single rule",
			content: `package pkg

// A single reason line.
//yak:reflect-keep type:os.ProcessState
`,
			want: "A single reason line.",
		},
		{
			name: "multi-line prose is joined",
			content: `package pkg

// First reason line.
// Second reason line.
//yak:reflect-keep type:os.ProcessState
`,
			want: "First reason line. Second reason line.",
		},
		{
			name: "grouped rules share the prose above the block",
			content: `package pkg

// Shared grouped reason.
//yak:reflect-keep type:os.ProcessState
//yak:reflect-keep type:os.FileMode
`,
			want: "Shared grouped reason.",
		},
		{
			name: "blank comment line stops extraction",
			content: `package pkg

// Type documentation that must not leak.
//
//yak:reflect-keep type:os.ProcessState
`,
			want: "",
		},
		{
			name: "no prose yields empty reason",
			content: `package pkg

//yak:reflect-keep type:os.ProcessState
`,
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			writeFile(t, repo, "go.mod", "module example.com/testmod\n\ngo 1.22\n")
			writeFile(t, repo, "pkg/a.go", tc.content)
			scan, err := ScanRepository(repo, "example.com/testmod")
			if err != nil {
				t.Fatalf("ScanRepository: %v", err)
			}
			var found bool
			for _, rule := range scan.Directives.KeepRules() {
				if rule.Key() != "type:os.ProcessState" {
					continue
				}
				found = true
				detail := strings.Join(rule.Details, "; ")
				if tc.want == "" {
					if strings.Contains(detail, "Type documentation that must not leak.") {
						t.Errorf("detail leaked the separated doc comment: %q", detail)
					}
					continue
				}
				if !strings.Contains(detail, tc.want) {
					t.Errorf("detail = %q, want reason %q", detail, tc.want)
				}
			}
			if !found {
				t.Fatalf("expected type:os.ProcessState keep rule, got %#v", scan.Directives.KeepRules())
			}
		})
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

	// HardBlocks is the structural/self-declared block: it always stops
	// derivation. The external third-party boundary is a separate, softer rule:
	// a first-hand signature may still keep the external type itself.
	for _, pkg := range []string{"github.com/third-party/lib", "golang.org/x/text/encoding", "gopkg.in/yaml.v3"} {
		if wall.HardBlocks(pkg) {
			t.Errorf("external module %q must not be a hard block", pkg)
		}
		if !wall.IsExternal(pkg) {
			t.Errorf("expected %q to be an external module", pkg)
		}
	}
	for _, pkg := range []string{module + "/common/engine", module + "/common/yak/antlr4go/parser", module + "/common/utils/internal"} {
		if !wall.HardBlocks(pkg) {
			t.Errorf("expected %q to be a hard block", pkg)
		}
		if wall.IsExternal(pkg) {
			t.Errorf("in-repo package %q must not be external", pkg)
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
// Root also has an exported struct field of type FieldOnly (an in-repo type
// with methods), which the exported-struct-field layer discovers.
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

// newTestCollector builds a runtimeCollector rooted at this repository so the
// boundary wall treats stdlib types as allowed and third-party modules as
// external.
func newTestCollector(opts RuntimeOptions) *runtimeCollector {
	if opts.Wall == nil {
		opts.Wall = NewBoundaryWall("github.com/yaklang/yaklang")
	}
	return &runtimeCollector{
		opts:       opts,
		seen:       make(map[reflect.Type]reachFlags),
		depth:      make(map[reflect.Type]int),
		rules:      make(map[string]Rule),
		ifaces:     make(map[reflect.Type]struct{}),
		candidates: make(map[reflect.Type]struct{}),
		ifaceDepth: make(map[reflect.Type]int),
		ifaceFlags: make(map[reflect.Type]reachFlags),
		astImpls:   make(map[reflect.Type]map[string]struct{}),
		stats:      Stats{BlockedTypes: make(map[string]int)},
	}
}

func expectRule(t *testing.T, collector *runtimeCollector, typ reflect.Type, want bool) {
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

func TestRuntimeDepthLimitAndCallbackParams(t *testing.T) {
	directives := DirectiveSet{byKey: map[string]*Directive{
		"type:" + reflect.TypeOf(genDenied{}).PkgPath() + ".genDenied": {
			TypeKey: "type:" + reflect.TypeOf(genDenied{}).PkgPath() + ".genDenied",
			Deny:    true,
			Reason:  "test deny",
		},
	}}
	collector := newTestCollector(RuntimeOptions{
		Depth:      1,
		Directives: directives,
	})

	collector.enqueue(reflect.TypeOf(&genDepth0{}), 0, "test root")
	callback := reflect.FuncOf(
		[]reflect.Type{reflect.TypeOf(&genCallbackArg{})},
		[]reflect.Type{reflect.TypeOf(&genCallbackReturn{})},
		false,
	)
	collector.enqueueFunc(
		reflect.FuncOf([]reflect.Type{callback}, nil, false),
		0, "test func", false, reachFlags{},
	)
	collector.enqueue(reflect.TypeOf(&genDenied{}), 0, "test denied")
	collector.drain()

	// Depth 0 root and depth 1 method-return hop are emitted.
	expectRule(t, collector, reflect.TypeOf(genDepth0{}), true)
	expectRule(t, collector, reflect.TypeOf(genDepth1{}), true)
	// Depth 2 is beyond -depth 1 and must be pruned from the rule set.
	expectRule(t, collector, reflect.TypeOf(genDepth2{}), false)
	expectRule(t, collector, reflect.TypeOf(genDepth3{}), false)
	// The exported struct field of the (in-repo) root is discovered: scripts
	// read exported fields as part of the public contract.
	expectRule(t, collector, reflect.TypeOf(genFieldOnly{}), true)
	// Callback parameter types are part of the API surface; callback returns are not.
	expectRule(t, collector, reflect.TypeOf(genCallbackArg{}), true)
	expectRule(t, collector, reflect.TypeOf(genCallbackReturn{}), false)
	// //yak:reflect-deny suppresses the type rule.
	expectRule(t, collector, reflect.TypeOf(genDenied{}), false)
}

// TestGlobalFunctionParametersAreEnqueued covers the global-function receiver
// bug: a global function value has NO receiver, so In(0) is a real parameter and
// a callback argument must be discovered.
func TestGlobalFunctionParametersAreEnqueued(t *testing.T) {
	collector := newTestCollector(RuntimeOptions{Depth: 1})
	collector.walkGlobal("g", reflect.ValueOf(func(cb func(*genCallbackArg)) {}), 0)
	collector.drain()
	expectRule(t, collector, reflect.TypeOf(genCallbackArg{}), true)
}

// TestInterfaceMethodParametersAreEnqueued covers the interface receiver bug:
// reflect reports interface method types WITHOUT a receiver, so In(0) is a real
// parameter. http.RoundTripper.RoundTrip(*http.Request) must discover
// net/http.Request instead of dropping it.
func TestInterfaceMethodParametersAreEnqueued(t *testing.T) {
	collector := newTestCollector(RuntimeOptions{Depth: 1})
	collector.enqueueInterface(reflect.TypeOf((*http.RoundTripper)(nil)).Elem(), 0, "test iface", reachFlags{})
	collector.drain()
	expectRule(t, collector, reflect.TypeOf(http.Request{}), true)
}

// genExternalFieldHolder has an exported field of a third-party type
// (golang.org/x/net/html.Node) and must not pull it into the allowlist.
type genExternalFieldHolder struct {
	Node *html.Node
}

func (*genExternalFieldHolder) Holder() {}

// genStdlibFieldHolder has an exported field of a stdlib type with methods.
type genStdlibFieldHolder struct {
	State *os.ProcessState
}

// genFieldChild / genFieldGrand form a two-hop struct-field chain used to verify
// the field layer is bounded.
type genFieldChild struct {
	Grand genFieldGrand
}

func (*genFieldChild) Child() {}

type genFieldGrand struct{}

func (*genFieldGrand) Grand() {}

type genFieldParent struct {
	Child genFieldChild
}

func (*genFieldParent) Parent() {}

func TestExportedStructFieldDiscovery(t *testing.T) {
	t.Run("in-repo and stdlib fields are discovered", func(t *testing.T) {
		collector := newTestCollector(RuntimeOptions{Depth: 1})
		collector.enqueue(reflect.TypeOf(&genFieldParent{}), 0, "test root")
		collector.enqueue(reflect.TypeOf(&genStdlibFieldHolder{}), 0, "test stdlib field")
		collector.drain()
		expectRule(t, collector, reflect.TypeOf(genFieldParent{}), true)
		expectRule(t, collector, reflect.TypeOf(genFieldChild{}), true)
		expectRule(t, collector, reflect.TypeOf(os.ProcessState{}), true)
	})

	t.Run("external field types are never pulled", func(t *testing.T) {
		collector := newTestCollector(RuntimeOptions{Depth: 1})
		collector.enqueue(reflect.TypeOf(&genExternalFieldHolder{}), 0, "test external field")
		collector.drain()
		expectRule(t, collector, reflect.TypeOf(genExternalFieldHolder{}), true)
		expectRule(t, collector, reflect.TypeOf(html.Node{}), false)
	})

	t.Run("field layer is bounded by depth", func(t *testing.T) {
		// Depth 0: only the root and its direct exported fields are discovered;
		// a field of a field is beyond the frontier.
		collector := newTestCollector(RuntimeOptions{Depth: 0})
		collector.enqueue(reflect.TypeOf(&genFieldParent{}), 0, "test root")
		collector.drain()
		expectRule(t, collector, reflect.TypeOf(genFieldParent{}), true)
		expectRule(t, collector, reflect.TypeOf(genFieldChild{}), true)
		expectRule(t, collector, reflect.TypeOf(genFieldGrand{}), false)
	})
}

// TestFirstHandExternalSignatureDiscovery covers third-party types named
// directly by an in-repo/stdlib signature. The type itself is kept and its OWN
// method signatures expand within the normal -depth budget (so a second-hop
// third-party type is discovered too); external struct fields are never crawled.
func TestFirstHandExternalSignatureDiscovery(t *testing.T) {
	t.Run("external concrete second hop expands within depth", func(t *testing.T) {
		collector := newTestCollector(RuntimeOptions{Depth: 2})
		collector.walkGlobal("newTokenizer", reflect.ValueOf(func() *html.Tokenizer { return nil }), 0)
		collector.drain()
		expectRule(t, collector, reflect.TypeOf(html.Tokenizer{}), true)
		// html.Token is only reachable as Tokenizer.Token(): expanding the
		// external type's own method signatures discovers it.
		expectRule(t, collector, reflect.TypeOf(html.Token{}), true)
	})

	t.Run("external second hop stops at depth 0", func(t *testing.T) {
		collector := newTestCollector(RuntimeOptions{Depth: 0})
		collector.walkGlobal("newTokenizer", reflect.ValueOf(func() *html.Tokenizer { return nil }), 0)
		collector.drain()
		// The first-hand type is named by the signature itself and is kept at
		// depth 0; its method returns are one hop beyond the frontier.
		expectRule(t, collector, reflect.TypeOf(html.Tokenizer{}), true)
		expectRule(t, collector, reflect.TypeOf(html.Token{}), false)
	})

	t.Run("external second hop expands at depth 1", func(t *testing.T) {
		collector := newTestCollector(RuntimeOptions{Depth: 1})
		collector.walkGlobal("newTokenizer", reflect.ValueOf(func() *html.Tokenizer { return nil }), 0)
		collector.drain()
		expectRule(t, collector, reflect.TypeOf(html.Tokenizer{}), true)
		expectRule(t, collector, reflect.TypeOf(html.Token{}), true)
	})

	t.Run("explicit keep still applies", func(t *testing.T) {
		tokenizerRule := linkfilter.KeepRule{
			Kind: linkfilter.KeepRuleType, Package: "golang.org/x/net/html", Type: "Tokenizer",
		}
		tokenRule := linkfilter.KeepRule{
			Kind: linkfilter.KeepRuleType, Package: "golang.org/x/net/html", Type: "Token",
		}
		collector := newTestCollector(RuntimeOptions{
			Depth: 2,
			Directives: DirectiveSet{explicit: map[string]*ExplicitKeep{
				tokenizerRule.String(): {Rule: tokenizerRule, File: "test.go", Line: 1},
				tokenRule.String():     {Rule: tokenRule, File: "test.go", Line: 2},
			}},
		})
		collector.walkGlobal("newTokenizer", reflect.ValueOf(func() *html.Tokenizer { return nil }), 0)
		collector.drain()
		expectRule(t, collector, reflect.TypeOf(html.Tokenizer{}), true)
		expectRule(t, collector, reflect.TypeOf(html.Token{}), true)
	})
}

// genExternalIfaceFieldHolder exposes a third-party interface through an
// exported struct field. Struct-field reaches never add the external interface.
type genExternalIfaceFieldHolder struct {
	Pool http2.ClientConnPool
}

func (*genExternalIfaceFieldHolder) Holder() {}

// countingResolver counts interface implementation lookups so a test can assert
// that external interfaces are never resolved.
type countingResolver struct {
	calls int
}

func (r *countingResolver) Implementations(string, string) []string {
	r.calls++
	return nil
}

func TestExternalInterfaceMethodSignatureExpansion(t *testing.T) {
	iface := reflect.TypeOf((*http2.ClientConnPool)(nil)).Elem()

	t.Run("signature reach expands interface method returns", func(t *testing.T) {
		resolver := &countingResolver{}
		collector := newTestCollector(RuntimeOptions{Depth: 1, Resolver: resolver})
		collector.enqueueInterface(iface, 0, "test external iface", reachFlags{})
		collector.drain()
		// ClientConnPool.GetClientConn returns *http2.ClientConn: expanding the
		// external interface contract discovers it within the depth budget.
		expectRule(t, collector, reflect.TypeOf(http2.ClientConn{}), true)
		// Implementations of an external interface are never resolved (that
		// would crawl the third-party module).
		if resolver.calls != 0 {
			t.Errorf("external interface resolved %d implementations, want 0", resolver.calls)
		}
	})

	t.Run("depth 0 does not expand the contract", func(t *testing.T) {
		collector := newTestCollector(RuntimeOptions{Depth: 0})
		collector.enqueueInterface(iface, 0, "test external iface", reachFlags{})
		collector.drain()
		expectRule(t, collector, reflect.TypeOf(http2.ClientConn{}), false)
	})

	t.Run("struct-field reach stays blocked", func(t *testing.T) {
		resolver := &countingResolver{}
		collector := newTestCollector(RuntimeOptions{Depth: 2, Resolver: resolver})
		collector.enqueue(reflect.TypeOf(&genExternalIfaceFieldHolder{}), 0, "test holder")
		collector.drain()
		expectRule(t, collector, reflect.TypeOf(genExternalIfaceFieldHolder{}), true)
		if _, ok := collector.ifaces[iface]; ok {
			t.Errorf("external interface reached through a struct field must stay blocked")
		}
		if resolver.calls != 0 {
			t.Errorf("external interface resolved %d implementations, want 0", resolver.calls)
		}
	})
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
