package reify_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// gitCallFixture is the git function the round-5 review used: disasm shows four
// direct calls in it, so the call graph must report the same four.
const (
	gitCallFixture       = "/usr/bin/git"
	gitCallFixtureFocus  = "0x1ceb30"
	gitCallFixtureSymbol = "sub_0x1ceb30"
)

func openGitArtifact(t *testing.T) *core.Artifact {
	t.Helper()
	if _, err := os.Stat(gitCallFixture); err != nil {
		t.Skipf("%s is not installed", gitCallFixture)
	}
	artifact, _, err := reify.Inspect(context.Background(), gitCallFixture)
	require.NoError(t, err)
	t.Cleanup(func() { _ = artifact.Close() })
	return artifact
}

// TestCallGraphFocusByAddressMatchesDisasm pins the bug: the focused call graph
// must decode the same instructions disasm prints, including when the focus is
// a bare address.
func TestCallGraphFocusByAddressMatchesDisasm(t *testing.T) {
	artifact := openGitArtifact(t)
	wantCallees := []uint64{0x1d6960, 0x1cea00, 0x1ce710, 0x399830}

	for _, focus := range []string{gitCallFixtureFocus, gitCallFixtureSymbol} {
		result, err := reify.CallGraphDetailed(context.Background(), artifact, reify.CallGraphOptions{Focus: focus, Depth: 1})
		require.NoError(t, err, "focus %q", focus)
		require.NotNil(t, result.Edges, "an empty result must still be a list")
		require.GreaterOrEqual(t, len(result.Edges), 4, "focus %q found %d edges", focus, len(result.Edges))

		got := make(map[uint64]bool, len(result.Edges))
		for _, edge := range result.Edges {
			require.Equal(t, uint64(0x1ceb30), edge.Caller, "caller of site 0x%x", edge.Site)
			got[edge.Callee] = true
		}
		for _, callee := range wantCallees {
			require.True(t, got[callee], "missing callee 0x%x, got %v", callee, got)
		}
	}
}

// TestCallGraphAllCoversLateCalls checks that a whole-image export is not cut
// short: the same four calls must appear with caller 0x1ceb30.
func TestCallGraphAllCoversLateCalls(t *testing.T) {
	artifact := openGitArtifact(t)
	result, err := reify.CallGraphDetailed(context.Background(), artifact, reify.CallGraphOptions{All: true})
	require.NoError(t, err)
	require.NotNil(t, result.Edges)
	require.False(t, result.Coverage.Truncated, "a whole-image export must report complete coverage")
	require.Greater(t, result.Coverage.Refs, 0)

	found := 0
	for _, edge := range result.Edges {
		if edge.Caller == 0x1ceb30 {
			found++
		}
	}
	require.GreaterOrEqual(t, found, 4, "caller 0x1ceb30 has %d edges in the whole-image export", found)
}
