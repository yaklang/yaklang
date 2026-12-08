package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/tools/reflect-prune-link/linkfilter"
)

// Options configures one generation run.
type Options struct {
	Repo         string
	Out          string
	Depth        int
	PruneReport  string
	PruneReports []string
	Verbose      bool
}

// stringListFlag collects a repeatable/comma-separated string flag.
type stringListFlag []string

func (f *stringListFlag) String() string { return strings.Join(*f, ",") }

func (f *stringListFlag) Set(value string) error {
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			*f = append(*f, part)
		}
	}
	return nil
}

// Source labels a rule by the project-owned source that produced it.
type Source string

const (
	// SourceDirective is a `//yak:reflect-keep` annotation in the repository.
	SourceDirective Source = "directive"
	// SourceGormHook is a GORM model type detected by the AST hook scanner.
	SourceGormHook Source = "gorm-hook"
	// SourceInterfaceImpl is a concrete implementation of a script-visible interface.
	SourceInterfaceImpl Source = "interface-impl"
	// SourceSignature is derived from the live script-engine API signature closure.
	SourceSignature Source = "signature"
)

var sourceOrder = []Source{
	SourceDirective,
	SourceGormHook,
	SourceInterfaceImpl,
	SourceSignature,
}

// Rule is one allowlist entry plus its provenance.
type Rule struct {
	Keep linkfilter.KeepRule
	// Source is the highest-precedence source that produced the rule.
	Source Source
	// Details records every provenance note, deduplicated and sorted.
	Details []string
}

// Key is the canonical allowlist identity of the rule.
func (r Rule) Key() string { return r.Keep.String() }

// Allowlist is the fully rendered, sectioned allowlist document.
type Allowlist struct {
	Header   Header
	Sections []*Section
	Stats    Stats
}

// Section groups rules with an explanatory comment banner.
type Section struct {
	Source  Source
	Title   string
	Comment []string
	Rules   []Rule
}

// Header carries generation metadata printed at the top of the file.
type Header struct {
	Repo       string
	Depth      int
	PrunedWith string
	Extra      []string
}

// Stats reports how many rules each source contributed and what was dropped.
type Stats struct {
	DerivedBySource map[Source]int
	PrunedRules     int
	PrunedRuleNames []string
	BlockedTypes    map[string]int
	SkippedTrivial  int
	SeenTypes       int
	InterfaceImpls  int
	Interfaces      int
	// ExternalFirstHand counts third-party types kept because an in-repo/stdlib
	// function or method signature names them directly.
	ExternalFirstHand int
	// ExternalSecondHop counts third-party types kept because they are returned
	// by / passed to a method of another third-party type that is itself on the
	// script API surface. Their own method signatures expand within the depth
	// budget; external struct fields are never crawled.
	ExternalSecondHop int
	// StructFields counts exported struct fields expanded on in-repo/stdlib types.
	StructFields int
	Notes        []string
}

// RuleCount returns the number of rules in the document.
func (a *Allowlist) RuleCount() int {
	n := 0
	for _, section := range a.Sections {
		n += len(section.Rules)
	}
	return n
}

