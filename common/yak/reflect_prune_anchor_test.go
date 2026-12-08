package yak

// Reflection-pruning anchor tests.
//
// These tests are the deterministic, CI-enforced safety net for the
// `tools/reflect-prune-link` release linker (PR #5488). They are designed to:
//
//   - PASS on a stock `go test` build (proving zero false positives), and
//   - FAIL LOUDLY when the test binary is linked with an over-aggressive
//     reflection-pruning profile (e.g. the current `tier2`), because the Yak
//     script engine reflects over its exported globals and the reachable type
//     closure (documentation helper, yak2ssa extern type inspection, yakvm
//     native field/method access).
//
// The traversal below intentionally mirrors the real reflection surface of the
// Yak script engine:
//
//   - roots: the real `NewYakEngine` / `DocumentHelperWithVerboseInfo` global
//     function table (`engine.GetFntable()`), plus a few explicit root types so
//     coverage does not depend on lazy registration;
//   - exported struct fields, pointer/slice/array/map/chan elements and
//     function parameter/result types are all traversed;
//   - for every named/struct type T both T and *T are visited (skipping *T
//     under-reports the pruned-method panics by ~150x);
//   - every visited reflect.Type has NumMethod()/Method(i) probed inside a
//     per-call recover, so ALL panicking entries are collected instead of
//     aborting on the first one.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"testing"

	"github.com/yaklang/goja"
	"github.com/yaklang/yaklang/common/pcapx"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/antlr4yak/yakvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/yaklang"
)

const (
	reflectGoldenOutEnv     = "YAK_REFLECT_GOLDEN_OUT"
	reflectGoldenCompareEnv = "YAK_REFLECT_GOLDEN_COMPARE"

	reflectPruneTopPanicGroups = 20
)

// reflectPruneGoldenEntry is one deterministic NDJSON line of the reflection
// probe output. `Panic` is empty for healthy entries.
type reflectPruneGoldenEntry struct {
	Type       string `json:"type"`
	NumMethod  int    `json:"num_method"`
	Index      int    `json:"index"`
	MethodName string `json:"method_name"`
	MethodType string `json:"method_type"`
	Panic      string `json:"panic"`
}

type reflectPrunePanic struct {
	TypeName  string
	Package   string
	Index     int
	NumMethod int
	Err       string
}

func (p reflectPrunePanic) String() string {
	return fmt.Sprintf("%s#%d (package=%s, num_method=%d): %s", p.TypeName, p.Index, p.Package, p.NumMethod, p.Err)
}

