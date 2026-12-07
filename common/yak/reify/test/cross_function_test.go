package test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// buildCrossFunction compiles one C sample without debug information. The
// whole-program lift only runs when the symbol table is present, so the test
// keeps symbols and strips nothing.
func buildCrossFunction(t *testing.T, name, code string) string {
	t.Helper()
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, name+".c")
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, name)
	build := exec.Command(clang, "-O0", "-fno-omit-frame-pointer",
		"-fno-pie", "-no-pie", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("clang build failed: %v\n%s", err, output)
	}
	return binary
}

// recoverWholeProgram lifts every function of a binary, the way the structs
// command does, and resolves absolute stores through the object symbols.
func recoverWholeProgram(t *testing.T, binary string) []*structrecover.Struct {
	t.Helper()
	result, err := reify.Lift(context.Background(), binary, reify.WithMode(reify.ModeSSAIR))
	if err != nil {
		t.Fatalf("lift: %v", err)
	}
	defer func() { _ = result.Close() }()
	return recoverFromResult(t, result)
}

// recoverFromResult recovers the layouts of an already lifted program.
func recoverFromResult(t *testing.T, result *reify.Result) []*structrecover.Struct {
	t.Helper()
	if result.Program == nil {
		t.Fatal("lift produced no SSA program")
	}
	options := []structrecover.Option{structrecover.WithPointerSize(8)}
	if result.Artifact != nil && result.Artifact.Image != nil {
		image := result.Artifact.Image
		options = append(options, structrecover.WithAddressBase(func(address uint64) (uint64, uint64, bool) {
			entry, ok := image.SymbolAt(address)
			if !ok || entry.Imported || entry.Address == 0 || entry.Kind != symbol.SymbolObject {
				return 0, 0, false
			}
			return entry.Address, entry.Size, true
		}))
	}
	recovered, err := structrecover.RecoverDetailed(result.Program, options...)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	return recovered.Structs
}

// hasFieldShape reports a layout whose fields start at the given offsets with
// the given widths, in order.
func hasFieldShape(candidate *structrecover.Struct, shape [][2]int64) bool {
	if len(candidate.Fields) != len(shape) {
		return false
	}
	for index, want := range shape {
		field := candidate.Fields[index]
		if field.Offset != want[0] || field.Size != want[1] {
			return false
		}
	}
	return true
}

func describeLayouts(layouts []*structrecover.Struct) string {
	result := ""
	for _, candidate := range layouts {
		result += fmt.Sprintf("\n  size=%d", candidate.Size)
		for _, field := range candidate.Fields {
			result += fmt.Sprintf(" [%d:%d]", field.Offset, field.Size)
		}
	}
	return result
}

// TestCrossFunctionGlobalLayout writes one global object from three functions
// and reads a fourth field from a third function. Every access reaches the same
// absolute symbol, so the whole-program pass must merge the four disjoint
// fields into one 20-byte layout.
func TestCrossFunctionGlobalLayout(t *testing.T) {
	binary := buildCrossFunction(t, "global_cross",
		"#include <stdint.h>\n"+
			"static unsigned char g_rec[64];\n"+
			"void init_a(void) { *(uint32_t *)(g_rec + 0) = 1; *(uint32_t *)(g_rec + 4) = 2; }\n"+
			"void use_b(void) { *(uint64_t *)(g_rec + 8) = 3; }\n"+
			"uint32_t read_c(void) { return *(uint32_t *)(g_rec + 16); }\n"+
			"int main(void) { init_a(); use_b(); return (int)read_c(); }\n")
	layouts := recoverWholeProgram(t, binary)
	want := [][2]int64{{0, 4}, {4, 4}, {8, 8}, {16, 4}}
	for _, candidate := range layouts {
		if hasFieldShape(candidate, want) {
			if len(candidate.Members) != 1 {
				t.Fatalf("one global split into %d members: %s", len(candidate.Members), describeLayouts(layouts))
			}
			return
		}
	}
	t.Fatalf("no 0/4/8/16 layout: %s", describeLayouts(layouts))
}

// TestCrossFunctionParameterLayout hands one caller object to three callees
// that touch different fields. The callee parameters are separate SSA values,
// so only the argument location joins them into one layout.
func TestCrossFunctionParameterLayout(t *testing.T) {
	binary := buildCrossFunction(t, "param_cross",
		"#include <stdint.h>\n"+
			"static void set_a(unsigned char *p) { *(uint32_t *)(p + 0) = 1; }\n"+
			"static void set_b(unsigned char *p) { *(uint32_t *)(p + 4) = 2; *(uint64_t *)(p + 8) = 3; }\n"+
			"static uint64_t get_c(unsigned char *p) { return *(uint64_t *)(p + 8); }\n"+
			"int main(void) { unsigned char local[32]; set_a(local); set_b(local); return (int)get_c(local); }\n")
	layouts := recoverWholeProgram(t, binary)
	want := [][2]int64{{0, 4}, {4, 4}, {8, 8}}
	for _, candidate := range layouts {
		if hasFieldShape(candidate, want) {
			return
		}
	}
	t.Fatalf("no 0/4/8 layout: %s", describeLayouts(layouts))
}