// Generate produces the allowlist from repository-only inputs.
func Generate(opts Options) (*Allowlist, error) {
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return nil, fmt.Errorf("resolve repo %q: %w", opts.Repo, err)
	}
	info, err := os.Stat(filepath.Join(repo, "go.mod"))
	if err != nil || info.IsDir() {
		return nil, fmt.Errorf("%s does not look like the repository root (missing go.mod)", repo)
	}
	module, err := readModulePath(filepath.Join(repo, "go.mod"))
	if err != nil {
		return nil, err
	}

	scan, err := ScanRepository(repo, module)
	if err != nil {
		return nil, err
	}

	wall := NewBoundaryWall(module, scan.DenyPackages...)
	notes := []string{
		fmt.Sprintf("module %s", module),
		fmt.Sprintf("scanned %d Go files, %d type declarations, %d GORM hook models, %d package deny declarations",
			scan.FilesScanned, len(scan.Types), len(scan.GormHookTypes), len(scan.DenyPackages)),
		fmt.Sprintf("source directives: %d keep rules (%d file-level //yak:reflect-keep <rule>), %d package deny declarations",
			len(scan.Directives.KeepRules()), scan.Directives.ExplicitCount(), len(scan.DenyPackages)),
	}

	// Source 1 + interface resolution.
	rt, err := DeriveRuntimeRules(RuntimeOptions{
		Depth:      opts.Depth,
		Wall:       wall,
		Directives: scan.Directives,
		Resolver:   NewTypeResolver(repo, module, scan),
	})
	if err != nil {
		return nil, err
	}

	// Source 2: explicit keep directives (declaration- and file-level).
	directiveRules := scan.Directives.KeepRules()

	// Source 3: GORM hooks.
	gormRules := scan.GormHookRules()

	merged := newRuleMerger()
	merged.addAll(SourceDirective, directiveRules)
	merged.addAll(SourceGormHook, gormRules)
	merged.addAll(SourceInterfaceImpl, rt.InterfaceRules)
	merged.addAll(SourceSignature, rt.SignatureRules)

	rules := merged.rules()
	if denied := scan.Directives.DeniedKeys(); len(denied) > 0 {
		rules = removeDenied(rules, denied)
	}

	// Type rules fully covered by an explicit `pkg:`/`pkg:/...` keep rule are
	// collapsed into it, so a package-level declaration is the single reviewable
	// entry for that package. The pkg rule itself is pruned by pass 2 only when
	// no build reaches any of its reflect-only methods, which is exactly when its
	// covered type rules would be dead too.
	before := len(rules)
	rules = collapsePackageCoveredRules(rules)
	if collapsed := before - len(rules); collapsed > 0 {
		notes = append(notes, fmt.Sprintf("collapsed %d type rules covered by explicit pkg: rules", collapsed))
	}

	stats := rt.Stats
	reports := opts.PruneReports
	if len(reports) == 0 && opts.PruneReport != "" {
		reports = []string{opts.PruneReport}
	}
	if len(reports) > 0 {
		loaded := make([]*pruneReport, 0, len(reports))
		for _, path := range reports {
			report, err := loadPruneReport(path)
			if err != nil {
				return nil, err
			}
			loaded = append(loaded, report)
		}
		rules, stats.PrunedRules, stats.PrunedRuleNames = pruneByReports(rules, loaded)
		if stats.PrunedRules > 0 {
			notes = append(notes, fmt.Sprintf("pass 2: removed %d rules that kept 0 reachable methods in at least one build (%d reports)", stats.PrunedRules, len(loaded)))
		}
	}

	stats.DerivedBySource = make(map[Source]int)
	for _, r := range rules {
		stats.DerivedBySource[r.Source]++
	}
	stats.Notes = append(stats.Notes, notes...)

	doc := &Allowlist{
		Header: Header{
			Repo:       repo,
			Depth:      opts.Depth,
			PrunedWith: strings.Join(reports, ","),
			Extra:      notes,
		},
		Stats: stats,
	}
	doc.Sections = buildSections(rules)
	return doc, nil
}

func readModulePath(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "module ") {
			continue
		}
		module := strings.TrimSpace(strings.TrimPrefix(line, "module "))
		if module == "" {
			return "", fmt.Errorf("%s: empty module path", path)
		}
		return module, nil
	}
	return "", fmt.Errorf("%s: no module directive", path)
}

// ruleMerger deduplicates rules by canonical key and unions provenance.
type ruleMerger struct {
	byKey map[string]*Rule
	keys  []string
}

func newRuleMerger() *ruleMerger {
	return &ruleMerger{byKey: make(map[string]*Rule)}
}

func (m *ruleMerger) add(source Source, rule Rule) {
	key := rule.Key()
	if existing, ok := m.byKey[key]; ok {
		if sourceRank(source) < sourceRank(existing.Source) {
			existing.Source = source
		}
		existing.Details = mergeDetails(existing.Details, rule.Details)
		return
	}
	r := rule
	r.Keep = linkfilter.KeepRule{Kind: rule.Keep.Kind, Package: rule.Keep.Package, Type: rule.Keep.Type}
	r.Details = mergeDetails(nil, rule.Details)
	m.byKey[key] = &r
	m.keys = append(m.keys, key)
}

func (m *ruleMerger) addAll(source Source, rules []Rule) {
	for _, rule := range rules {
		m.add(source, rule)
	}
}

func (m *ruleMerger) rules() []Rule {
	out := make([]Rule, 0, len(m.keys))
	for _, key := range m.keys {
		out = append(out, *m.byKey[key])
	}
	return out
}

func sourceRank(source Source) int {
	for i, s := range sourceOrder {
		if s == source {
			return i
		}
	}
	return len(sourceOrder)
}

func mergeDetails(left, right []string) []string {
	seen := make(map[string]struct{}, len(left)+len(right))
	out := make([]string, 0, len(left)+len(right))
	for _, list := range [][]string{left, right} {
		for _, item := range list {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if _, ok := seen[item]; ok {
				continue
			}
			seen[item] = struct{}{}
			out = append(out, item)
		}
	}
	sort.Strings(out)
	return out
}

