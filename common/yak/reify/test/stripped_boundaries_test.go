package test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
)

// TestStrippedFunctionBoundaries checks that .eh_frame FDEs and the prologue
// fallback recover the same user function addresses after objcopy --strip-all.
// It also selects one synthetic sub_0x<address> entry and lifts it as a normal
// function.
func liftAll(t *testing.T, binary string) *reify.Result {
	t.Helper()
	result, err := reify.Lift(context.Background(), binary, reify.WithMode(reify.ModeAll))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func addressOf(functions map[uint64]string) uint64 {
	for address := range functions {
		return address
	}
	return 0
}

func TestStrippedFunctionBoundaries(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	objcopy, err := exec.LookPath("objcopy")
	if err != nil {
		t.Skip("objcopy is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "stripfuncs.c")
	code := "__attribute__((noinline)) int alpha(int x) { return x + 1; }\n" +
		"__attribute__((noinline)) int beta(int x) { return x * 2; }\n" +
		"int main(void) { return alpha(20) + beta(10); }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "stripfuncs")
	build := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-fno-inline", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("gcc failed: %v\n%s", err, output)
	}
	stripped := filepath.Join(directory, "stripfuncs-stripped")
	if output, err := exec.Command(objcopy, "--strip-all", binary, stripped).CombinedOutput(); err != nil {
		t.Skipf("objcopy failed: %v\n%s", err, output)
	}
	full := liftAll(t, binary)
	defer func() { _ = full.Close() }()
	bare := liftAll(t, stripped)
	defer func() { _ = bare.Close() }()
	if full.IR == nil || bare.IR == nil {
		t.Fatal("lift produced no LowIR")
	}
	wanted := make(map[uint64]string)
	for _, function := range full.IR.Functions {
		if function.Name == "alpha" || function.Name == "beta" || function.Name == "main" {
			wanted[function.Address] = function.Name
		}
	}
	if len(wanted) != 3 {
		t.Fatalf("unstripped functions = %+v, want alpha/beta/main", full.IR.Functions)
	}
	got := make(map[uint64]bool)
	for _, function := range bare.IR.Functions {
		got[function.Address] = true
	}
	for address, name := range wanted {
		if !got[address] {
			t.Fatalf("stripped boundaries lack %s at 0x%x: %+v", name, address, bare.IR.Functions)
		}
	}
	if len(bare.IR.Functions) < len(wanted) {
		t.Fatalf("stripped function count = %d, want at least %d", len(bare.IR.Functions), len(wanted))
	}
	// Every stripped function must have a synthetic name and a positive range.
	for _, function := range bare.IR.Functions {
		if function.Name == "" || function.Size == 0 {
			t.Fatalf("incomplete stripped boundary: %+v", function)
		}
	}
	synthetic := fmt.Sprintf("sub_0x%x", addressOf(wanted))
	selected, err := reify.Lift(context.Background(), stripped,
		reify.WithMode(reify.ModeAll), reify.WithFunction(synthetic))
	if err != nil {
		t.Fatalf("select synthetic %s: %v", synthetic, err)
	}
	defer func() { _ = selected.Close() }()
	if selected.Program == nil || selected.Functions != 1 {
		t.Fatalf("synthetic selection produced functions=%d program=%v", selected.Functions, selected.Program != nil)
	}
}