// TestCrossFunctionSeparateObjects checks the negative case. Two globals and
// two caller locals share a first field but hold different later fields. A
// shared prefix must not splice them into one layout, so the pass reports two
// layouts, each with two members of the same shape.
func TestCrossFunctionSeparateObjects(t *testing.T) {
	binary := buildCrossFunction(t, "separate_objects",
		"#include <stdint.h>\n"+
			"static unsigned char g_left[32];\n"+
			"static unsigned char g_right[32];\n"+
			"void fill_left(void) { *(uint32_t *)(g_left + 0) = 1; *(uint32_t *)(g_left + 4) = 2; }\n"+
			"void fill_right(void) { *(uint32_t *)(g_right + 0) = 3; *(uint64_t *)(g_right + 8) = 4; }\n"+
			"static void fill_arg_a(unsigned char *p) { *(uint32_t *)(p + 0) = 5; *(uint32_t *)(p + 4) = 6; }\n"+
			"static void fill_arg_b(unsigned char *p) { *(uint32_t *)(p + 0) = 7; *(uint64_t *)(p + 8) = 8; }\n"+
			"int main(void) { unsigned char first[16]; unsigned char second[16]; fill_left(); fill_right(); fill_arg_a(first); fill_arg_b(second); return (int)(*(uint32_t *)g_left + *(uint32_t *)g_right); }\n")
	layouts := recoverWholeProgram(t, binary)
	if len(layouts) != 2 {
		t.Fatalf("got %d layouts, want 2: %s", len(layouts), describeLayouts(layouts))
	}
	left, right := false, false
	for _, candidate := range layouts {
		if hasFieldShape(candidate, [][2]int64{{0, 4}, {4, 4}}) {
			left = true
			continue
		}
		if hasFieldShape(candidate, [][2]int64{{0, 4}, {8, 8}}) {
			right = true
			continue
		}
		t.Fatalf("unexpected spliced layout: %s", describeLayouts(layouts))
	}
	if !left || !right {
		t.Fatalf("missing one separate layout: %s", describeLayouts(layouts))
	}
}

// TestCrossFunctionGlobalParameterLayout passes one global object to two
// setters that touch different fields, and a second global to a third setter.
// The argument location joins the first pair; the distinct symbol base keeps
// the second object separate.
func TestCrossFunctionGlobalParameterLayout(t *testing.T) {
	binary := buildCrossFunction(t, "global_param",
		"#include <stdint.h>\n"+
			"static unsigned char g_one[32];\n"+
			"static unsigned char g_two[32];\n"+
			"void set_a(unsigned char *p) { *(uint32_t *)(p + 0) = 1; }\n"+
			"void set_b(unsigned char *p) { *(uint32_t *)(p + 4) = 2; *(uint64_t *)(p + 8) = 3; }\n"+
			"void set_c(unsigned char *p) { *(uint32_t *)(p + 0) = 4; *(uint64_t *)(p + 8) = 5; }\n"+
			"int main(void) { set_a(g_one); set_b(g_one); set_c(g_two); return 0; }\n")
	layouts := recoverWholeProgram(t, binary)
	if len(layouts) != 2 {
		t.Fatalf("got %d layouts, want 2: %s", len(layouts), describeLayouts(layouts))
	}
	one, two := false, false
	for _, candidate := range layouts {
		if hasFieldShape(candidate, [][2]int64{{0, 4}, {4, 4}, {8, 8}}) {
			one = true
			continue
		}
		if hasFieldShape(candidate, [][2]int64{{0, 4}, {8, 8}}) {
			two = true
			continue
		}
		t.Fatalf("unexpected layout: %s", describeLayouts(layouts))
	}
	if !one || !two {
		t.Fatalf("a global view is missing: %s", describeLayouts(layouts))
	}
}

// TestAllocationSizeCompletesLayout checks that the constant size of a heap
// allocation completes the object when only its first fields are accessed.
func TestAllocationSizeCompletesLayout(t *testing.T) {
	binary := buildCrossFunction(t, "heap_size",
		"#include <stdlib.h>\n"+
			"int main(void) {\n"+
			"    unsigned char *p = malloc(64);\n"+
			"    *(int *)(p + 0) = 1;\n"+
			"    *(int *)(p + 4) = 2;\n"+
			"    return *(int *)p;\n"+
			"}\n")
	layouts := recoverWholeProgram(t, binary)
	if len(layouts) != 1 {
		t.Fatalf("got %d layouts, want 1: %s", len(layouts), describeLayouts(layouts))
	}
	if layouts[0].Size != 64 {
		t.Fatalf("size %d, want 64: %s", layouts[0].Size, describeLayouts(layouts))
	}
	if !hasFieldShape(layouts[0], [][2]int64{{0, 4}, {4, 4}}) {
		t.Fatalf("fields changed: %s", describeLayouts(layouts))
	}
}