// appendDynamicRoots records the concrete types exposed by a live global value.
// The engine exposes libs as nested `map[string]interface{}` values, so type-only
// traversal would miss every `ssa.*`, `str.*`, `pcapx.*` ... registration.
func appendDynamicRoots(v reflect.Value, out *[]reflect.Type, depth int) {
	if !v.IsValid() {
		return
	}
	if v.Kind() == reflect.Interface {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	if !v.IsValid() {
		return
	}
	*out = append(*out, v.Type())
	if depth <= 0 {
		return
	}
	switch v.Kind() {
	case reflect.Map:
		if v.IsNil() {
			return
		}
		iter := v.MapRange()
		for iter.Next() {
			appendDynamicRoots(iter.Value(), out, depth-1)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			appendDynamicRoots(v.Index(i), out, depth-1)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !v.Type().Field(i).IsExported() {
				continue
			}
			appendDynamicRoots(v.Field(i), out, depth-1)
		}
	case reflect.Pointer:
		if !v.IsNil() {
			appendDynamicRoots(v.Elem(), out, depth-1)
		}
	}
}

// reflectPruneRootTypes returns the real script-engine reflection roots plus a
// small set of explicit roots that must always be part of the closure.
func reflectPruneRootTypes(t *testing.T) []reflect.Type {
	t.Helper()

	engine := yaklang.New()
	fntable := engine.GetFntable()
	if len(fntable) == 0 {
		t.Fatalf("yak script engine global function table is empty; reflection roots unavailable")
	}

	names := make([]string, 0, len(fntable))
	for name := range fntable {
		names = append(names, name)
	}
	sort.Strings(names)

	roots := make([]reflect.Type, 0, len(fntable)*4+8)
	for _, name := range names {
		appendDynamicRoots(reflect.ValueOf(fntable[name]), &roots, 4)
	}

	// Explicit roots: guarantee coverage even if a global is registered lazily.
	roots = append(roots,
		reflect.TypeOf((*ssaapi.Program)(nil)),
		reflect.TypeOf((*ssaapi.SyntaxFlowResult)(nil)),
		reflect.TypeOf((*ssa.Program)(nil)),
		reflect.TypeOf((*goja.Runtime)(nil)),
		reflect.TypeOf((*yakvm.VirtualMachine)(nil)),
		reflect.TypeOf((*pcapx.Config)(nil)),
	)
	return roots
}

// collectReflectClosure walks the reachable type closure from roots.
func collectReflectClosure(roots []reflect.Type) []reflect.Type {
	seen := make(map[reflect.Type]struct{}, 4096)
	queue := make([]reflect.Type, 0, 4096)

	push := func(typ reflect.Type) {
		if typ == nil {
			return
		}
		if _, ok := seen[typ]; ok {
			return
		}
		seen[typ] = struct{}{}
		queue = append(queue, typ)
	}

	for _, root := range roots {
		push(root)
	}

	for i := 0; i < len(queue); i++ {
		typ := queue[i]

		// Mirror the script engine's reflection surface: pointer/slice/array/
		// map/chan elements, function signatures, and exported struct fields.
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Chan:
			push(typ.Elem())
		case reflect.Map:
			push(typ.Key())
			push(typ.Elem())
		case reflect.Func:
			for j := 0; j < typ.NumIn(); j++ {
				push(typ.In(j))
			}
			for j := 0; j < typ.NumOut(); j++ {
				push(typ.Out(j))
			}
		case reflect.Struct:
			for j := 0; j < typ.NumField(); j++ {
				field := typ.Field(j)
				if !field.IsExported() && !field.Anonymous {
					continue
				}
				push(field.Type)
			}
		}

		// CRITICAL: test BOTH T and *T for every named type. The `type..eq`
		// metadata / method tables of the pointer method set are link-dead
		// independently of the value method set.
		if typ.Kind() != reflect.Pointer && (typ.Name() != "" || typ.Kind() == reflect.Struct) {
			push(reflect.PointerTo(typ))
		}
	}

	sort.SliceStable(queue, func(i, j int) bool {
		if a, b := queue[i].String(), queue[j].String(); a != b {
			return a < b
		}
		return queue[i].Kind() < queue[j].Kind()
	})
	return queue
}

func safeNumMethod(typ reflect.Type) (n int, panicErr any) {
	defer func() {
		if r := recover(); r != nil {
			n = 0
			panicErr = r
		}
	}()
	return typ.NumMethod(), nil
}

func safeMethod(typ reflect.Type, index int) (method reflect.Method, panicErr any) {
	defer func() {
		if r := recover(); r != nil {
			method = reflect.Method{}
			panicErr = r
		}
	}()
	return typ.Method(index), nil
}

