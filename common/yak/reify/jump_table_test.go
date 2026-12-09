package reify_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
)

// switchSource is the smallest source that makes gcc emit a code dispatch
// table instead of folding the cases into arithmetic: every case calls a
// distinct noinline function, so each case owns its own code block.
const switchSource = `
#include <stdio.h>
__attribute__((noinline)) static int f0(int x){ return x*3; }
__attribute__((noinline)) static int f1(int x){ return x+7; }
__attribute__((noinline)) static int f2(int x){ return x-9; }
__attribute__((noinline)) static int f3(int x){ return x^5; }
__attribute__((noinline)) static int f4(int x){ return x*11; }
__attribute__((noinline)) static int f5(int x){ return x/2; }
int pick(int x) {
    switch (x) {
    case 0: return f0(x);
    case 1: return f1(x);
    case 2: return f2(x);
    case 3: return f3(x);
    case 4: return f4(x);
    case 5: return f5(x);
    default: return -1;
    }
}
int main(int argc, char **argv) { printf("%d\n", pick(argc)); return 0; }
`

func buildSwitchBinary(t *testing.T, flags ...string) string {
	t.Helper()
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "switch.c")
	require.NoError(t, os.WriteFile(src, []byte(switchSource), 0o644))
	bin := filepath.Join(dir, "switch")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	args := append(append([]string{"-O2"}, flags...), "-o", bin, src)
	if out, err := exec.Command("gcc", args...).CombinedOutput(); err != nil {
		t.Skipf("cannot compile test binary: %v\n%s", err, out)
	}
	return bin
}

// TestJumpTablesResolveAbsoluteAndRelativeForms pins both x86-64 dispatch
// forms: a position-dependent image keeps absolute 8-byte targets in the
// table, a position-independent image keeps signed 4-byte offsets from the
// table base. A resolver that only knows one form reports a table with no
// targets for the other.
func TestJumpTablesResolveAbsoluteAndRelativeForms(t *testing.T) {
	cases := []struct {
		name     string
		flags    []string
		entry    int
		relative bool
	}{
		{name: "absolute", flags: []string{"-fno-pie", "-no-pie"}, entry: 8},
		{name: "relative", flags: []string{"-pie", "-fPIE"}, entry: 4, relative: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			bin := buildSwitchBinary(t, testCase.flags...)
			artifact, _, err := reify.Inspect(context.Background(), bin)
			require.NoError(t, err)
			defer artifact.Close()

			tables, err := reify.JumpTables(context.Background(), artifact, "pick")
			require.NoError(t, err)
			require.Len(t, tables, 1, "%+v", tables)
			table := tables[0]
			require.NotZero(t, table.Base)
			require.Equal(t, testCase.entry, table.EntrySize)
			require.Equal(t, testCase.relative, table.Relative)
			require.Equal(t, "pick", table.FunctionName)
			require.NotZero(t, table.Site)
			require.Len(t, table.Entries, 6, "%+v", table)
			seen := map[uint64]bool{}
			for _, target := range table.Entries {
				require.False(t, seen[target], "duplicate target 0x%x", target)
				seen[target] = true
				_, err := artifact.ExecutableRegionAt(target, 1)
				require.NoError(t, err, "target 0x%x is not executable", target)
			}
		})
	}
}
