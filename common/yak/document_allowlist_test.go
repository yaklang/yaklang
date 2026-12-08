package yak

// Same-source keep allowlist filtering for the documentation helper.
//
// `doc.gob.zst` powers Yakit IDE autocomplete, `yakdoc` help and AI
// `loop_yaklangcode` library selection. Release binaries linked with
// `reflect-prune-link --profile allowlist` prune every reflect-only exported
// method outside tools/reflect-prune-link/keep_allowlist.txt, so the
// documentation MUST be filtered with the exact same allowlist. Otherwise it
// advertises methods that fail at runtime with `no such field or method`.
//
// These tests pin the three safety properties of that integration:
//
//  1. allowlisted types (ssaapi.Program, mutate.FuzzHTTPRequest,
//     browser.BrowserInstance, time.Time, ...) keep 100% of their method docs;
//  2. non-allowlisted internal types (*ssa.Program, go-rod internals, ...)
//     document 0 methods (and their signatures are not traversed);
//  3. package-level library functions (ssa.Parse, str.ToUpper, http.Get, ...)
//     are never pruned and stay 100% documented;
//  4. interface methods are always documented (the linker never prunes them).

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/browser"
	"github.com/yaklang/yaklang/common/mutate"
	"github.com/yaklang/yaklang/common/yak/antlr4yak/yakvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/yakdoc"
	"github.com/yaklang/yaklang/common/yak/yaklang"
	"github.com/yaklang/yaklang/tools/reflect-prune-link/linkfilter"
)

// Documented library keys, in yakdoc.GetTypeNameWithPkgPath format
// (<import/path>.<TypeName>).
const (
	ssaapiProgramLib       = "github.com/yaklang/yaklang/common/yak/ssaapi.Program"
	ssaProgramLib          = "github.com/yaklang/yaklang/common/yak/ssa.Program"
	ssaFunctionLib         = "github.com/yaklang/yaklang/common/yak/ssa.Function"
	fuzzHTTPRequestLib     = "github.com/yaklang/yaklang/common/mutate.FuzzHTTPRequest"
	fuzzHTTPRequestIfLib   = "github.com/yaklang/yaklang/common/mutate.FuzzHTTPRequestIf"
	browserInstanceLib     = "github.com/yaklang/yaklang/common/browser.BrowserInstance"
	yakvmVirtualMachineLib = "github.com/yaklang/yaklang/common/yak/antlr4yak/yakvm.VirtualMachine"
	rodPageLib             = "github.com/go-rod/rod.Page"
	timeLib                = "time.Time"
)

func keepAllowlistPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join(yakdoc.GetProjectPath(), "tools", "reflect-prune-link", "keep_allowlist.txt")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("reflect-prune keep allowlist unavailable: %v", err)
	}
	return path
}

func mustReflectAllowlist(t *testing.T) *linkfilter.ReflectAllowlist {
	t.Helper()
	allowlist, err := linkfilter.LoadReflectAllowlist(keepAllowlistPath(t))
	if err != nil {
		t.Fatalf("load keep allowlist: %v", err)
	}
	if allowlist.Len() == 0 {
		t.Fatal("keep allowlist is empty")
	}
	return allowlist
}

// TestReflectAllowlistMatchesShippedKeepList pins the reflect.Type view of the
// allowlist to the shipped keep_allowlist.txt: script-facing types are kept,
// internal implementation types are pruned.
func TestReflectAllowlistMatchesShippedKeepList(t *testing.T) {
	allowlist := mustReflectAllowlist(t)

	kept := []reflect.Type{
		reflect.TypeOf(&ssaapi.Program{}),
		reflect.TypeOf(ssaapi.Program{}),
		reflect.TypeOf(&ssaapi.Value{}),
		reflect.TypeOf(&mutate.FuzzHTTPRequest{}),
		reflect.TypeOf(&browser.BrowserInstance{}),
		reflect.TypeOf(time.Time{}),
		reflect.TypeOf(&time.Time{}),
		// Interfaces are never pruned by Go's linker.
		reflect.TypeOf((*mutate.FuzzHTTPRequestIf)(nil)).Elem(),
		reflect.TypeOf((*error)(nil)).Elem(),
	}
	for _, typ := range kept {
		if !allowlist.AllowsReflectType(typ) {
			t.Errorf("%s must be documented: it is kept by keep_allowlist.txt", typ)
		}
		if typ.Kind() == reflect.Interface {
			// Interfaces are kept without a rule: the linker never prunes them.
			continue
		}
		if _, ok := allowlist.MatchedRule(typ); !ok {
			t.Errorf("%s must match a keep rule", typ)
		}
	}

	pruned := []reflect.Type{
		reflect.TypeOf(&ssa.Program{}),
		reflect.TypeOf(ssa.Program{}),
		reflect.TypeOf(&ssa.Function{}),
		reflect.TypeOf(&yakvm.VirtualMachine{}),
	}
	for _, typ := range pruned {
		if allowlist.AllowsReflectType(typ) {
			t.Errorf("%s must be filtered: it is not kept by keep_allowlist.txt", typ)
		}
		if rule, ok := allowlist.MatchedRule(typ); ok {
			t.Errorf("%s unexpectedly matched keep rule %s", typ, rule)
		}
	}
}