// reflectPruneProbe walks the closure and returns deterministic golden entries
// plus every panicking entry.
func reflectPruneProbe(types []reflect.Type) ([]reflectPruneGoldenEntry, []reflectPrunePanic) {
	entries := make([]reflectPruneGoldenEntry, 0, 8192)
	panics := make([]reflectPrunePanic, 0)

	for _, typ := range types {
		typeName := reflectPruneTypeName(typ)
		pkgPath := reflectTypePackagePath(typ)

		numMethod, numMethodPanic := safeNumMethod(typ)
		if numMethodPanic != nil {
			entries = append(entries, reflectPruneGoldenEntry{
				Type:  typeName,
				Index: -1,
				Panic: fmt.Sprintf("NumMethod() panicked: %v", numMethodPanic),
			})
			panics = append(panics, reflectPrunePanic{
				TypeName:  typeName,
				Package:   pkgPath,
				Index:     -1,
				NumMethod: 0,
				Err:       fmt.Sprintf("NumMethod() panicked: %v", numMethodPanic),
			})
			continue
		}

		for i := 0; i < numMethod; i++ {
			entry := reflectPruneGoldenEntry{
				Type:      typeName,
				NumMethod: numMethod,
				Index:     i,
			}
			method, panicErr := safeMethod(typ, i)
			if panicErr != nil {
				entry.Panic = fmt.Sprintf("Method(%d) panicked: %v", i, panicErr)
				panics = append(panics, reflectPrunePanic{
					TypeName:  typeName,
					Package:   pkgPath,
					Index:     i,
					NumMethod: numMethod,
					Err:       entry.Panic,
				})
			} else {
				entry.MethodName = method.Name
				entry.MethodType = method.Type.String()
			}
			entries = append(entries, entry)
		}
	}

	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Type != entries[j].Type {
			return entries[i].Type < entries[j].Type
		}
		return entries[i].Index < entries[j].Index
	})
	return entries, panics
}

func writeReflectGoldenNDJSON(path string, entries []reflectPruneGoldenEntry) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, entry := range entries {
		if err := enc.Encode(entry); err != nil {
			return err
		}
	}
	return w.Flush()
}

func readReflectGoldenNDJSON(t *testing.T, path string) map[string]reflectPruneGoldenEntry {
	t.Helper()

	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open golden NDJSON %s: %v", path, err)
	}
	defer f.Close()

	golden := make(map[string]reflectPruneGoldenEntry)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 1024*1024), 8*1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		var entry reflectPruneGoldenEntry
		if err := json.Unmarshal([]byte(raw), &entry); err != nil {
			t.Fatalf("golden NDJSON %s line %d is not valid JSON: %v", path, line, err)
		}
		golden[fmt.Sprintf("%s#%d", entry.Type, entry.Index)] = entry
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read golden NDJSON %s: %v", path, err)
	}
	if len(golden) == 0 {
		t.Fatalf("golden NDJSON %s is empty; the stock golden dump did not run", path)
	}
	return golden
}

// reflectPackageOfTypeName extracts the package path of a type name such as
// "*common/yak/ssa.Program" or "func(*common/yak/ssa.Program) error". It is a
// fallback for anonymous/composite types without a PkgPath.
func reflectPackageOfTypeName(name string) string {
	dot := strings.IndexByte(name, '.')
	if dot <= 0 {
		return "<unknown>"
	}
	start := dot
	for start > 0 {
		c := name[start-1]
		if c == '/' || c == '.' || c == '_' || c == '-' ||
			(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			start--
			continue
		}
		break
	}
	pkg := name[start:dot]
	pkg = strings.TrimPrefix(pkg, ".")
	if pkg == "" {
		return "<unknown>"
	}
	return pkg
}

// reflectPruneTypeName renders a unique, stable type name. reflect.Type.String()
// only prints the short package name, which collides between packages that
// share a name (e.g. two different `config` packages); the full import path is
// used for named types so golden entries never mask each other.
func reflectPruneTypeName(typ reflect.Type) string {
	prefix := ""
	for typ != nil && typ.Kind() == reflect.Pointer {
		prefix += "*"
		typ = typ.Elem()
	}
	if typ == nil {
		return prefix + "<nil>"
	}
	if typ.Name() != "" && typ.PkgPath() != "" {
		return prefix + typ.PkgPath() + "." + typ.Name()
	}
	return prefix + typ.String()
}

// reflectTypePackagePath resolves the full import path of a reflect type, peeling
// pointers/slices/arrays/chans first. Empty for anonymous types.
func reflectTypePackagePath(typ reflect.Type) string {
	for typ != nil {
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Chan:
			typ = typ.Elem()
			continue
		}
		break
	}
	if typ == nil {
		return "<unknown>"
	}
	if pkg := typ.PkgPath(); pkg != "" {
		return pkg
	}
	return reflectPackageOfTypeName(typ.String())
}

