package reify_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
)

// TestSourceABICommentAndLineAddresses pins the provenance a reverse
// engineering task needs from pseudo-C: the calling convention, the argument
// registers and widths, the return register, and the address of each line.
func TestSourceABICommentAndLineAddresses(t *testing.T) {
	if runtime.GOARCH != "amd64" || runtime.GOOS != "linux" {
		t.Skip("the ABI assertion is specific to x86-64 SysV")
	}
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src, bin := filepath.Join(dir, "abi.c"), filepath.Join(dir, "abi")
	code := `int add(int a, int b) { return a + b; }
int main(void) { return add(1, 2); }
`
	require.NoError(t, os.WriteFile(src, []byte(code), 0o600))
	if out, err := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", src, "-o", bin).CombinedOutput(); err != nil {
		t.Fatalf("gcc: %v\n%s", err, out)
	}

	result, err := reify.Lift(context.Background(), bin,
		reify.WithMode(reify.ModeSource), reify.WithFunction("add"), reify.WithLineAddresses())
	require.NoError(t, err)
	defer func() { _ = result.Close() }()

	require.Contains(t, result.Source, "/* ABI sysv64: args rdi(")
	require.Contains(t, result.Source, "rsi(")
	require.Contains(t, result.Source, "return rax(")
	require.NotContains(t, result.Source, "args none")

	var addressed int
	for _, line := range result.SourceMap {
		if len(line.Instructions) == 0 {
			continue
		}
		if strings.Contains(line.Text, "// 0x") {
			addressed++
		}
	}
	require.Greater(t, addressed, 0, "no emitted line carries an address")
	if !strings.Contains(result.Source, "// 0x") {
		t.Fatalf("source has no line address comment:\n%s", result.Source)
	}
}

// TestSourceLineAddressesOffByDefault keeps the default output compilable and
// stable for existing consumers.
func TestSourceLineAddressesOffByDefault(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src, bin := filepath.Join(dir, "plain.c"), filepath.Join(dir, "plain")
	code := "int answer(void) { return 42; }\nint main(void) { return answer(); }\n"
	require.NoError(t, os.WriteFile(src, []byte(code), 0o600))
	if out, err := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", src, "-o", bin).CombinedOutput(); err != nil {
		t.Fatalf("gcc: %v\n%s", err, out)
	}
	result, err := reify.Lift(context.Background(), bin, reify.WithMode(reify.ModeSource), reify.WithFunction("answer"))
	require.NoError(t, err)
	defer func() { _ = result.Close() }()
	require.NotContains(t, result.Source, "// 0x")
}

func TestSourceIndirectCallKeepsVTableSlot(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src, bin := filepath.Join(dir, "vcall.c"), filepath.Join(dir, "vcall")
	code := `struct V { char pad[0x70]; int (*f)(int, int); };
int callv(struct V *v, int a, int b) { return v->f(a, b); }
int main(void) { struct V v = {{0}}; v.f = 0; return callv(&v, 1, 2); }
`
	require.NoError(t, os.WriteFile(src, []byte(code), 0o600))
	if out, err := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", src, "-o", bin).CombinedOutput(); err != nil {
		t.Fatalf("gcc: %v\n%s", err, out)
	}
	result, err := reify.Lift(context.Background(), bin, reify.WithMode(reify.ModeSource), reify.WithFunction("callv"))
	require.NoError(t, err)
	defer func() { _ = result.Close() }()
	require.Contains(t, result.Source, "uint64_t (*)()")
	require.Contains(t, result.Source, "indirect [p0+0x70]")
	require.NotContains(t, result.Source, "(uint64_t)(())")
}

func TestSourceTailCallKeepsImport(t *testing.T) {
	if runtime.GOARCH != "amd64" || runtime.GOOS != "linux" {
		t.Skip("the fixture uses the x86-64 GOT form")
	}
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src, bin := filepath.Join(dir, "tail.c"), filepath.Join(dir, "tail")
	code := `#include <stdio.h>
int wrapper(const char *s) { return puts(s); }
int main(int argc, char *argv[]) { return wrapper(argc > 1 ? argv[1] : "x"); }
`
	require.NoError(t, os.WriteFile(src, []byte(code), 0o600))
	// -fno-plt turns the tail call into a jump through the GOT slot, which is
	// the form a tail call to an import takes in the binaries this test targets.
	if out, err := exec.Command(gcc, "-O2", "-fno-plt", "-fno-pie", "-no-pie", src, "-o", bin).CombinedOutput(); err != nil {
		t.Skipf("cannot compile the fixture: %v\n%s", err, out)
	}
	result, err := reify.Lift(context.Background(), bin,
		reify.WithMode(reify.ModeSource), reify.WithFunction("wrapper"))
	require.NoError(t, err)
	defer func() { _ = result.Close() }()
	require.Contains(t, result.Source, "puts(")
	require.Contains(t, result.Source, "import puts")
}
