package reify_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
)

// TestSourceLiftSurvivesRecoveredTypeCycle reproduces the stack overflow: the
// recovered type graph of these functions closes into a cycle, and a member
// walk must stop on it instead of recursing until the stack is gone.
func TestSourceLiftSurvivesRecoveredTypeCycle(t *testing.T) {
	// tmux closes into a cycle on this build and overflowed the stack before
	// the guard. The ffmpeg build available here does not hit a cycle at the
	// same address, so it guards the no-crash invariant only.
	cases := []struct {
		name      string
		path      string
		address   string
		size      string
		wantCycle bool
	}{
		{name: "tmux-main", path: "/usr/bin/tmux", address: "0x5190", size: "8622", wantCycle: true},
		{name: "ffmpeg-main", path: "/usr/bin/ffmpeg", address: "0x9600", size: "13445"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := os.Stat(testCase.path); err != nil {
				t.Skipf("%s is not installed", testCase.path)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			result, err := reify.Lift(ctx, testCase.path,
				reify.WithMode(reify.ModeSource),
				reify.WithAddress(testCase.address, testCase.size),
			)
			require.NoError(t, err)
			if result == nil {
				t.Fatalf("lift returned no result")
			}
			defer func() { _ = result.Close() }()
			require.NotEmpty(t, result.Source)
			if !testCase.wantCycle {
				return
			}
			require.True(t, result.Partial, "a recovered type cycle must mark the render partial")
			codes := make(map[string]bool, len(result.Diagnostics))
			for _, diagnostic := range result.Diagnostics {
				codes[diagnostic.Code] = true
			}
			require.True(t, codes["member_cycle"] || codes["member_depth"],
				"want a member_cycle or member_depth diagnostic, got %v", codes)
		})
	}
}