func groupReflectPanicsByPackage(panics []reflectPrunePanic) ([]string, map[string][]reflectPrunePanic) {
	groups := make(map[string][]reflectPrunePanic)
	for _, p := range panics {
		groups[p.Package] = append(groups[p.Package], p)
	}
	pkgs := make([]string, 0, len(groups))
	for pkg := range groups {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)
	return pkgs, groups
}

func reportReflectPanics(t *testing.T, totalTypes, totalMethods int, panics []reflectPrunePanic) {
	t.Helper()

	pkgs, groups := groupReflectPanicsByPackage(panics)

	t.Errorf("reflection closure probe found %d panicking reflect entries across %d package group(s)", len(panics), len(pkgs))
	t.Errorf("reachable types=%d, methods checked=%d", totalTypes, totalMethods)

	for _, pkg := range pkgs {
		entries := groups[pkg]
		t.Errorf("package %s: %d panicking reflect entries", pkg, len(entries))
	}

	shown := 0
	for _, pkg := range pkgs {
		for _, entry := range groups[pkg] {
			if shown >= reflectPruneTopPanicGroups {
				break
			}
			t.Errorf("  %s", entry.String())
			shown++
		}
		if shown >= reflectPruneTopPanicGroups {
			break
		}
	}

	for _, pkg := range []string{
		"github.com/yaklang/yaklang/common/yak/ssa",
		"github.com/yaklang/yaklang/common/yak/ssaapi",
		"github.com/yaklang/yaklang/common/yak/yaklib",
		"github.com/yaklang/goja",
	} {
		if entries, ok := groups[pkg]; ok {
			t.Errorf("REGRESSION: reflection-pruned package %q broke %d reachable reflect entries (e.g. %s)", pkg, len(entries), entries[0].TypeName)
		}
	}
}