// allowlistedDocumentHelper builds the documentation helper once with the
// shipped keep allowlist. Generating it is expensive (full project AST + type
// closure), so every sub-check shares the same helper.
var allowlistedDocumentHelperState struct {
	sync.Once
	helper *yakdoc.DocumentHelper
}

func allowlistedDocumentHelper(t *testing.T) *yakdoc.DocumentHelper {
	t.Helper()
	allowlistedDocumentHelperState.Do(func() {
		allowlistedDocumentHelperState.helper = EngineToDocumentHelperWithAllowlist(
			yaklang.New(), mustReflectAllowlist(t).Rules(),
		)
	})
	if allowlistedDocumentHelperState.helper == nil {
		t.Fatal("allowlist-filtered document helper is nil")
	}
	return allowlistedDocumentHelperState.helper
}

func structMethodCount(helper *yakdoc.DocumentHelper, libName string) int {
	lib, ok := helper.StructMethods[libName]
	if !ok {
		return 0
	}
	return len(lib.Functions)
}

func libFunctionCount(helper *yakdoc.DocumentHelper, libName string) int {
	lib, ok := helper.Libs[libName]
	if !ok {
		return 0
	}
	return len(lib.Functions)
}

// TestDocumentHelperWithReflectAllowlistKeepsAllowlistedMethods verifies that
// every allowlisted type keeps 100% of its method documentation (declaration,
// documentation and VSCode completion snippet).
func TestDocumentHelperWithReflectAllowlistKeepsAllowlistedMethods(t *testing.T) {
	helper := allowlistedDocumentHelper(t)

	expectMethods := map[string][]string{
		ssaapiProgramLib:   {"SyntaxFlow", "GetValueById", "Ref", "GetLanguage"},
		fuzzHTTPRequestLib: {"FuzzCookie", "Exec", "FirstFuzzHTTPRequest"},
		browserInstanceLib: {"Navigate", "CurrentPage", "ListTabs"},
		timeLib:            {"Add", "Before", "Format", "Unix"},
	}
	for libName, methods := range expectMethods {
		lib, ok := helper.StructMethods[libName]
		if !ok {
			t.Fatalf("%s: allowlisted type must be documented", libName)
		}
		if len(lib.Functions) == 0 {
			t.Fatalf("%s: allowlisted type must keep its methods", libName)
		}
		for _, methodName := range methods {
			decl, ok := lib.Functions[methodName]
			if !ok {
				t.Errorf("%s.%s: allowlisted method must stay documented (VSCode completion)", libName, methodName)
				continue
			}
			if decl.Decl == "" || decl.VSCodeSnippets == "" {
				t.Errorf("%s.%s: completion snippet must stay populated (decl=%q snippet=%q)",
					libName, methodName, decl.Decl, decl.VSCodeSnippets)
			}
		}
	}

	// Interface methods are never pruned by Go's linker: documenting them is
	// always safe, even when the package is not allowlisted.
	if got := structMethodCount(helper, fuzzHTTPRequestIfLib); got == 0 {
		t.Error("interface methods must always be documented (never pruned by the linker)")
	}
}