func removeDenied(rules []Rule, denied map[string]string) []Rule {
	out := rules[:0]
	for _, rule := range rules {
		if _, ok := denied[rule.Key()]; ok {
			continue
		}
		out = append(out, rule)
	}
	return out
}

// collapsePackageCoveredRules removes type rules that are fully covered by an
// explicit package/subtree keep rule (`//yak:reflect-keep pkg:...`). This keeps
// the allowlist minimal and makes the package-level declaration the single,
// reviewable entry for that package.
func collapsePackageCoveredRules(rules []Rule) []Rule {
	var exact []string
	var trees []string
	for _, rule := range rules {
		switch rule.Keep.Kind {
		case linkfilter.KeepRulePackage:
			exact = append(exact, rule.Keep.Package)
		case linkfilter.KeepRulePackageSubtree:
			trees = append(trees, rule.Keep.Package)
		}
	}
	if len(exact) == 0 && len(trees) == 0 {
		return rules
	}
	covered := func(pkg string) bool {
		for _, want := range exact {
			if pkg == want {
				return true
			}
		}
		for _, base := range trees {
			if pkg == base || strings.HasPrefix(pkg, base+"/") {
				return true
			}
		}
		return false
	}
	out := rules[:0]
	for _, rule := range rules {
		if rule.Keep.Kind == linkfilter.KeepRuleType && covered(rule.Keep.Package) {
			continue
		}
		out = append(out, rule)
	}
	return out
}

func buildSections(rules []Rule) []*Section {
	sections := []*Section{
		{
			Source: SourceDirective,
			Title:  "Source 2: explicit source directives (//yak:reflect-keep)",
			Comment: []string{
				"Co-located declarations owned by the source file that exposes the type:",
				"  //yak:reflect-keep            keep the annotated type declaration",
				"  //yak:reflect-keep <rule>     keep any rule (type:/pkg:) from this file",
				"These entries override the boundary wall and //yak:reflect-deny-pkg.",
			},
		},
		{
			Source: SourceGormHook,
			Title:  "Source 3: GORM model hooks (zero-maintenance crash prevention)",
			Comment: []string{
				"gorm resolves model hooks (BeforeSave/BeforeCreate/AfterCreate/..., TableName)",
				"through raw reflect.MethodByName and then CALLS the result. A pruned hook",
				"aborts the process with the unrecoverable `unreachable method called`.",
				"Every repository type declaring one of those methods is kept here.",
			},
		},
		{
			Source: SourceInterfaceImpl,
			Title:  "Source 1: concrete implementations of script-visible interfaces",
			Comment: []string{
				"Script-facing interfaces (e.g. mutate.FuzzHTTPRequestIf) are opaque to the",
				"linker; their concrete implementations must stay reflectable so yakvm can",
				"resolve native methods on the value a script actually receives.",
			},
		},
		{
			Source: SourceSignature,
			Title:  "Source 1: script-engine API signature closure",
			Comment: []string{
				"Derived from yaklang.New().GetFntable() with four bounded layers:",
				"  1) global functions, callback parameters and (bounded) method-return types;",
				"  2) imported interfaces (method signatures, no receiver at In(0));",
				"  3) exported struct fields of in-repo/stdlib structs (script-visible field reads);",
				"  4) third-party types named by an in-repo/stdlib function or method",
				"     signature, expanding their OWN method signatures within the depth",
				"     budget. External struct fields are never crawled, and external",
				"     interfaces never resolve their implementations (no module crawl).",
			},
		},
	}

	bySource := make(map[Source][]Rule)
	for _, rule := range rules {
		source := rule.Source
		if source == "" {
			source = SourceSignature
		}
		bySource[source] = append(bySource[source], rule)
	}
	for _, section := range sections {
		section.Rules = bySource[section.Source]
		sortRules(section.Rules)
		delete(bySource, section.Source)
	}
	// Defensive: unknown sources still get rendered instead of dropped silently.
	if len(bySource) > 0 {
		rest := &Section{Source: "unknown", Title: "unclassified rules"}
		for _, rules := range bySource {
			rest.Rules = append(rest.Rules, rules...)
		}
		sortRules(rest.Rules)
		sections = append(sections, rest)
	}
	out := sections[:0]
	for _, section := range sections {
		if len(section.Rules) == 0 {
			continue
		}
		out = append(out, section)
	}
	return out
}

func sortRules(rules []Rule) {
	sort.SliceStable(rules, func(i, j int) bool {
		a, b := rules[i].Keep, rules[j].Keep
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Type < b.Type
	})
}