// TestReflectPruneScriptClosureAnchor walks the real Yak script-engine
// reflection closure and probes NumMethod()/Method(i) for every reachable type.
//
// With YAK_REFLECT_GOLDEN_OUT set it records a deterministic golden NDJSON file;
// with YAK_REFLECT_GOLDEN_COMPARE set it diffs against the stock golden file.
func TestReflectPruneScriptClosureAnchor(t *testing.T) {
	roots := reflectPruneRootTypes(t)
	types := collectReflectClosure(roots)
	if len(types) == 0 {
		t.Fatalf("reflection closure is empty; root collection failed")
	}
	t.Logf("reachable reflection closure: %d types, %d roots", len(types), len(roots))

	// Sanity-check that the closure actually covers the script-engine,
	// yak2ssa and documentation reflection surfaces. Without these, the probe
	// would silently under-report pruned methods.
	mustCover := map[string]bool{
		"github.com/yaklang/yaklang/common/yak/ssa":    false,
		"github.com/yaklang/yaklang/common/yak/ssaapi": false,
		"github.com/yaklang/yaklang/common/yak/yaklib": false,
		"github.com/yaklang/goja":                      false,
	}
	for _, typ := range types {
		if typ.Name() == "" {
			continue
		}
		for pkg := range mustCover {
			if typ.PkgPath() == pkg {
				mustCover[pkg] = true
			}
		}
	}
	for pkg, ok := range mustCover {
		if !ok {
			t.Errorf("reflection closure does not cover %q; root traversal is incomplete", pkg)
		}
	}

	entries, panics := reflectPruneProbe(types)

	totalMethods := 0
	for _, entry := range entries {
		if entry.Index >= 0 {
			totalMethods++
		}
	}
	t.Logf("reflection probe checked %d methods on %d types, %d panicking entries", totalMethods, len(types), len(panics))

	outPath := strings.TrimSpace(os.Getenv(reflectGoldenOutEnv))
	if outPath != "" {
		if err := writeReflectGoldenNDJSON(outPath, entries); err != nil {
			t.Fatalf("write golden NDJSON %s: %v", outPath, err)
		}
		t.Logf("wrote %d golden reflection entries to %s", len(entries), outPath)
	}

	comparePath := strings.TrimSpace(os.Getenv(reflectGoldenCompareEnv))
	if comparePath != "" {
		golden := readReflectGoldenNDJSON(t, comparePath)
		current := make(map[string]reflectPruneGoldenEntry, len(entries))
		for _, entry := range entries {
			current[fmt.Sprintf("%s#%d", entry.Type, entry.Index)] = entry
		}

		var missing, changed []string
		for key, want := range golden {
			got, ok := current[key]
			if !ok {
				missing = append(missing, fmt.Sprintf("%s (%s)", key, want.MethodName))
				continue
			}
			if got.MethodName != want.MethodName || got.MethodType != want.MethodType || got.Panic != want.Panic {
				changed = append(changed, fmt.Sprintf("%s: golden{%s %s panic=%q} != current{%s %s panic=%q}",
					key, want.MethodName, want.MethodType, want.Panic, got.MethodName, got.MethodType, got.Panic))
			}
		}
		sort.Strings(missing)
		sort.Strings(changed)

		if len(missing) > 0 || len(changed) > 0 {
			t.Errorf("reflection golden diff FAILED against %s: %d missing, %d changed entries", comparePath, len(missing), len(changed))
			for i, item := range missing {
				if i >= reflectPruneTopPanicGroups {
					break
				}
				t.Errorf("  missing: %s", item)
			}
			for i, item := range changed {
				if i >= reflectPruneTopPanicGroups {
					break
				}
				t.Errorf("  changed: %s", item)
			}
		} else {
			t.Logf("reflection golden diff OK against %s (%d entries)", comparePath, len(golden))
		}
	}

	if len(panics) > 0 {
		reportReflectPanics(t, len(types), totalMethods, panics)
	}

	if t.Failed() {
		return
	}
}

// TestReflectPruneNativeMethodFieldAccessAnchor runs the minimal yak2ssa script
// that the release smoke gate relies on: it touches ssaapi.Program.Program
// (a *ssa.Program field) and then reads program.Funcs through yakvm native
// field access. With `tier2` pruning this panics inside yakvm/native_method.go.
func TestReflectPruneNativeMethodFieldAccessAnchor(t *testing.T) {
	t.Setenv("YAKIT_HOME", t.TempDir())

	engine := yaklang.New()

	script := `prog, err = ssa.Parse(` + "`" + `<?php $a = 1; echo $a;` + "`" + `, ssa.withLanguage("php"))
assert err == nil
ir = prog.Program
fns = ir.Funcs
assert fns != nil
`

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("yak script panicked (reflection-pruned native method/field access): %v\n%s", r, debug.Stack())
		}
	}()

	if err := engine.SafeEval(context.Background(), script); err != nil {
		t.Fatalf("yak ssa.Parse/prog.Program.Funcs script failed (reflection-pruned native method/field access): %v", err)
	}

	if engine.GetVM() == nil {
		t.Fatalf("yak VM is nil after executing the yak2ssa field-access script")
	}
}

// ---------------------------------------------------------------------------
// Allowlist-mode anchor (default-prune-all + fixed keep allowlist).
// ---------------------------------------------------------------------------

// reflectKeepRule is the minimal allowlist model needed by the anchor. It
// mirrors tools/reflect-prune-link/keep_allowlist.txt:
//
//	type:<import/path>.<TypeName>   exact receiver type
//	pkg:<import/path>               exact package
//	pkg:<import/path>/...           package subtree
type reflectKeepRule struct {
	kind string // "type", "pkg", "tree"
	pkg  string
	typ  string
}