// TestDocumentHelperWithReflectAllowlistSkipsPrunedMethods verifies that
// non-allowlisted concrete types document 0 methods, so IDE autocomplete and AI
// library selection never suggest a call that panics with
// `no such field or method` on an allowlist-pruned binary.
func TestDocumentHelperWithReflectAllowlistSkipsPrunedMethods(t *testing.T) {
	helper := allowlistedDocumentHelper(t)

	for _, libName := range []string{
		ssaProgramLib,
		ssaFunctionLib,
		yakvmVirtualMachineLib,
		rodPageLib,
	} {
		if got := structMethodCount(helper, libName); got != 0 {
			t.Errorf("%s: pruned type must document 0 methods, got %d", libName, got)
		}
	}

	// No completion anywhere may suggest the ssa.Program reflect-only methods.
	prunedMethodNames := map[string]struct{}{
		"GetFunction":  {},
		"AddError":     {},
		"GetEditor":    {},
		"NewLibrary":   {},
		"GetBluePrint": {},
	}
	for libName, lib := range helper.StructMethods {
		if !ssaPackageLib(libName) {
			continue
		}
		for methodName := range lib.Functions {
			if _, ok := prunedMethodNames[methodName]; ok {
				t.Errorf("%s.%s: pruned method must not be documented", libName, methodName)
			}
		}
	}
}

func ssaPackageLib(libName string) bool {
	const pkg = "github.com/yaklang/yaklang/common/yak/ssa."
	return len(libName) > len(pkg) && libName[:len(pkg)] == pkg
}

// TestDocumentHelperWithReflectAllowlistKeepsLibraryFunctions verifies that
// package-level library functions are never filtered: they are direct func
// values, never reachable only through reflection, so the linker never prunes
// them.
func TestDocumentHelperWithReflectAllowlistKeepsLibraryFunctions(t *testing.T) {
	helper := allowlistedDocumentHelper(t)

	for _, pair := range [][2]string{
		{"ssa", "Parse"},
		{"str", "ToUpper"},
		{"http", "Get"},
		{"fuzz", "HTTPRequest"},
	} {
		libName, funcName := pair[0], pair[1]
		lib, ok := helper.Libs[libName]
		if !ok {
			t.Errorf("library %q must stay documented", libName)
			continue
		}
		decl, ok := lib.Functions[funcName]
		if !ok {
			t.Errorf("%s.%s: library function must stay documented", libName, funcName)
			continue
		}
		if decl.Decl == "" || decl.VSCodeSnippets == "" {
			t.Errorf("%s.%s: completion snippet must stay populated", libName, funcName)
		}
	}
	if len(helper.Libs) == 0 {
		t.Fatal("no libraries documented")
	}
	if libFunctionCount(helper, "ssa") == 0 {
		t.Error("ssa library functions must stay documented")
	}
}

// probePrunedProgram is the reflection root for the env-var plumbing test.
func probePrunedProgram() *ssa.Program { return nil }

// TestDocumentHelperRespectsReflectAllowlistEnvVar verifies the
// YAK_DOC_REFLECT_ALLOWLIST env fallback used by generate_doc.sh and release
// workflows, and that an unset variable keeps the stock (unfiltered) behaviour.
func TestDocumentHelperRespectsReflectAllowlistEnvVar(t *testing.T) {
	funcMap := map[string]any{"probePrunedProgram": probePrunedProgram}

	t.Run("unset keeps stock behaviour", func(t *testing.T) {
		t.Setenv(ReflectAllowlistEnvVar, "")
		if allowlist := DefaultReflectAllowlist(); allowlist != nil {
			t.Fatalf("unset %s must disable filtering, got %d rules", ReflectAllowlistEnvVar, allowlist.Len())
		}
		helper := DocumentHelperWithVerboseInfo(funcMap)
		if got := structMethodCount(helper, ssaProgramLib); got == 0 {
			t.Fatal("unfiltered documentation must document *ssa.Program methods")
		}
	})

	t.Run("set filters pruned types", func(t *testing.T) {
		t.Setenv(ReflectAllowlistEnvVar, keepAllowlistPath(t))
		allowlist := DefaultReflectAllowlist()
		if allowlist == nil || allowlist.Len() == 0 {
			t.Fatalf("%s must load the keep allowlist", ReflectAllowlistEnvVar)
		}
		helper := DocumentHelperWithVerboseInfo(funcMap)
		if got := structMethodCount(helper, ssaProgramLib); got != 0 {
			t.Fatalf("*ssa.Program must document 0 methods with %s active, got %d", ReflectAllowlistEnvVar, got)
		}
	})

	t.Run("invalid path degrades to unfiltered", func(t *testing.T) {
		t.Setenv(ReflectAllowlistEnvVar, filepath.Join(t.TempDir(), "missing-keep-allowlist.txt"))
		if allowlist := DefaultReflectAllowlist(); allowlist != nil {
			t.Fatalf("unreadable allowlist must degrade to unfiltered documentation, got %d rules", allowlist.Len())
		}
	})
}
