// Package linkfilter implements the keep-allowlist registry used by
// tools/reflect-prune-link and the exact matcher/report logic that
// reflect-prune-link injects into Go's cmd/link deadcode pass.
//
// The code between the LINKER_INJECT markers is copied verbatim (through
// go:embed) into Go's cmd/link/internal/ld/deadcode.go by
// `reflect-prune-link prepare`. Keeping a single implementation guarantees the
// allowlist parser, the matcher and the report cannot drift between the
// wrapper and the patched linker.
package linkfilter

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode"
)

// -----------------------------------------------------------------------------
// LINKER_INJECT_BEGIN
// The markers delimit the code that is copied verbatim into Go's
// cmd/link/internal/ld/deadcode.go. Everything below must stay self-contained:
// only stdlib imports already used by deadcode.go (fmt, os, sort, strings,
// unicode) and no references to the wrapper's non-injected code.
// -----------------------------------------------------------------------------

// KeepRuleKind identifies how a keep rule matches linker symbols.
type KeepRuleKind string

const (
	// KeepRuleType matches exactly one receiver type (T and *T, including
	// generic instantiations T[...]). Canonical form: type:<import/path>.<Type>.
	KeepRuleType KeepRuleKind = "type"
	// KeepRulePackage matches one package exactly. Canonical form: pkg:<import/path>.
	KeepRulePackage KeepRuleKind = "pkg"
	// KeepRulePackageSubtree matches a package and every subpackage. Canonical
	// form: pkg:<import/path>/...
	KeepRulePackageSubtree KeepRuleKind = "pkg-tree"
)

// KeepRule is one entry of a keep allowlist.
type KeepRule struct {
	Kind    KeepRuleKind
	Package string // import path owning the symbol
	Type    string // receiver type name (KeepRuleType only)
}

// String renders the canonical, stable representation used in reports, in
// YAK_REFLECT_PRUNE_KEEP_RULES and as the build-cache identity.
func (r KeepRule) String() string {
	switch r.Kind {
	case KeepRuleType:
		return "type:" + r.Package + "." + r.Type
	case KeepRulePackageSubtree:
		return "pkg:" + r.Package + "/..."
	default:
		return "pkg:" + r.Package
	}
}

// SymSource is the minimal loader view needed to resolve a receiver type
// symbol. cmd/link/internal/loader.Sym is a defined uint32 type, so the
// matcher is generic over the symbol type: tests use plain uint32 while the
// injected deadcode.go uses loader.Sym.
type SymSource[T ~uint32] interface {
	SymName(sym T) string
	SymPkg(sym T) string
}

// KeepAllowlistProvider is the pluggable allowlist producer interface. The
// linker only needs the rules; any future generator (querying a runtime
// registry, a coverage profile, a golden reflection dump, ...) can implement
// this interface and be plugged in without touching the linker.
type KeepAllowlistProvider interface {
	// Description names the producer for logs and reports.
	Description() string
	// KeepRules returns the allowlist rules to keep.
	KeepRules() ([]KeepRule, error)
}