func parseReflectKeepRules(t *testing.T, path string) []reflectKeepRule {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read keep allowlist %s: %v", path, err)
	}
	var rules []reflectKeepRule
	for _, line := range strings.Split(string(data), "\n") {
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = line[:idx]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "type:"):
			body := strings.TrimPrefix(line, "type:")
			if idx := strings.LastIndexByte(body, '.'); idx > 0 {
				rules = append(rules, reflectKeepRule{kind: "type", pkg: body[:idx], typ: body[idx+1:]})
				continue
			}
			t.Fatalf("invalid type keep rule %q", line)
		case strings.HasPrefix(line, "pkg:"):
			body := strings.TrimPrefix(line, "pkg:")
			if strings.HasSuffix(body, "/...") {
				rules = append(rules, reflectKeepRule{kind: "tree", pkg: strings.TrimSuffix(body, "/...")})
				continue
			}
			rules = append(rules, reflectKeepRule{kind: "pkg", pkg: body})
		default:
			t.Fatalf("unsupported keep rule %q", line)
		}
	}
	return rules
}

func (r reflectKeepRule) matches(pkg, name string) bool {
	switch r.kind {
	case "type":
		return pkg == r.pkg && name == r.typ
	case "tree":
		return pkg == r.pkg || strings.HasPrefix(pkg, r.pkg+"/")
	default:
		return pkg == r.pkg
	}
}

func allowlistMatches(rules []reflectKeepRule, pkg, name string) bool {
	for _, rule := range rules {
		if rule.matches(pkg, name) {
			return true
		}
	}
	return false
}

// reflectAllowlistTypeIdentity peels pointers and returns the named type's
// package + name. Composite/anonymous types return an empty name and are not
// subject to type-level parity assertions.
func reflectAllowlistTypeIdentity(typ reflect.Type) (pkg, name string) {
	for typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ == nil || typ.Name() == "" {
		return "", ""
	}
	return typ.PkgPath(), typ.Name()
}

