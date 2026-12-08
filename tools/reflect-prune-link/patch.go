package main

import (
	_ "embed"
	"fmt"
	"strings"
)

const (
	deadcodeImportAnchor = "\t\"strings\"\n"
	deadcodeLoopAnchor   = "\t\t\tif (d.reflectSeen && (m.isExported() || d.dynlink)) || d.ifaceMethod[m.m] || d.genericIfaceMethod[m.m.name] {"
	deadcodeAfterLoop    = "\t\td.flood()\n\t}\n"

	injectBeginMarker = "// LINKER_INJECT_BEGIN"
	injectEndMarker   = "// LINKER_INJECT_END"
)

// linkFilterSource is the exact source of the allowlist registry + matcher that
// the wrapper and the patched linker share. Only the marked section is injected
// into cmd/link's deadcode.go, so both sides run identical parsing, matching and
// reporting logic.
//
//go:embed linkfilter/linkfilter.go
var linkFilterSource string

// DeadcodeHelperBlock returns the linker helper source injected into
// cmd/link/internal/ld/deadcode.go. It fails loudly if the shared source loses
// its injection markers (which would silently desynchronise the wrapper from
// the patched linker).
func DeadcodeHelperBlock() (string, error) {
	begin := strings.Index(linkFilterSource, injectBeginMarker)
	if begin < 0 {
		return "", fmt.Errorf("linkfilter source is missing %q", injectBeginMarker)
	}
	begin += len(injectBeginMarker)
	end := strings.Index(linkFilterSource[begin:], injectEndMarker)
	if end < 0 {
		return "", fmt.Errorf("linkfilter source is missing %q", injectEndMarker)
	}
	body := linkFilterSource[begin : begin+end]
	if strings.TrimSpace(body) == "" {
		return "", fmt.Errorf("linkfilter injection block is empty")
	}
	return body, nil
}

// PatchDeadcodeSource injects selective reflectSeen method-pruning support
// into Go's cmd/link/internal/ld/deadcode.go without mutating GOROOT.
//
// It verifies exact anchor lines so a future Go toolchain upgrade fails loudly
// instead of silently producing an unpatched linker.
func PatchDeadcodeSource(orig []byte) ([]byte, error) {
	src := string(orig)

	if strings.Contains(src, "LoadYakReflectPruneFilter") {
		return orig, nil
	}

	helper, err := DeadcodeHelperBlock()
	if err != nil {
		return nil, err
	}

	if !strings.Contains(src, deadcodeLoopAnchor) {
		return nil, fmt.Errorf("deadcode.go anchor not found: %q (Go toolchain version may have changed)", strings.TrimSpace(deadcodeLoopAnchor))
	}
	if !strings.Contains(src, deadcodeAfterLoop) {
		return nil, fmt.Errorf("deadcode.go post-loop anchor not found (Go toolchain version may have changed)")
	}

	// Ensure the imports used by the injected helper are present.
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
		"\tyakReflectFilter := LoadYakReflectPruneFilter()\n"+forLoopStart,
		1,
	)

	// Gate reflectSeen retention on !YakReflectPruneMatchTracked(...).
	// Direct calls and interface-satisfying methods remain 100% untouched.
	patchedCond := "\t\t\tif (d.reflectSeen && (m.isExported() || d.dynlink) && !YakReflectPruneMatchTracked(yakReflectFilter, d.ldr, m.src)) || d.ifaceMethod[m.m] || d.genericIfaceMethod[m.m.name] {"
	src = strings.Replace(src, deadcodeLoopAnchor, patchedCond, 1)

	// Optional verbose / machine-readable per-package + per-rule report after
	// the loop finishes. Purely diagnostic for pruning decisions, but
	// --strict-keep turns unreachable allowlist entries into a hard link error.
	const verboseReport = "\t\td.flood()\n\t}\n" +
		"\tif yakReflectFilter != nil && d.reflectSeen && (yakReflectFilter.verbose || yakReflectFilter.reportPath != \"\" || yakReflectFilter.strictKeep) {\n" +
		"\t\tprunedCount := 0\n" +
		"\t\tprunedByPackage := make(map[string]int)\n" +
		"\t\tfor _, m := range d.markableMethods {\n" +
		"\t\t\tif (m.isExported() || d.dynlink) && YakReflectPruneMatch(yakReflectFilter, d.ldr, m.src) {\n" +
		"\t\t\t\tprunedCount++\n" +
		"\t\t\t\tprunedByPackage[YakReflectPrunePackageName(d.ldr, m.src)]++\n" +
		"\t\t\t}\n" +
		"\t\t}\n" +
		"\t\tunreachableKeepRules := yakReflectFilter.finish(prunedCount, prunedByPackage)\n" +
		"\t\tif yakReflectFilter.strictKeep && len(unreachableKeepRules) > 0 {\n" +
		"\t\t\tfor _, rule := range unreachableKeepRules {\n" +
		"\t\t\t\tfmt.Fprintf(os.Stderr, \"[reflect-prune] unreachable keep rule (matched 0 reachable reflect-only methods): %s\\n\", rule)\n" +
		"\t\t\t}\n" +
		"\t\t\tfmt.Fprintf(os.Stderr, \"[reflect-prune] %d keep allowlist rule(s) are unreachable or dead; refusing to link (--strict-keep)\\n\", len(unreachableKeepRules))\n" +
		"\t\t\tos.Exit(1)\n" +
		"\t\t}\n" +
		"\t}\n"
	src = strings.Replace(src, deadcodeAfterLoop, verboseReport, 1)

	src += "\n" + strings.TrimSpace(helper) + "\n"
	return []byte(src), nil
}