// stripGenericArgs removes bracketed type-argument lists from a linker symbol
// name, handling nested brackets.
//
// Generic instantiations carry their concrete type arguments inside "[...]",
// e.g.
//
//	github.com/yaklang/yaklang/common/utils/omap.(*OrderedMap[string,*github.com/yaklang/yaklang/common/yak/ssa.Function]).Get
//
// Matching the raw name would treat that omap method as a common/yak/ssa
// symbol (or as an ANTLR parser symbol) and prune it, which then panics when
// the script engine reflects over *omap.OrderedMap. Matching only the receiver
// type before "[...]" keeps the owning package boundary intact.
func stripGenericArgs(name string) string {
	if !strings.ContainsRune(name, '[') {
		return name
	}
	var b strings.Builder
	b.Grow(len(name))
	depth := 0
	for _, r := range name {
		switch r {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// StripKeepGenericArgs is the exported variant used by the wrapper/tests.
func StripKeepGenericArgs(name string) string { return stripGenericArgs(name) }

// normalizeSymPkg returns the owning package with a trailing dot so package
// level patterns (e.g. "common/yak/ssaapi.") match the package itself, not only
// symbol names that happen to contain it.
func normalizeSymPkg(pkg string) string {
	pkg = strings.TrimSpace(pkg)
	if pkg == "" || strings.HasSuffix(pkg, ".") {
		return pkg
	}
	return pkg + "."
}

func keepPackagePathError(pkg string) error {
	switch {
	case pkg == "":
		return fmt.Errorf("empty package path")
	case strings.ContainsAny(pkg, " \t\r\n#,*[]"):
		return fmt.Errorf("invalid package path %q", pkg)
	case strings.HasPrefix(pkg, "/"), strings.HasSuffix(pkg, "/"):
		return fmt.Errorf("invalid package path %q", pkg)
	}
	return nil
}

func newKeepTypeRule(pkg, typ string) (KeepRule, error) {
	pkg = strings.TrimSpace(pkg)
	typ = strings.TrimPrefix(strings.TrimSpace(typ), "*")
	if err := keepPackagePathError(pkg); err != nil {
		return KeepRule{}, err
	}
	if typ == "" || strings.ContainsAny(typ, " \t\r\n#,.*/[]") {
		return KeepRule{}, fmt.Errorf("invalid type name %q", typ)
	}
	return KeepRule{Kind: KeepRuleType, Package: pkg, Type: typ}, nil
}

// splitPlainKeepType reports whether a bare entry of the form <pkg>.<Type> names
// a receiver type. Only an exported trailing element (uppercase first rune, no
// slash) is treated as a type so bare package paths keep working.
func splitPlainKeepType(entry string) (pkg, typ string, ok bool) {
	entry = stripGenericArgs(entry)
	idx := strings.LastIndexByte(entry, '.')
	if idx <= 0 || idx == len(entry)-1 {
		return "", "", false
	}
	pkg, typ = entry[:idx], entry[idx+1:]
	if strings.ContainsAny(typ, "/") {
		return "", "", false
	}
	if !unicode.IsUpper([]rune(typ)[0]) {
		return "", "", false
	}
	if keepPackagePathError(pkg) != nil {
		return "", "", false
	}
	return pkg, typ, true
}

func parseKeepTypeRule(raw string) (KeepRule, error) {
	raw = stripGenericArgs(strings.TrimSpace(raw))
	raw = strings.TrimPrefix(raw, "*")
	idx := strings.LastIndexByte(raw, '.')
	if idx <= 0 || idx == len(raw)-1 {
		return KeepRule{}, fmt.Errorf("type rule must be <import/path>.<TypeName>, got %q", raw)
	}
	return newKeepTypeRule(raw[:idx], raw[idx+1:])
}

func parseKeepPackageRule(raw string) (KeepRule, error) {
	raw = strings.TrimSpace(raw)
	kind := KeepRulePackage
	switch {
	case strings.HasSuffix(raw, "/..."):
		raw = strings.TrimSuffix(raw, "/...")
		kind = KeepRulePackageSubtree
	case strings.HasSuffix(raw, ".*"):
		raw = strings.TrimSuffix(raw, ".*")
	}
	raw = strings.TrimSuffix(strings.TrimSpace(raw), "/")
	if err := keepPackagePathError(raw); err != nil {
		return KeepRule{}, err
	}
	return KeepRule{Kind: kind, Package: raw}, nil
}

// ParseKeepRule parses one allowlist entry. Supported forms:
//
//	type:<import/path>.<TypeName>   exact receiver type (T and *T)
//	<import/path>.<TypeName>        same, plain form (exported type name)
//	pkg:<import/path> | <pkg>.*     exact owning package
//	pkg:<import/path>/... | <pkg>/...  package subtree
//	<import/path>                   exact owning package (plain form)
//
// A leading '!' (legacy allow marker) is ignored.
func ParseKeepRule(entry string) (KeepRule, error) {
	entry = strings.TrimSpace(entry)
	entry = strings.TrimSpace(strings.TrimPrefix(entry, "!"))
	if entry == "" {
		return KeepRule{}, fmt.Errorf("empty rule")
	}
	lower := strings.ToLower(entry)
	if strings.HasPrefix(lower, "type:") {
		return parseKeepTypeRule(strings.TrimSpace(entry[len("type:"):]))
	}
	if strings.HasPrefix(lower, "pkg:") {
		return parseKeepPackageRule(strings.TrimSpace(entry[len("pkg:"):]))
	}
	if strings.HasSuffix(entry, "/...") || strings.HasSuffix(entry, ".*") {
		return parseKeepPackageRule(entry)
	}
	if pkg, typ, ok := splitPlainKeepType(entry); ok {
		return newKeepTypeRule(pkg, typ)
	}
	return parseKeepPackageRule(entry)
}

// ParseKeepAllowlist parses a line-based allowlist document. '#' starts a
// comment, blank lines are ignored, entries are trimmed and deduplicated.
func ParseKeepAllowlist(raw string) ([]KeepRule, error) {
	var rules []KeepRule
	seen := make(map[string]struct{})
	for i, line := range strings.Split(raw, "\n") {
		entry := line
		if idx := strings.IndexByte(entry, '#'); idx >= 0 {
			entry = entry[:idx]
		}
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		rule, err := ParseKeepRule(entry)
		if err != nil {
			return nil, fmt.Errorf("keep allowlist line %d %q: %w", i+1, strings.TrimSpace(line), err)
		}
		key := rule.String()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		rules = append(rules, rule)
	}
	return rules, nil
}

// FormatKeepAllowlist renders rules in canonical line-based form.
func FormatKeepAllowlist(rules []KeepRule) string {
	var b strings.Builder
	for _, rule := range rules {
		b.WriteString(rule.String())
		b.WriteByte('\n')
	}
	return b.String()
}

// LoadKeepAllowlist reads and parses an allowlist file.
func LoadKeepAllowlist(path string) ([]KeepRule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read keep allowlist %s: %w", path, err)
	}
	rules, err := ParseKeepAllowlist(string(data))
	if err != nil {
		return nil, fmt.Errorf("parse keep allowlist %s: %w", path, err)
	}
	if len(rules) == 0 {
		return nil, fmt.Errorf("keep allowlist %s contains no rules", path)
	}
	return rules, nil
}

// FilterReachableKeepRules splits rules into reachable ones (kept at least one
// reachable reflect-only method) and unreachable ones (matched nothing). An
// allowlist entry that matches 0 reachable methods is dead weight and must not
// ship: it either names an unreachable package/type, or it protects a method
// the linker would have kept anyway.
func FilterReachableKeepRules(rules []KeepRule, keptByRule map[string]int) (reachable, unreachable []KeepRule) {
	for _, rule := range rules {
		if keptByRule[rule.String()] > 0 {
			reachable = append(reachable, rule)
			continue
		}
		unreachable = append(unreachable, rule)
	}
	return reachable, unreachable
}

func dedupeKeepRules(rules []KeepRule) []KeepRule {
	if len(rules) < 2 {
		return rules
	}
	seen := make(map[string]struct{}, len(rules))
	out := make([]KeepRule, 0, len(rules))
	for _, rule := range rules {
		key := rule.String()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, rule)
	}
	return out
}

// YakReflectPruneFilter is the linker-side prune policy: legacy exclude
// patterns, explicit allow overrides and the keep allowlist registry.
type YakReflectPruneFilter struct {
	all        bool
	excludes   []string
	allows     []string
	keepRules  []KeepRule
	ruleHits   []int
	strictKeep bool
	verbose    bool
	reportPath string
	debugSyms  bool
	debugSeen  map[string]struct{}
}

// LoadYakReflectPruneFilter reads the linker-side policy from the environment.
// An invalid allowlist aborts the link loudly instead of silently pruning
// everything.
func LoadYakReflectPruneFilter() *YakReflectPruneFilter {
	f := &YakReflectPruneFilter{
		verbose:    os.Getenv("YAK_REFLECT_PRUNE_VERBOSE") == "1",
		reportPath: strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_REPORT")),
		strictKeep: os.Getenv("YAK_REFLECT_PRUNE_STRICT_KEEP") == "1",
		debugSyms:  os.Getenv("YAK_REFLECT_PRUNE_DEBUG_SYMBOLS") == "1",
	}

	if fp := strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_KEEP_FILE")); fp != "" {
		rules, err := LoadKeepAllowlist(fp)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[reflect-prune] %v\n", err)
			os.Exit(1)
		}
		f.keepRules = append(f.keepRules, rules...)
	}
	if raw := strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_KEEP_RULES")); raw != "" {
		rules, err := ParseKeepAllowlist(raw)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[reflect-prune] %v\n", err)
			os.Exit(1)
		}
		f.keepRules = append(f.keepRules, rules...)
	}
	f.keepRules = dedupeKeepRules(f.keepRules)

	var rawParts []string
	if v := strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_EXCLUDE")); v != "" {
		rawParts = append(rawParts, v)
	}
	if fp := strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_EXCLUDE_FILE")); fp != "" {
		if data, err := os.ReadFile(fp); err == nil {
			rawParts = append(rawParts, string(data))
		}
	}
	for _, raw := range rawParts {
		for _, line := range strings.Split(raw, "\n") {
			if idx := strings.IndexByte(line, '#'); idx >= 0 {
				line = line[:idx]
			}
			for _, tok := range strings.Split(line, ",") {
				tok = strings.TrimSpace(tok)
				if tok == "" {
					continue
				}
				if tok == "ALL" {
					f.all = true
					continue
				}
				if strings.HasPrefix(tok, "!") {
					if pat := strings.TrimSpace(tok[1:]); pat != "" {
						f.allows = append(f.allows, pat)
					}
					continue
				}
				f.excludes = append(f.excludes, tok)
			}
		}
	}

	// A keep allowlist is by definition "prune all reflect-only exported
	// methods that no rule protects".
	if len(f.keepRules) > 0 {
		f.all = true
	}
	if !f.all && len(f.excludes) == 0 {
		return nil
	}
	f.ruleHits = make([]int, len(f.keepRules))
	return f
}

