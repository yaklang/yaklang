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
