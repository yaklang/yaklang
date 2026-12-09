package yak

// Reflection-pruning anchor tests.
//
// These tests are the deterministic, CI-enforced safety net for the
// `tools/reflect-prune-link` release linker (PR #5488). They are designed to:
//
//   - PASS on a stock `go test` build (proving zero false positives), and
//   - FAIL LOUDLY when the test binary is linked with an over-aggressive
//     reflection-pruning profile (i.e. `--profile on`), because the Yak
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

// onProfilePrunePatterns mirrors the exclude entries of
// tools/reflect-prune-link/profiles.go "on" profile. The anchor applies the
// exact same substring semantics as the patched linker:
//
//   - a pattern matches a receiver type when it is a substring of the
//     package-qualified type name (generic type arguments already stripped);
//   - "!"-prefixed entries are keep guards and never prune anything.
//
// Keep this list in sync with profiles.go.
var onProfilePrunePatterns = []string{
	// generated ANTLR / AST parsers.
	"/parser.",
	"common/syntaxflow/sf.",
	"common/yak/typescript/frontend/ast.",
	// generated suricata rule grammar.
	"common/suricata/parser.",
	// gRPC / protobuf transport & internals.
	"common/yakgrpc/ypb",
	"common/yakgrpc.",
	"google.golang.org/grpc",
	"google.golang.org/protobuf/internal",
	// Browser CDP generated bindings.
	"github.com/go-rod/rod",
	// Vendored gVisor network stack.
	"common/lowtun/netstack/gvisor",
	// Heavy internal non-script packages.
	"common/yak/ssa.",
	"common/sarif.",
	"common/cybertunnel.",
	"github.com/yaklang/antlr/v4.",
}

// onProfilePrunableTypeName reports whether a package-qualified type name is
// intentionally reflect-pruned by the `on` profile.
func onProfilePrunableTypeName(name string) bool {
	name = strings.TrimLeft(strings.TrimSpace(name), "*")
	if name == "" {
		return false
	}
	for _, pattern := range onProfilePrunePatterns {
		if strings.Contains(name, pattern) {
			return true
		}
	}
	return false
}

// onProfilePrunableType reports whether typ is intentionally reflect-pruned.
func onProfilePrunableType(typ reflect.Type) bool {
	return onProfilePrunableTypeName(reflectPruneTypeName(typ))
}

// reflectSafeProbe walks the closure with the panic-free helpers the production
// runtime uses (common/utils.SafeReflect*) and reports every pruned method.
//
// It is also the "no accidental pruning" assertion: a type that matches no Tier
// C prune pattern must keep 100% of its methods, so a future profile broadening
// can never silently drop a script-visible method.
func reflectSafeProbe(t *testing.T, types []reflect.Type) (prunedTypes, prunedMethods int) {
	t.Helper()

	leaked := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				leaked = true
				t.Fatalf("SafeReflectMethod leaked a panic over the reflection closure: %v", r)
			}
		}()
		for _, typ := range types {
			n, ok := utils.SafeReflectNumMethod(typ)
			if !ok {
				continue
			}
			prunable := onProfilePrunableType(typ)
			typePruned := 0
			for i := 0; i < n; i++ {
				method, available := utils.SafeReflectMethod(typ, i)
				if !available {
					typePruned++
					if !prunable {
						t.Errorf("%s lost method #%d (NumMethod=%d) but matches no `on` profile prune pattern: profile broadening would break script reflection", reflectPruneTypeName(typ), i, n)
					}
					continue
				}
				if method.Name == "" || method.Type == nil {
					t.Errorf("%s method #%d has invalid metadata", reflectPruneTypeName(typ), i)
				}
			}
			if typePruned > 0 {
				prunedTypes++
				prunedMethods += typePruned
			}
		}
	}()
	if leaked {
		return 0, 0
	}
	return prunedTypes, prunedMethods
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

	prunedTypes, prunedMethods := reflectSafeProbe(t, types)
	t.Logf("panic-free SafeReflect* probe: %d types, %d types with pruned methods, %d pruned methods total (`on` profile)",
		len(types), prunedTypes, prunedMethods)

	entries, rawPanics := reflectPruneProbe(types)

	totalMethods := 0
	for _, entry := range entries {
		if entry.Index >= 0 {
			totalMethods++
		}
	}

	// The `on` profile intentionally prunes reflect-only methods of a small,
	// reviewed set of packages. Raw reflect.Type.Method(i) therefore panics for
	// those types on a pruned build; the production runtime never calls it
	// directly (it uses common/utils.SafeReflect*). Every OTHER type must stay
	// 100% intact.
	panics := make([]reflectPrunePanic, 0, len(rawPanics))
	expectedPanics := 0
	for _, p := range rawPanics {
		if onProfilePrunableTypeName(p.TypeName) {
			expectedPanics++
			continue
		}
		panics = append(panics, p)
	}
	t.Logf("reflection probe checked %d methods on %d types, %d panicking entries (%d expected under `on` profile)",
		totalMethods, len(types), len(rawPanics), expectedPanics)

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
		skipped := 0
		for key, want := range golden {
			// The `on` profile deliberately removes methods from prunable
			// packages, so the stock golden cannot be compared for those types.
			if onProfilePrunableTypeName(want.Type) {
				skipped++
				continue
			}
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
			t.Logf("reflection golden diff OK against %s (%d entries, %d `on` profile entries skipped)", comparePath, len(golden), skipped)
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
// field access. With `--profile on` this panics inside yakvm/native_method.go.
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