// yakReflectReceiver resolves the receiver type (package + type name) and the
// stripped full symbol name of a type symbol. Both value symbol names
// (pkg.Type) and pointer symbol names (*pkg.Type) are supported, as are
// generic instantiations (pkg.Type[go.shape.int]).
func yakReflectReceiver[T ~uint32](ldr SymSource[T], src T) (pkg, typ, full string) {
	name := stripGenericArgs(ldr.SymName(src))
	name = strings.TrimPrefix(name, "type:")
	name = strings.TrimPrefix(name, "*")
	pkg = ldr.SymPkg(src)
	if pkg != "" {
		if rest, ok := strings.CutPrefix(name, pkg+"."); ok {
			return pkg, rest, name
		}
	}
	if idx := strings.LastIndexByte(name, '.'); idx > 0 {
		return name[:idx], name[idx+1:], name
	}
	return pkg, name, name
}

// yakReflectKeepRuleIndexForReceiver is the single keep-rule matcher. It is
// shared by the patched linker (which matches linker symbol names) and by the
// documentation generator (which matches reflect.Type identities), so the
// documented method surface can never drift from the shipped binary.
//
// pkg is the owning import path, typ the receiver type name with generic type
// arguments stripped and full the package-qualified name used as a defensive
// fallback for symbols without package metadata.
func yakReflectKeepRuleIndexForReceiver(rules []KeepRule, pkg, typ, full string) int {
	for i, rule := range rules {
		switch rule.Kind {
		case KeepRuleType:
			if pkg == rule.Package && typ == rule.Type {
				return i
			}
			// Defensive fallback for symbols without package metadata.
			if pkg == "" && full == rule.Package+"."+rule.Type {
				return i
			}
		case KeepRulePackageSubtree:
			if pkg == rule.Package || strings.HasPrefix(pkg, rule.Package+"/") {
				return i
			}
		default:
			if pkg == rule.Package {
				return i
			}
		}
	}
	return -1
}

