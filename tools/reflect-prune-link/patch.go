package main

import (
	"fmt"
	"strings"
)

const (
	deadcodeImportAnchor = "\t\"strings\"\n"
	deadcodeLoopAnchor   = "\t\t\tif (d.reflectSeen && (m.isExported() || d.dynlink)) || d.ifaceMethod[m.m] || d.genericIfaceMethod[m.m.name] {"
	deadcodeAfterLoop    = "\t\td.flood()\n\t}\n"
)

const deadcodeHelperBlock = `
type yakReflectPruneFilter struct {
	all        bool
	excludes   []string
	allows     []string
	verbose    bool
	reportPath string
}

func loadYakReflectPruneFilter() *yakReflectPruneFilter {
	f := &yakReflectPruneFilter{
		verbose:    os.Getenv("YAK_REFLECT_PRUNE_VERBOSE") == "1",
		reportPath: strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_REPORT")),
	}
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
	if !f.all && len(f.excludes) == 0 {
		return nil
	}
	return f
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

func (f *yakReflectPruneFilter) match(ldr *loader.Loader, src loader.Sym) bool {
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

// packageName resolves the owning package of a linker symbol so pruned methods
// can be reported per package (auditable: e.g. common/yak/ssa: 886).
func (f *yakReflectPruneFilter) packageName(ldr *loader.Loader, src loader.Sym) string {
	if pkg := ldr.SymPkg(src); pkg != "" {
		return pkg
	}
	name := ldr.SymName(src)
	if idx := strings.LastIndex(name, "."); idx > 0 {
		return name[:idx]
	}
	return "<unknown>"
}

// report emits a deterministic per-package prune summary. It writes the
// optional YAK_REFLECT_PRUNE_REPORT JSON document and, in verbose mode, the
// top packages to stderr. It never changes what is pruned.
func (f *yakReflectPruneFilter) report(pruned int, byPackage map[string]int) {
	if f == nil {
		return
	}
	pkgs := make([]string, 0, len(byPackage))
	for pkg := range byPackage {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)

	if f.verbose {
		fmt.Fprintf(os.Stderr, "[reflect-prune] pruned %d reflect-only exported methods (all=%v excludes=%d allows=%d)\n", pruned, f.all, len(f.excludes), len(f.allows))
		for _, pkg := range pkgs {
			fmt.Fprintf(os.Stderr, "[reflect-prune]   %6d  %s\n", byPackage[pkg], pkg)
		}
	}

	if f.reportPath == "" {
		return
	}

	var b strings.Builder
	b.WriteString("{\n")
	fmt.Fprintf(&b, "  \"all\": %v,\n", f.all)
	fmt.Fprintf(&b, "  \"exclude_patterns\": %d,\n", len(f.excludes))
	fmt.Fprintf(&b, "  \"allow_patterns\": %d,\n", len(f.allows))
	fmt.Fprintf(&b, "  \"total_pruned\": %d,\n", pruned)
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
		return
	}
	if f.verbose {
		fmt.Fprintf(os.Stderr, "[reflect-prune] wrote per-package prune report to %s (%d packages)\n", f.reportPath, len(pkgs))
	}
}
`

// PatchDeadcodeSource injects selective reflectSeen method-pruning support
// into Go's cmd/link/internal/ld/deadcode.go without mutating GOROOT.
//
// It verifies exact anchor lines so a future Go toolchain upgrade fails loudly
// instead of silently producing an unpatched linker.
func PatchDeadcodeSource(orig []byte) ([]byte, error) {
	src := string(orig)

	if strings.Contains(src, "loadYakReflectPruneFilter") {
		return orig, nil
	}

	if !strings.Contains(src, deadcodeLoopAnchor) {
		return nil, fmt.Errorf("deadcode.go anchor not found: %q (Go toolchain version may have changed)", strings.TrimSpace(deadcodeLoopAnchor))
	}
	if !strings.Contains(src, deadcodeAfterLoop) {
		return nil, fmt.Errorf("deadcode.go post-loop anchor not found (Go toolchain version may have changed)")
	}

	// Ensure "os" and "sort" are imported (used by the prune filter/report).
	extraImports := ""
	if !strings.Contains(src, "\"os\"") {
		extraImports += "\t\"os\"\n"
	}
	if !strings.Contains(src, "\"sort\"") {
		extraImports += "\t\"sort\"\n"
	}
	if extraImports != "" {
		if !strings.Contains(src, deadcodeImportAnchor) {
			return nil, fmt.Errorf("deadcode.go import anchor not found")
		}
		src = strings.Replace(src, deadcodeImportAnchor, extraImports+deadcodeImportAnchor, 1)
	}

	// Initialize filter right before the method-marking loop.
	const forLoopStart = "\tfor {\n\t\t// Mark all methods that could satisfy a discovered"
	if !strings.Contains(src, forLoopStart) {
		return nil, fmt.Errorf("deadcode.go for-loop anchor not found")
	}
	src = strings.Replace(
		src,
		forLoopStart,
		"\tyakReflectFilter := loadYakReflectPruneFilter()\n"+forLoopStart,
		1,
	)

	// Gate reflectSeen retention on !yakReflectFilter.match(d.ldr, m.src).
	// Direct calls and interface-satisfying methods remain 100% untouched.
	patchedCond := "\t\t\tif (d.reflectSeen && (m.isExported() || d.dynlink) && !yakReflectFilter.match(d.ldr, m.src)) || d.ifaceMethod[m.m] || d.genericIfaceMethod[m.m.name] {"
	src = strings.Replace(src, deadcodeLoopAnchor, patchedCond, 1)

	// Optional verbose / machine-readable per-package report after the loop finishes.
	// Purely diagnostic: pruning decisions are untouched.
	const verboseReport = "\t\td.flood()\n\t}\n" +
		"\tif yakReflectFilter != nil && d.reflectSeen && (yakReflectFilter.verbose || yakReflectFilter.reportPath != \"\") {\n" +
		"\t\tprunedCount := 0\n" +
		"\t\tprunedByPackage := make(map[string]int)\n" +
		"\t\tfor _, m := range d.markableMethods {\n" +
		"\t\t\tif (m.isExported() || d.dynlink) && yakReflectFilter.match(d.ldr, m.src) {\n" +
		"\t\t\t\tprunedCount++\n" +
		"\t\t\t\tprunedByPackage[yakReflectFilter.packageName(d.ldr, m.src)]++\n" +
		"\t\t\t}\n" +
		"\t\t}\n" +
		"\t\tyakReflectFilter.report(prunedCount, prunedByPackage)\n" +
		"\t}\n"
	src = strings.Replace(src, deadcodeAfterLoop, verboseReport, 1)

	src += deadcodeHelperBlock
	return []byte(src), nil
}