// Render formats the allowlist document with stable comments and grouping.
func (a *Allowlist) Render() string {
	var b strings.Builder

	b.WriteString("# reflect-prune keep allowlist - GENERATED, DO NOT EDIT BY HAND.\n")
	b.WriteString("#\n")
	b.WriteString("# Generated by tools/reflect-prune-allowlist-gen from project-owned sources only.\n")
	b.WriteString("# Regenerate with:\n")
	b.WriteString("#   go run ./tools/reflect-prune-allowlist-gen -repo . -out tools/reflect-prune-link/keep_allowlist.txt\n")
	if a.Header.PrunedWith != "" {
		b.WriteString("#   (pass 2) go run ./tools/reflect-prune-allowlist-gen -repo . \\\n")
		b.WriteString("#       -prune-with-report <YAK_REFLECT_PRUNE_REPORT.json> -out tools/reflect-prune-link/keep_allowlist.txt\n")
	}
	b.WriteString("#\n")
	b.WriteString("# Format (line based, '#' comments, blank lines ignored, trimmed, deduplicated):\n")
	b.WriteString("#\n")
	b.WriteString("#   type:<import/path>.<TypeName>   keep exactly this receiver type (T and *T)\n")
	b.WriteString("#   pkg:<import/path>               keep exactly this package\n")
	b.WriteString("#   pkg:<import/path>/...           keep this package and all subpackages\n")
	b.WriteString("#\n")
	b.WriteString("# Every entry MUST match at least one reachable reflect-only method in the\n")
	b.WriteString("# linked binary; `reflect-prune-link exec --profile allowlist --strict-keep`\n")
	b.WriteString("# fails the link listing any unreachable/dead entry, so dead rules never ship.\n")
	b.WriteString("#\n")
	b.WriteString("# Sources (all of them live in this repository, no external corpus):\n")
	b.WriteString("#   Source 1: script-engine API signature closure (GetFntable), four bounded layers:\n")
	b.WriteString("#             global signatures -> interface contracts -> exported struct fields of\n")
	b.WriteString("#             in-repo/stdlib structs -> third-party types named by an in-repo/stdlib\n")
	b.WriteString("#             signature (their own method signatures expand within the depth\n")
	b.WriteString("#             budget; external struct fields are never crawled and external\n")
	b.WriteString("#             interfaces never resolve implementations)\n")
	b.WriteString("#   Source 2: //yak:reflect-keep / //yak:reflect-deny / //yak:reflect-deny-pkg directives\n")
	b.WriteString("#   Source 3: GORM model hook scanner\n")
	b.WriteString("#\n")
	b.WriteString("# No business package and no third-party module is named in tools/; every\n")
	b.WriteString("# entry above is either derived structurally or declared next to the code it\n")
	b.WriteString("# protects (grep for 'yak:reflect-' in the owning package).\n")
	b.WriteString("#\n")
	fmt.Fprintf(&b, "# generation: depth=%d rules=%d\n", a.Header.Depth, a.RuleCount())
	for _, note := range a.Stats.Notes {
		fmt.Fprintf(&b, "# %s\n", note)
	}
	if counts := a.sourceCounts(); len(counts) > 0 {
		fmt.Fprintf(&b, "# by source: %s\n", strings.Join(counts, ", "))
	}
	if a.Stats.PrunedRules > 0 {
		fmt.Fprintf(&b, "# pass 2 removed %d unreachable rules (kept_by_rule == 0)\n", a.Stats.PrunedRules)
	}
	b.WriteString("#\n")
	b.WriteString("# NOTE: keep this list tight. A broader entry directly costs binary size.\n")

	for _, section := range a.Sections {
		b.WriteString("\n")
		line := "# ----------------------------------------------------------------------------\n"
		b.WriteString(line)
		fmt.Fprintf(&b, "# %s\n", section.Title)
		b.WriteString(line)
		for _, comment := range section.Comment {
			fmt.Fprintf(&b, "# %s\n", comment)
		}
		b.WriteString("\n")
		for _, rule := range section.Rules {
			fmt.Fprintf(&b, "%s", rule.Key())
			if detail := strings.Join(rule.Details, "; "); detail != "" {
				fmt.Fprintf(&b, "\t# %s", detail)
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

func (a *Allowlist) sourceCounts() []string {
	sources := make([]Source, 0, len(a.Stats.DerivedBySource))
	for source := range a.Stats.DerivedBySource {
		sources = append(sources, source)
	}
	sort.Slice(sources, func(i, j int) bool { return sourceRank(sources[i]) < sourceRank(sources[j]) })
	out := make([]string, 0, len(sources))
	for _, source := range sources {
		out = append(out, fmt.Sprintf("%s %d", source, a.Stats.DerivedBySource[source]))
	}
	return out
}

// PrintVerbose writes a per-source breakdown and the top blocked packages.
func (a *Allowlist) PrintVerbose(w io.Writer) {
	fmt.Fprintf(w, "reflect-prune-allowlist-gen: %d rules (depth=%d)\n", a.RuleCount(), a.Header.Depth)
	for _, source := range sourceOrder {
		if n := a.Stats.DerivedBySource[source]; n > 0 {
			fmt.Fprintf(w, "  %-18s %5d\n", source, n)
		}
	}
	if a.Stats.PrunedRules > 0 {
		fmt.Fprintf(w, "  pass2-pruned       %5d\n", a.Stats.PrunedRules)
		for _, name := range a.Stats.PrunedRuleNames {
			fmt.Fprintf(w, "    removed (0 hits): %s\n", name)
		}
	}
	fmt.Fprintf(w, "  reflection closure: %d types, %d interfaces, %d interface impls, %d trivial interfaces skipped\n",
		a.Stats.SeenTypes, a.Stats.Interfaces, a.Stats.InterfaceImpls, a.Stats.SkippedTrivial)
	fmt.Fprintf(w, "  discovery layers: %d exported struct fields expanded, %d first-hand third-party types, %d second-hop third-party types\n",
		a.Stats.StructFields, a.Stats.ExternalFirstHand, a.Stats.ExternalSecondHop)

	if len(a.Stats.BlockedTypes) > 0 {
		type pkgCount struct {
			pkg string
			n   int
		}
		var blocked []pkgCount
		for pkg, n := range a.Stats.BlockedTypes {
			blocked = append(blocked, pkgCount{pkg, n})
		}
		sort.Slice(blocked, func(i, j int) bool {
			if blocked[i].n != blocked[j].n {
				return blocked[i].n > blocked[j].n
			}
			return blocked[i].pkg < blocked[j].pkg
		})
		fmt.Fprintf(w, "  internal boundary wall blocked types (top %d):\n", min(len(blocked), 25))
		for i, item := range blocked {
			if i >= 25 {
				break
			}
			fmt.Fprintf(w, "    %5d  %s\n", item.n, item.pkg)
		}
	}
	for _, note := range a.Stats.Notes {
		fmt.Fprintf(w, "  note: %s\n", note)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// -----------------------------------------------------------------------------
// Pass 2: prune rules that protected 0 reachable methods.
// -----------------------------------------------------------------------------

type pruneReport struct {
	KeptByRule map[string]int `json:"kept_by_rule"`
	Mode       string         `json:"mode"`
}

func loadPruneReport(path string) (*pruneReport, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read prune report %s: %w", path, err)
	}
	var report pruneReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("parse prune report %s: %w", path, err)
	}
	if report.KeptByRule == nil {
		return nil, fmt.Errorf("prune report %s has no kept_by_rule map", path)
	}
	return &report, nil
}

// pruneByReports removes every rule whose kept_by_rule hit count is 0 in ANY
// supplied report (the hit count is the minimum across builds). When the same
// allowlist is embedded in several release variants (Full and Slim), a rule
// must be reachable in every variant or `--strict-keep` fails one of them.
func pruneByReports(rules []Rule, reports []*pruneReport) (kept []Rule, removed int, removedNames []string) {
	merged := make(map[string]int)
	for i, report := range reports {
		if i == 0 {
			for key, hits := range report.KeptByRule {
				merged[key] = hits
			}
			continue
		}
		for key := range merged {
			hits, ok := report.KeptByRule[key]
			if !ok {
				hits = 0
			}
			if hits < merged[key] {
				merged[key] = hits
			}
		}
	}
	keepRules := make([]linkfilter.KeepRule, len(rules))
	for i, rule := range rules {
		keepRules[i] = rule.Keep
	}
	reachable, unreachable := linkfilter.FilterReachableKeepRules(keepRules, merged)
	reachableKeys := make(map[string]struct{}, len(reachable))
	for _, rule := range reachable {
		reachableKeys[rule.String()] = struct{}{}
	}
	for _, rule := range unreachable {
		removedNames = append(removedNames, rule.String())
	}
	sort.Strings(removedNames)
	kept = make([]Rule, 0, len(reachable))
	for _, rule := range rules {
		if _, ok := reachableKeys[rule.Key()]; ok {
			kept = append(kept, rule)
		}
	}
	return kept, len(unreachable), removedNames
}