// yakReflectKeepRuleIndex returns the index of the first keep rule matching the
// receiver type symbol, or -1.
func yakReflectKeepRuleIndex[T ~uint32](f *YakReflectPruneFilter, ldr SymSource[T], src T) int {
	if f == nil || len(f.keepRules) == 0 {
		return -1
	}
	pkg, typ, full := yakReflectReceiver(ldr, src)
	return yakReflectKeepRuleIndexForReceiver(f.keepRules, pkg, typ, full)
}

// YakReflectPruneMatch reports whether a reflect-only exported method must be
// pruned. It never mutates the filter, so it is safe to call from both the
// marking loop and the report loop.
func YakReflectPruneMatch[T ~uint32](f *YakReflectPruneFilter, ldr SymSource[T], src T) bool {
	if f == nil {
		return false
	}
	name := stripGenericArgs(ldr.SymName(src))
	pkg := normalizeSymPkg(ldr.SymPkg(src))

	// Allowlist overrides always win: an allowlisted package must never be
	// pruned, regardless of what its symbol names reference.
	for _, a := range f.allows {
		if strings.Contains(name, a) || (pkg != "" && strings.Contains(pkg, a)) {
			return false
		}
	}
	if len(f.keepRules) > 0 {
		return yakReflectKeepRuleIndex(f, ldr, src) < 0
	}
	if f.all {
		return true
	}
	for _, p := range f.excludes {
		if strings.Contains(name, p) || (pkg != "" && strings.Contains(pkg, p)) {
			return true
		}
	}
	return false
}

