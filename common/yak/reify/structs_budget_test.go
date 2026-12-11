package reify

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
)

// wholeImageStructs mirrors the structs command: one whole-image SSA lift and
// one recovery pass with the production budgets.
func wholeImageStructs(ctx context.Context, path string) (result *Result, recovered *structrecover.Result, err error) {
	result, err = Lift(ctx, path,
		WithMode(ModeSSAIR),
		WithSkipText(),
		WithCallees(false),
	)
	if err != nil {
		return nil, nil, err
	}
	recovered, err = structrecover.RecoverDetailed(result.Program,
		structrecover.WithContext(ctx),
		structrecover.WithBudget(structrecover.Budget{MaxObjects: 8192, MaxOps: 500000, MaxDepth: 32}),
	)
	if err != nil {
		_ = result.Close()
		return nil, nil, err
	}
	return result, recovered, nil
}

// TestStructsRealBinariesReturnQuickly pins the original hang: /usr/bin/git
// used to spend over 50 minutes in an unindexed recovery pass, and v8.dll spent
// its budget in a direct-call walk that decoded every exported stub. Both must
// finish within ten seconds even when the answer is partial; package-parallel
// runs on a shared machine need that headroom, and the regression this pins is
// minutes long.
func TestStructsRealBinariesReturnQuickly(t *testing.T) {
	targets := []string{"/usr/bin/git"}
	if v8 := os.Getenv("REIFY_TEST_V8_DLL"); v8 != "" {
		targets = append(targets, v8)
	}
	limit := 10 * time.Second
	if os.Getenv("CI") != "" {
		// Shared runners are slower and run test packages in parallel. The hang
		// this test pins took over 50 minutes, so a wider cap still catches it.
		limit = 30 * time.Second
	}
	for _, target := range targets {
		if _, err := os.Stat(target); err != nil {
			t.Skipf("%s is not available: %v", target, err)
		}
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), limit+time.Second)
		result, recovered, err := wholeImageStructs(ctx, target)
		elapsed := time.Since(start)
		cancel()
		require.NoError(t, err, "structs %s", target)
		require.NotNil(t, result)
		require.NotNil(t, recovered)
		result.Close()
		require.Less(t, elapsed, limit, "structs %s returned in %s", target, elapsed)
		require.True(t, result.Partial, "a budgeted whole-image lift must report partial output")
		var named bool
		for _, diagnostic := range result.Diagnostics {
			if diagnostic.Code == "function-budget" {
				named = true
			}
		}
		require.True(t, named, "the lift must name the function budget")
	}
}

// TestStructsCancellationReturnsPromptly checks the SIGTERM path: main cancels
// the context, and every long phase stops at its next checkpoint instead of
// running to completion.
func TestStructsCancellationReturnsPromptly(t *testing.T) {
	if _, err := os.Stat("/usr/bin/git"); err != nil {
		t.Skip("/usr/bin/git is not available")
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	result, _, err := wholeImageStructs(ctx, "/usr/bin/git")
	elapsed := time.Since(start)
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, result)
	require.Less(t, elapsed, 2*time.Second, "canceled structs returned in %s", elapsed)
}
