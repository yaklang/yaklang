package reify_test

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
)

// TestWholeImageDisasmIsBounded is the regression for a whole-image disasm that
// used to decode every function of a large binary before paging. The default
// budget samples function starts and marks the result partial with a
// function-budget diagnostic.
func TestWholeImageDisasmIsBounded(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses /usr/bin/git")
	}
	start := time.Now()
	result, err := reify.Lift(context.Background(), "/usr/bin/git", reify.WithMode(reify.ModeASM))
	require.NoError(t, err)
	defer func() { _ = result.Close() }()
	require.Less(t, time.Since(start), 5*time.Second, "whole-image disasm is unbounded")
	require.True(t, result.Partial)
	require.NotNil(t, result.BoundaryStats)
	require.Greater(t, result.BoundaryStats.Truncated, 0)
	budgeted := false
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Code == "function-budget" {
			budgeted = true
		}
	}
	require.True(t, budgeted, "no function-budget diagnostic")
}

// TestWholeImageDisasmHonorsCancellation proves the decode observes ctx before
// it spends minutes on a large image.
func TestWholeImageDisasmHonorsCancellation(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses /usr/bin/git")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_, err := reify.Lift(ctx, "/usr/bin/git", reify.WithMode(reify.ModeASM))
	require.ErrorIs(t, err, context.Canceled)
	require.Less(t, time.Since(start), 5*time.Second)
}