// TestFocusedFunctionExpandsGlobalCallees checks that focusing on main still
// merges a global object whose fields are written by callees. The callees take
// no frame pointer, so only absolute-address and constant-argument evidence can
// include them.
func TestFocusedFunctionExpandsGlobalCallees(t *testing.T) {
	binary := buildCrossFunction(t, "global_cross", `
static unsigned char g[64];
void init_a(void) { *(int *)(g + 0) = 1; *(int *)(g + 4) = 2; }
void use_b(void) { *(long *)(g + 8) = 3; }
int read_c(void) { return *(int *)(g + 16); }
int main(void) { init_a(); use_b(); return read_c(); }
`)
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeSSAIR), reify.WithFunction("main"), reify.WithCallees(true))
	if err != nil {
		t.Fatalf("lift: %v", err)
	}
	defer func() { _ = result.Close() }()
	layouts := recoverFromResult(t, result)
	if len(layouts) != 1 {
		t.Fatalf("got %d layouts, want 1: %s", len(layouts), describeLayouts(layouts))
	}
	if layouts[0].Size != 20 || !hasFieldShape(layouts[0], [][2]int64{{0, 4}, {4, 4}, {8, 8}, {16, 4}}) {
		t.Fatalf("focused layout is incomplete: %s", describeLayouts(layouts))
	}
}

// TestHeapArgumentSettersJoinOneObject checks that a heap object written by
// several callees through a pointer parameter becomes one layout. The setters
// only receive a register argument, and one of them reaches the store through a
// forwarding helper, so the expansion and the parameter identity both matter.
// The dynamic allocation of a is not a capacity, and joining a with the 64-byte
// allocation of b must not turn into a 64-byte type.
func TestHeapArgumentSettersJoinOneObject(t *testing.T) {
	binary := buildCrossFunction(t, "heap_args", `
#include <stdlib.h>
struct record { int key, second; long third; int fourth; };
static void common(struct record *p) { p->key = 1; }
static void leaf(struct record *p) { p->second = 2; }
static void forward(struct record *p) { leaf(p); }
static void other(struct record *p) { p->third = 3; }
int main(int argc, char **argv) {
    struct record *a = malloc(sizeof(*a) + (size_t)argc);
    struct record *b = malloc(64);
    common(a); forward(a); common(b); other(b);
    return argc;
}
`)
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeSSAIR), reify.WithFunction("main"), reify.WithCallees(true))
	if err != nil {
		t.Fatalf("lift: %v", err)
	}
	defer func() { _ = result.Close() }()
	layouts := recoverFromResult(t, result)
	want := [][2]int64{{0, 4}, {4, 4}, {8, 8}}
	for _, candidate := range layouts {
		if !hasFieldShape(candidate, want) {
			continue
		}
		if candidate.Size != 16 {
			t.Fatalf("size %d, want the observed 16: %s", candidate.Size, describeLayouts(layouts))
		}
		return
	}
	t.Fatalf("heap setters did not join: %s", describeLayouts(layouts))
}

// TestDistinctHeapArgumentsStayApart checks that two allocations of different
// shapes keep their own layout even though both are written through a callee
// parameter. The identity comes from the allocation site, not from the setter.
func TestDistinctHeapArgumentsStayApart(t *testing.T) {
	binary := buildCrossFunction(t, "heap_apart", `
#include <stdlib.h>
struct small { int a, b; };
struct wide { long a, b, c; };
static void touch_small(struct small *p) { p->a = 1; p->b = 2; }
static void touch_wide(struct wide *p) { p->a = 1; p->c = 3; }
int main(int argc, char **argv) {
    struct small *s = malloc(8);
    struct wide *w = malloc(24);
    touch_small(s); touch_wide(w);
    return argc;
}
`)
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeSSAIR), reify.WithFunction("main"), reify.WithCallees(true))
	if err != nil {
		t.Fatalf("lift: %v", err)
	}
	defer func() { _ = result.Close() }()
	layouts := recoverFromResult(t, result)
	small, wide := false, false
	for _, candidate := range layouts {
		switch {
		case hasFieldShape(candidate, [][2]int64{{0, 4}, {4, 4}}):
			small = true
		case hasFieldShape(candidate, [][2]int64{{0, 8}, {16, 8}}):
			wide = true
		}
	}
	if !small || !wide {
		t.Fatalf("heap layouts merged or missing (small=%v wide=%v): %s", small, wide, describeLayouts(layouts))
	}
}
