package test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
)

// buildCXX compiles one C++ sample without debug information. The symbol table
// keeps the compiler-encoded names, so the test exercises the demangled lookup.
func buildCXX(t *testing.T, name, code string) string {
	t.Helper()
	compiler, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, name+".cpp")
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, name)
	build := exec.Command(compiler, "-O0", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("g++ build failed: %v\n%s", err, output)
	}
	return binary
}

// TestDemangledFunctionNameResolves checks that a focused lift accepts the C++
// signature a user types. The mangled spelling must reach the same region, and
// the recovery must still name the object the method observes.
func TestDemangledFunctionNameResolves(t *testing.T) {
	binary := buildCXX(t, "overloads", `
struct Pair { int x; int y; long total; int sum() const; int sum(int i) const; };
int Pair::sum() const { return x + y + (int)total; }
int Pair::sum(int i) const { return x + y + (int)total + i; }
int main() { Pair p{1, 2, 3}; return p.sum() + p.sum(2); }
`)
	demangled, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeSSAIR),
		reify.WithFunction("Pair::sum() const"),
		reify.WithCallees(true))
	if err != nil {
		t.Fatalf("demangled lift: %v", err)
	}
	defer func() { _ = demangled.Close() }()
	mangled, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeSSAIR),
		reify.WithFunction("_ZNK4Pair3sumEv"),
		reify.WithCallees(true))
	if err != nil {
		t.Fatalf("mangled lift: %v", err)
	}
	defer func() { _ = mangled.Close() }()
	if demangled.Region.Address != mangled.Region.Address || demangled.Region.Address == 0 {
		t.Fatalf("demangled region %#x, mangled region %#x", demangled.Region.Address, mangled.Region.Address)
	}
	layouts := recoverFromResult(t, demangled)
	for _, candidate := range layouts {
		if hasFieldShape(candidate, [][2]int64{{0, 4}, {4, 4}, {8, 8}}) {
			return
		}
	}
	t.Fatalf("focused C++ method recovered no object: %s", describeLayouts(layouts))
}

// TestUnknownFunctionNameKeepsError checks the failure a user sees for a name
// that no spelling matches.
func TestUnknownFunctionNameKeepsError(t *testing.T) {
	binary := buildCXX(t, "unknown", `
struct Pair { int x; int y; int sum() const; };
int Pair::sum() const { return x + y; }
int main() { Pair p{1, 2}; return p.sum(); }
`)
	_, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeSSAIR), reify.WithFunction("Pair::missing() const"))
	if err == nil {
		t.Fatal("unknown function name did not fail")
	}
	if got := err.Error(); got != `symbol "Pair::missing() const" does not exist` {
		t.Fatalf("error = %q", got)
	}
}