// YakReflectPruneMatchTracked is YakReflectPruneMatch plus per-rule hit
// accounting. The deadcode pass calls it exactly once per kept method, so
// ruleHits is the number of reachable reflect-only methods each keep rule
// actually protected.
func YakReflectPruneMatchTracked[T ~uint32](f *YakReflectPruneFilter, ldr SymSource[T], src T) bool {
	if f == nil {
		return false
	}
	prune := YakReflectPruneMatch(f, ldr, src)
	if !prune {
		if idx := yakReflectKeepRuleIndex(f, ldr, src); idx >= 0 {
			f.ruleHits[idx]++
		}
	}
	if f.debugSyms {
		if f.debugSeen == nil {
			f.debugSeen = make(map[string]struct{})
		}
		name := ldr.SymName(src)
		if _, ok := f.debugSeen[name]; !ok {
			f.debugSeen[name] = struct{}{}
			pkg, typ, _ := yakReflectReceiver(ldr, src)
			fmt.Fprintf(os.Stderr, "[reflect-prune] candidate sym=%q pkg=%q typ=%q prune=%v\n", name, pkg, typ, prune)
		}
	}
	return prune
}

// YakReflectPrunePackageName resolves the owning package of a linker symbol so
// pruned methods can be reported per package (auditable: e.g.
// common/yak/ssa: 886).
func YakReflectPrunePackageName[T ~uint32](ldr SymSource[T], src T) string {
	if pkg := ldr.SymPkg(src); pkg != "" {
		return pkg
	}
	name := ldr.SymName(src)
	if idx := strings.LastIndex(name, "."); idx > 0 {
		return name[:idx]
	}
	return "<unknown>"
}

