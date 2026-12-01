//go:build ssa2llvm_yak_e2e

package tests

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// yakE2ECompileTimeout bounds one native compile. The shared mustpass budget
// (5m) assumes a warm page cache; patching libyak.a and linking a static
// executable right after a fresh runtime build can take longer, and a timeout
// there would report the wrong cause.
const yakE2ECompileTimeout = 12 * time.Minute

// checkYakFixture compiles one fixture with the shipping CLI, runs the native
// executable, and compares the whole output. There is no interpreter fallback:
// a compile error, a non-zero exit and a byte difference all fail the subtest.
func checkYakFixture(t *testing.T, name, want string) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("testdata", "yak_e2e", name+".yak"))
	require.NoError(t, err)

	bin := filepath.Join(t.TempDir(), "script.bin")
	compiled := runSSA2LLVMCLIInDirScratchTimeout(t, yakE2ECompileTimeout, "compile", script, "-o", bin, "-f", "", "-a")
	require.Zerof(t, compiled.ExitCode, "ssa2llvm compile %s failed:\n%s", name, compiled.Output)

	run := runProcessInDirTimeout(t, 60*time.Second, filepath.Dir(bin), bin, map[string]string{
		"YAKIT_HOME": t.TempDir(),
	})
	require.Zerof(t, run.ExitCode, "compiled %s failed:\n%s", name, run.Output)
	require.Equal(t, want, run.Output, "%s: native program output", name)
	t.Logf("%s.yak => %q", name, run.Output)
}

func TestYakAOTAlgorithms(t *testing.T) {
	for _, tc := range []struct {
		name, want string
	}{
		{
			name: "sort",
			want: "-2\n1\n3\n5\n5\n",
		},
		{
			name: "fibonacci",
			want: "0 0\n1 1\n55 55\n",
		},
		{
			name: "postfix",
			want: "9\n",
		},
		{
			name: "binary_search",
			want: "0\n4\n3\n-1\n-1\n",
		},
		{
			name: "reverse_words",
			want: "LLVM 你好 Yak\none\n",
		},
		// Lowering regressions. Each one used to produce a wrong word instead of
		// an error, so they stay as fixtures for the exact shapes that failed.
		{
			name: "loop_slice_write",
			want: "12\n2\n",
		},
		{
			name: "append_loop",
			want: "3\n1\n11\n",
		},
		{
			name: "nested_index",
			want: "140\n",
		},
		{
			name: "string_accum",
			want: "a-b-c\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkYakFixture(t, tc.name, tc.want)
		})
	}
}
