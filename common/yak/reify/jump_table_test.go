package reify_test

import (
	"bytes"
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

// TestJumpTablesResolveBaseThroughRegisterChain covers the form where the
// table base is not part of the load itself: lea reg, [rip+table]; ...;
// movsxd rax, [reg+index*4]; add rax, reg; jmp rax. The base register is set
// several blocks earlier, often before a loop, so a same-block writer lookup
// misses it. The dispatch bytes are checked first; a different build of the
// same tool skips instead of asserting unrelated addresses.
func TestJumpTablesResolveBaseThroughRegisterChain(t *testing.T) {
	cases := []struct {
		name       string
		path       string
		function   string
		site, base uint64
		dispatch   []byte
		count      int
		first      uint64
		last       uint64
	}{
		{
			name: "ls", path: "/bin/ls", function: "sub_0x3580",
			site: 0x36b1, base: 0x1d174,
			dispatch: []byte{0x48, 0x01, 0xd8, 0x3e, 0xff, 0xe0}, // add rbx, rax; notrack jmp rax
			count:    277, first: 0x41de, last: 0x36b4,
		},
		{
			name: "tmux", path: "/usr/bin/tmux", function: "sub_0x5190",
			site: 0x552f, base: 0x129f60,
			dispatch: []byte{0x4c, 0x01, 0xe8, 0x3e, 0xff, 0xe0}, // add r13, rax; notrack jmp rax
			count:    69, first: 0x5cbf, last: 0x5b23,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := os.Stat(testCase.path); err != nil {
				t.Skipf("%s is not installed", testCase.path)
			}
			ctx := context.Background()
			artifact, _, err := reify.Inspect(ctx, testCase.path)
			require.NoError(t, err)
			defer artifact.Close()
			region, err := artifact.RegionAt(testCase.site-3, uint64(len(testCase.dispatch)))
			if err != nil {
				t.Skipf("dispatch site 0x%x is not mapped: %v", testCase.site, err)
			}
			raw, err := artifact.Reader.Bytes(region.Offset, uint64(len(testCase.dispatch)))
			if err != nil || !bytes.Equal(raw, testCase.dispatch) {
				t.Skipf("binary changed: dispatch bytes at 0x%x are %x", testCase.site-3, raw)
			}
			// The dispatch bytes are generic (add; jmp), so a rebuilt binary can
			// keep them while the table moves. Pin the table address by its first
			// entry as well; a build that moved the table skips instead of
			// asserting addresses from another build.
			tableRegion, err := artifact.RegionAt(testCase.base, 4)
			if err != nil {
				t.Skipf("table address 0x%x is not mapped: %v", testCase.base, err)
			}
			tableBytes, err := artifact.Reader.Bytes(tableRegion.Offset, 4)
			if err != nil {
				t.Skipf("table address 0x%x is unreadable: %v", testCase.base, err)
			}
			firstDelta := int32(uint32(testCase.first) - uint32(testCase.base))
			if !bytes.Equal(tableBytes, []byte{
				byte(firstDelta), byte(firstDelta >> 8), byte(firstDelta >> 16), byte(firstDelta >> 24),
			}) {
				t.Skipf("binary changed: table at 0x%x starts with %x, want delta %d",
					testCase.base, tableBytes, firstDelta)
			}

			tables, err := reify.JumpTables(ctx, artifact, testCase.function)
			require.NoError(t, err)
			require.Len(t, tables, 1, "%+v", tables)
			table := tables[0]
			require.Equal(t, testCase.site, table.Site)
			require.Equal(t, testCase.base, table.Base)
			require.Equal(t, 4, table.EntrySize)
			require.True(t, table.Relative)
			require.False(t, table.Truncated)
			require.Len(t, table.Entries, testCase.count)
			require.Equal(t, testCase.first, table.Entries[0])
			require.Equal(t, testCase.last, table.Entries[testCase.count-1])
			for index, target := range table.Entries {
				_, err := artifact.ExecutableRegionAt(target, 1)
				require.NoError(t, err, "entry %d points at 0x%x", index, target)
			}
		})
	}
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