// TestReflectPruneAllowlistModeAnchor is the allowlist-mode counterpart of
// TestReflectPruneScriptClosureAnchor. It only runs when the test binary was
// linked with `reflect-prune-link --profile allowlist` (signalled by
// YAK_REFLECT_KEEP_FILE pointing at the keep allowlist, and/or
// YAK_REFLECT_ALLOWLIST_CHECK=1).
//
// Under allowlist mode it asserts:
//
//  1. common/utils.SafeReflectMethod never propagates a panic over the whole
//     script-engine closure, and the documentation helper completes with 0
//     panics;
//  2. every allowlisted type keeps 100% of its methods (0 pruned) and, when a
//     stock golden is supplied, has 100% golden parity;
//  3. non-allowlisted types degrade gracefully: *ssa.Program has pruned methods
//     yet `prog.Program.Funcs` still works with 0 panics.
func TestReflectPruneAllowlistModeAnchor(t *testing.T) {
	keepFile := strings.TrimSpace(os.Getenv("YAK_REFLECT_KEEP_FILE"))
	if keepFile == "" && os.Getenv("YAK_REFLECT_ALLOWLIST_CHECK") != "1" {
		t.Skip("allowlist anchor requires YAK_REFLECT_KEEP_FILE or YAK_REFLECT_ALLOWLIST_CHECK=1")
	}
	var rules []reflectKeepRule
	if keepFile != "" {
		rules = parseReflectKeepRules(t, keepFile)
	}
	if len(rules) == 0 {
		t.Fatalf("allowlist anchor has no keep rules (YAK_REFLECT_KEEP_FILE=%q)", keepFile)
	}

	// The graceful-degradation proof deliberately keeps common/yak/ssa OUT of
	// the allowlist; a future broadening would silently disable it.
	if allowlistMatches(rules, "github.com/yaklang/yaklang/common/yak/ssa", "Program") {
		t.Fatalf("keep allowlist must NOT protect common/yak/ssa.Program: the field-access anchor proves graceful degradation on non-allowlisted types")
	}

	roots := reflectPruneRootTypes(t)
	types := collectReflectClosure(roots)
	if len(types) == 0 {
		t.Fatal("reflection closure is empty")
	}

	// 1. SafeReflectMethod must never leak a panic, and allowlisted types must
	//    keep every method (0 pruned) while non-allowlisted types are actually
	//    pruned (otherwise this anchor would pass on a stock binary).
	var (
		allowlistedTypes   int
		allowlistedMethods int
		prunedMethods      int
		prunedTypes        int
	)
	panicked := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
				t.Fatalf("SafeReflectMethod leaked a panic over the reflection closure: %v", r)
			}
		}()
		for _, typ := range types {
			pkg, name := reflectAllowlistTypeIdentity(typ)
			allowlisted := name != "" && allowlistMatches(rules, pkg, name)
			if allowlisted {
				allowlistedTypes++
			}
			n, ok := utils.SafeReflectNumMethod(typ)
			if !ok {
				continue
			}
			typePruned := 0
			for i := 0; i < n; i++ {
				method, available := utils.SafeReflectMethod(typ, i)
				if !available {
					typePruned++
					if allowlisted {
						t.Errorf("allowlisted type %s.%s lost method #%d (NumMethod=%d): allowlisted types must keep 100%% of their methods", pkg, name, i, n)
					}
					continue
				}
				if allowlisted {
					allowlistedMethods++
					if method.Type == nil || method.Name == "" {
						t.Errorf("allowlisted type %s.%s method #%d has invalid metadata", pkg, name, i)
					}
				}
			}
			if typePruned > 0 {
				prunedTypes++
				prunedMethods += typePruned
			}
		}
	}()
	if panicked {
		return
	}
	t.Logf("allowlist probe: types=%d allowlisted_types=%d allowlisted_methods=%d pruned_types=%d pruned_methods=%d",
		len(types), allowlistedTypes, allowlistedMethods, prunedTypes, prunedMethods)
	if allowlistedTypes == 0 {
		t.Errorf("no allowlisted types were found in the reflection closure; the keep allowlist does not match the linked binary")
	}
	if prunedMethods == 0 {
		t.Errorf("no methods were pruned in the reflection closure; this anchor requires an allowlist-mode build (default-prune-all)")
	}

	// 2. Golden parity for allowlisted types only.
	if comparePath := strings.TrimSpace(os.Getenv(reflectGoldenCompareEnv)); comparePath != "" {
		golden := readReflectGoldenNDJSON(t, comparePath)
		current := make(map[string]reflectPruneGoldenEntry)
		for _, typ := range types {
			pkg, name := reflectAllowlistTypeIdentity(typ)
			if name == "" || !allowlistMatches(rules, pkg, name) {
				continue
			}
			typeName := reflectPruneTypeName(typ)
			n, ok := utils.SafeReflectNumMethod(typ)
			if !ok {
				continue
			}
			for i := 0; i < n; i++ {
				method, available := utils.SafeReflectMethod(typ, i)
				entry := reflectPruneGoldenEntry{Type: typeName, NumMethod: n, Index: i}
				if !available {
					entry.Panic = "method metadata pruned"
				} else {
					entry.MethodName = method.Name
					entry.MethodType = method.Type.String()
				}
				current[fmt.Sprintf("%s#%d", typeName, i)] = entry
			}
		}
		var missing, changed int
		var examples []string
		for key, want := range golden {
			pkg := reflectPackageOfTypeName(want.Type)
			name := want.Type
			if idx := strings.LastIndexByte(name, '.'); idx >= 0 {
				name = name[idx+1:]
			}
			if !allowlistMatches(rules, pkg, name) {
				continue
			}
			got, ok := current[key]
			if !ok {
				missing++
				if len(examples) < reflectPruneTopPanicGroups {
					examples = append(examples, "missing "+key)
				}
				continue
			}
			if got.MethodName != want.MethodName || got.MethodType != want.MethodType || got.Panic != want.Panic {
				changed++
				if len(examples) < reflectPruneTopPanicGroups {
					examples = append(examples, fmt.Sprintf("changed %s: golden(%s %s) current(%s %s panic=%q)", key, want.MethodName, want.MethodType, got.MethodName, got.MethodType, got.Panic))
				}
			}
		}
		if missing != 0 || changed != 0 {
			t.Errorf("allowlisted golden parity FAILED: %d missing, %d changed entries", missing, changed)
			for _, example := range examples {
				t.Errorf("  %s", example)
			}
		} else {
			t.Logf("allowlisted golden parity OK against %s", comparePath)
		}
	}

	// 3. Documentation helper must complete with 0 panics.
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("documentation helper panicked on pruned method metadata under allowlist mode: %v\n%s", r, debug.Stack())
			}
		}()
		engine := yaklang.New()
		if docs := EngineToDocumentHelperWithVerboseInfo(engine); docs == nil {
			t.Errorf("documentation helper returned nil")
		}
	}()

	// 4. Non-allowlisted *ssa.Program must actually be pruned, yet struct field
	//    access through yakvm must keep working with 0 panics.
	ssaProgramPtr := reflect.TypeOf((*ssa.Program)(nil))
	if pruned, total := reflectPrunedCount(ssaProgramPtr); total == 0 || pruned == 0 {
		t.Errorf("*ssa.Program must have pruned methods under allowlist mode (total=%d pruned=%d); the anchor would otherwise be vacuous", total, pruned)
	} else {
		t.Logf("*ssa.Program: %d/%d methods pruned (non-allowlisted type)", pruned, total)
	}

	// 5. Linker-poisoned methods: the linker rewrites pruned method bodies to
	//    runtime.unreachableMethod while keeping the metadata. SafeReflectMethod
	//    must reject them; returning one and calling it aborts the process with
	//    the unrecoverable "unreachable method called" error.
	poisoned := 0
	for _, typ := range []reflect.Type{
		reflect.TypeOf((*ssa.Program)(nil)),
		reflect.TypeOf((*ssaapi.Program)(nil)),
	} {
		n, ok := utils.SafeReflectNumMethod(typ)
		if !ok {
			continue
		}
		for i := 0; i < n; i++ {
			m, panicErr := safeMethod(typ, i)
			if panicErr != nil || !m.Func.IsValid() {
				continue
			}
			fn := runtime.FuncForPC(m.Func.Pointer())
			if fn == nil || fn.Name() != "runtime.unreachableMethod" {
				continue
			}
			poisoned++
			if got, available := utils.SafeReflectMethod(typ, i); available {
				t.Errorf("SafeReflectMethod returned linker-poisoned method %s (%s); calling it would abort the process", reflectPruneTypeName(typ), got.Name)
			}
		}
	}
	t.Logf("detected %d linker-poisoned (runtime.unreachableMethod) methods; all rejected by SafeReflectMethod", poisoned)

	t.Setenv("YAKIT_HOME", t.TempDir())
	engine := yaklang.New()
	script := "prog, err = ssa.Parse(`<?php $a = 1; echo $a;`, ssa.withLanguage(\"php\"))\n" +
		"assert err == nil\n" +
		"ir = prog.Program\n" +
		"fns = ir.Funcs\n" +
		"assert fns != nil\n"
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("yak script panicked on pruned *ssa.Program field access: %v\n%s", r, debug.Stack())
			}
		}()
		if err := engine.SafeEval(context.Background(), script); err != nil {
			t.Fatalf("ssa.Parse/prog.Program.Funcs failed under allowlist mode: %v", err)
		}
	}()
}

// reflectPrunedCount reports how many methods of typ are unavailable
// (pruned) versus NumMethod.
func reflectPrunedCount(typ reflect.Type) (pruned, total int) {
	n, ok := utils.SafeReflectNumMethod(typ)
	if !ok {
		return 0, 0
	}
	for i := 0; i < n; i++ {
		if _, available := utils.SafeReflectMethod(typ, i); !available {
			pruned++
		}
	}
	return pruned, n
}
