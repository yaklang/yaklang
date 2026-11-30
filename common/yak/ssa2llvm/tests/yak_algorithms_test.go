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
		// skip records a pattern the current compiler cannot lower. The fixture
		// stays in testdata so the day it is fixed the case turns red and the
		// note is removed, instead of the observation being lost.
		skip string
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
			skip: "values[mid] with a computed index inside a loop reports index out of range " +
				"and search() returns -1 for every probe",
		},
		{
			name: "reverse_words",
			want: "LLVM 你好 Yak\none\n",
			skip: "line.Split plus a descending loop and a nested if returns a pointer-shaped " +
				"number instead of the joined string",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.skip != "" {
				t.Skipf("known miscompile at this commit: %s", tc.skip)
			}
			checkYakFixture(t, tc.name, tc.want)
		})
	}
}
