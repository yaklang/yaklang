// Package light contains compile-to-IR checks selected by the fast L1 gate.
// Every test in this directory must use the TestLight_ prefix.
package light

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa2llvm/compiler"
)

func compileToIR(t *testing.T, code string, bindings map[string]compiler.ExternBinding) string {
	t.Helper()
	outFile := filepath.Join(t.TempDir(), "module.ll")
	opts := []compiler.CompileOption{
		compiler.WithCompileSourceCode(code),
		compiler.WithCompileLanguage("yak"),
		compiler.WithCompileWorkDir(t.TempDir()),
		compiler.WithCompileOutputFile(outFile),
		compiler.WithCompileEmitLLVM(true),
	}
	if len(bindings) > 0 {
		opts = append(opts, compiler.WithCompileExternBindings(bindings))
	}
	_, err := compiler.CompileToExecutable(opts...)
	require.NoError(t, err)

	data, err := os.ReadFile(outFile)
	require.NoError(t, err)
	require.NotEmpty(t, data)
	return string(data)
}

func testInteropExternBindings() map[string]compiler.ExternBinding {
	return map[string]compiler.ExternBinding{
		"getObject": {
			Symbol: "yak_runtime_get_object",
			Return: compiler.ExternTypePtr,
		},
	}
}

func requireNoLLVMPhiNodes(t *testing.T, ir string) {
	t.Helper()
	for _, line := range strings.Split(ir, "\n") {
		if strings.Contains(line, " phi ") {
			t.Fatalf("unexpected LLVM phi node: %q", line)
		}
	}
}

func requireIRContainsGlobalCString(t *testing.T, ir, literal string) {
	t.Helper()
	require.Contains(t, ir, `c"`+literal+`\00"`)
}

func requireIRContainsSlotLowering(t *testing.T, ir string) {
	t.Helper()
	require.Contains(t, ir, "yak_slot_")
	require.Contains(t, ir, "yak_load_")
}

func requireIRContainsInOrder(t *testing.T, ir string, parts ...string) {
	t.Helper()
	last := -1
	for _, part := range parts {
		searchFrom := last + 1
		if searchFrom < 0 {
			searchFrom = 0
		}
		offset := strings.Index(ir[searchFrom:], part)
		idx := -1
		if offset >= 0 {
			idx = searchFrom + offset
		}
		require.NotEqualf(t, -1, idx, "expected IR to contain %q", part)
		require.Greaterf(t, idx, last, "expected IR part %q after previous part", part)
		last = idx
	}
}

func requireIRAvoidsLegacyCallEntrypoints(t *testing.T, ir string) {
	t.Helper()
	require.NotContains(t, ir, "call void @yak_runtime_dispatch")
	require.NotContains(t, ir, "call void @yak_runtime_spawn")
	require.NotContains(t, ir, "call void @yak_runtime_invoke_async")
}
