// Package linkfilter implements the prune filter and per-package report logic
// injected into Go's cmd/link deadcode pass by tools/reflect-prune-link.
//
// The code between the LINKER_INJECT markers is copied verbatim (through
// go:embed) into Go's cmd/link/internal/ld/deadcode.go by
// `reflect-prune-link prepare`, keeping unit tests and the patched linker
// pinned to one exact implementation.
package linkfilter

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// -----------------------------------------------------------------------------
// LINKER_INJECT_BEGIN
// The markers delimit the code that is copied verbatim into Go's
// cmd/link/internal/ld/deadcode.go. Everything below must stay self-contained:
// only stdlib imports already used by deadcode.go (fmt, os, sort, strings) and
// no references to the wrapper's non-injected code.
// -----------------------------------------------------------------------------

// SymSource is the minimal loader view needed to resolve a receiver type
// symbol. cmd/link/internal/loader.Sym is a defined uint32 type, so the
// matcher is generic over the symbol type: tests use plain uint32 while the
// injected deadcode.go uses loader.Sym.
type SymSource[T ~uint32] interface {
	SymName(sym T) string
	SymPkg(sym T) string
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

// YakReflectPruneFilter is the linker-side prune policy configured via
// exclude patterns and explicit '!' keep guards.
type YakReflectPruneFilter struct {
	all        bool
	excludes   []string
	allows     []string
	verbose    bool
	reportPath string
}

// LoadYakReflectPruneFilter reads the linker-side policy from the environment.
func LoadYakReflectPruneFilter() *YakReflectPruneFilter {
	f := &YakReflectPruneFilter{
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

// YakReflectPruneMatch reports whether a reflect-only exported method must be
// pruned. It never mutates the filter, so it is safe to call from both the
// marking loop and the report loop.
func YakReflectPruneMatch[T ~uint32](f *YakReflectPruneFilter, ldr SymSource[T], src T) bool {
	if f == nil {
		return false
	}
	name := stripGenericArgs(ldr.SymName(src))
	pkg := normalizeSymPkg(ldr.SymPkg(src))

	// Explicit '!' guards always win: a guarded package must never be pruned,
	// regardless of what its symbol names reference.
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

// finish emits a deterministic per-package prune summary. It writes the
// optional YAK_REFLECT_PRUNE_REPORT JSON document and, in verbose mode, the
// per-package counts to stderr. It never changes what is pruned.
func (f *YakReflectPruneFilter) finish(pruned int, byPackage map[string]int) {
	if f == nil {
		return
	}
	pkgs := make([]string, 0, len(byPackage))
	for pkg := range byPackage {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)

	mode := "exclude"
	if f.all {
		mode = "all"
	}
	if f.verbose {
		fmt.Fprintf(os.Stderr, "[reflect-prune] pruned %d reflect-only exported methods (mode=%s all=%v excludes=%d allows=%d)\n",
			pruned, mode, f.all, len(f.excludes), len(f.allows))
		for _, pkg := range pkgs {
			fmt.Fprintf(os.Stderr, "[reflect-prune]   %6d  %s\n", byPackage[pkg], pkg)
		}
	}

	if f.reportPath == "" {
		return
	}

	var b strings.Builder
	b.WriteString("{\n")
	fmt.Fprintf(&b, "  \"mode\": %q,\n", mode)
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

// -----------------------------------------------------------------------------
// LINKER_INJECT_END
// -----------------------------------------------------------------------------
