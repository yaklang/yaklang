package reify_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
)

// buildFocusFixture compiles a hub function with four direct calls. The
// round-5 review used a function in /usr/bin/git, but a distribution binary
// changes with every system upgrade; the fixture keeps the same shape and
// reads the addresses from its own symbol table.
func buildFocusFixture(t *testing.T) (bin string, hub uint64, leaves map[string]uint64) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the fixture is an ELF binary")
	}
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "focus.c")
	code := `int leaf_a(int x) { return x + 1; }
int leaf_b(int x) { return x + 2; }
int leaf_c(int x) { return x + 3; }
int leaf_d(int x) { return x + 4; }
int hub(int x) { return leaf_a(x) + leaf_b(x) + leaf_c(x) + leaf_d(x); }
int main(void) { return hub(1); }
`
	require.NoError(t, os.WriteFile(src, []byte(code), 0o600))
	bin = filepath.Join(dir, "focus")
	if out, err := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", src, "-o", bin).CombinedOutput(); err != nil {
		t.Skipf("cannot compile the fixture: %v\n%s", err, out)
	}
	artifact, _, err := reify.Inspect(context.Background(), bin)
	require.NoError(t, err)
	defer artifact.Close()
	leaves = make(map[string]uint64, 4)
	for _, symbol := range artifact.Image.Symbols {
		switch symbol.Name {
		case "hub":
			hub = symbol.Address
		case "leaf_a", "leaf_b", "leaf_c", "leaf_d":
			leaves[symbol.Name] = symbol.Address
		}
	}
	require.NotZero(t, hub, "the fixture must carry a hub symbol")
	require.Len(t, leaves, 4)
	return bin, hub, leaves
}

// TestCallGraphFocusByAddressMatchesDisasm pins the bug: the focused call graph
// must decode the same instructions disasm prints, including when the focus is
// a bare address.
func TestCallGraphFocusByAddressMatchesDisasm(t *testing.T) {
	bin, hub, leaves := buildFocusFixture(t)
	artifact, _, err := reify.Inspect(context.Background(), bin)
	require.NoError(t, err)
	defer artifact.Close()

	for _, focus := range []string{fmt.Sprintf("0x%x", hub), "hub"} {
		result, err := reify.CallGraphDetailed(context.Background(), artifact, reify.CallGraphOptions{Focus: focus, Depth: 1})
		require.NoError(t, err, "focus %q", focus)
		require.NotNil(t, result.Edges, "an empty result must still be a list")
		require.Len(t, result.Edges, len(leaves), "focus %q", focus)

		got := make(map[uint64]bool, len(result.Edges))
		for _, edge := range result.Edges {
			require.Equal(t, hub, edge.Caller, "caller of site 0x%x", edge.Site)
			got[edge.Callee] = true
		}
		for name, callee := range leaves {
			require.True(t, got[callee], "missing %s at 0x%x, got %v", name, callee, got)
		}
	}
}

// TestCallGraphAllCoversLateCalls checks that a whole-image export is not cut
// short: all four calls must appear with the hub as caller.
func TestCallGraphAllCoversLateCalls(t *testing.T) {
	bin, hub, _ := buildFocusFixture(t)
	artifact, _, err := reify.Inspect(context.Background(), bin)
	require.NoError(t, err)
	defer artifact.Close()

	result, err := reify.CallGraphDetailed(context.Background(), artifact, reify.CallGraphOptions{All: true})
	require.NoError(t, err)
	require.NotNil(t, result.Edges)
	require.False(t, result.Coverage.Truncated, "a whole-image export must report complete coverage")
	require.Greater(t, result.Coverage.Refs, 0)

	found := 0
	for _, edge := range result.Edges {
		if edge.Caller == hub {
			found++
		}
	}
	require.GreaterOrEqual(t, found, 4, "hub 0x%x has %d edges in the whole-image export", hub, found)
}