// finish emits a deterministic per-package + per-rule prune summary. It writes
// the optional YAK_REFLECT_PRUNE_REPORT JSON document and, in verbose mode, the
// top packages to stderr. It never changes what is pruned. The returned rules
// are the allowlist entries that matched 0 reachable reflect-only methods.
func (f *YakReflectPruneFilter) finish(pruned int, byPackage map[string]int) []string {
	if f == nil {
		return nil
	}
	pkgs := make([]string, 0, len(byPackage))
	for pkg := range byPackage {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)

	ruleNames := make([]string, 0, len(f.keepRules))
	keptByRule := make(map[string]int, len(f.keepRules))
	var unreachable []string
	for i, rule := range f.keepRules {
		key := rule.String()
		ruleNames = append(ruleNames, key)
		keptByRule[key] = f.ruleHits[i]
		if f.ruleHits[i] <= 0 {
			unreachable = append(unreachable, key)
		}
	}
	sort.Strings(ruleNames)
	sort.Strings(unreachable)

	if f.verbose {
		mode := "exclude"
		switch {
		case len(f.keepRules) > 0:
			mode = "allowlist"
		case f.all:
			mode = "all"
		}
		fmt.Fprintf(os.Stderr, "[reflect-prune] pruned %d reflect-only exported methods (mode=%s all=%v excludes=%d allows=%d keep_rules=%d)\n",
			pruned, mode, f.all, len(f.excludes), len(f.allows), len(f.keepRules))
		for _, pkg := range pkgs {
			fmt.Fprintf(os.Stderr, "[reflect-prune]   %6d  %s\n", byPackage[pkg], pkg)
		}
		for _, rule := range ruleNames {
			fmt.Fprintf(os.Stderr, "[reflect-prune]   kept %6d  %s\n", keptByRule[rule], rule)
		}
		for _, rule := range unreachable {
			fmt.Fprintf(os.Stderr, "[reflect-prune]   WARNING unreachable keep rule: %s\n", rule)
		}
	}

	if f.reportPath == "" {
		return unreachable
	}

	var b strings.Builder
	b.WriteString("{\n")
	mode := "exclude"
	switch {
	case len(f.keepRules) > 0:
		mode = "allowlist"
	case f.all:
		mode = "all"
	}
	fmt.Fprintf(&b, "  \"mode\": %q,\n", mode)
	fmt.Fprintf(&b, "  \"all\": %v,\n", f.all)
	fmt.Fprintf(&b, "  \"exclude_patterns\": %d,\n", len(f.excludes))
	fmt.Fprintf(&b, "  \"allow_patterns\": %d,\n", len(f.allows))
	fmt.Fprintf(&b, "  \"keep_rules\": %d,\n", len(f.keepRules))
	fmt.Fprintf(&b, "  \"strict_keep\": %v,\n", f.strictKeep)
	fmt.Fprintf(&b, "  \"total_pruned\": %d,\n", pruned)
	b.WriteString("  \"kept_by_rule\": {")
	for i, rule := range ruleNames {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "\n    %q: %d", rule, keptByRule[rule])
	}
	if len(ruleNames) > 0 {
		b.WriteString("\n  ")
	}
	b.WriteString("},\n")
	b.WriteString("  \"unreachable_keep_rules\": [")
	for i, rule := range unreachable {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "\n    %q", rule)
	}
	if len(unreachable) > 0 {
		b.WriteString("\n  ")
	}
	b.WriteString("],\n")
	b.WriteString("  \"pruned_by_package\": {")
	for i, pkg := range pkgs {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "\n    %q: %d", pkg, byPackage[pkg])
	}
	if len(pkgs) > 0 {
		b.WriteString("\n  ")
	}
	b.WriteString("}\n}\n")

	if err := os.WriteFile(f.reportPath, []byte(b.String()), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "[reflect-prune] failed to write per-package prune report %s: %v\n", f.reportPath, err)
		return unreachable
	}
	if f.verbose {
		fmt.Fprintf(os.Stderr, "[reflect-prune] wrote per-package prune report to %s (%d packages, %d keep rules)\n", f.reportPath, len(pkgs), len(f.keepRules))
	}
	return unreachable
}

// -----------------------------------------------------------------------------
// LINKER_INJECT_END
// -----------------------------------------------------------------------------
