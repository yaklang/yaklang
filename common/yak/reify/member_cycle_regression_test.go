package reify_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
)

// TestSourceLiftSurvivesRecoveredTypeCycle guards the stack overflow that a
// recovered type cycle could trigger in the member walk: lifting a real binary
// function must finish with source instead of recursing until the stack is
// gone. The tmux and ffmpeg builds differ between systems, so the test lifts
// each entry function and asserts the invariant, not one build's cycle.
func TestSourceLiftSurvivesRecoveredTypeCycle(t *testing.T) {
	cases := []struct{ name, path string }{
		{name: "tmux-main", path: "/usr/bin/tmux"},
		{name: "ffmpeg-main", path: "/usr/bin/ffmpeg"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := os.Stat(testCase.path); err != nil {
				t.Skipf("%s is not installed", testCase.path)
			}
			artifact, _, err := reify.Inspect(context.Background(), testCase.path)
			require.NoError(t, err)
			entry, ok := artifact.Image.EntryPoint()
			require.NoError(t, artifact.Close())
			if !ok || entry == 0 {
				t.Skipf("%s has no entry point", testCase.path)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			result, err := reify.Lift(ctx, testCase.path,
				reify.WithMode(reify.ModeSource),
				reify.WithAddress(fmt.Sprintf("0x%x", entry), "8192"),
			)
			require.NoError(t, err)
			require.NotNil(t, result)
			defer func() { _ = result.Close() }()
			require.NotEmpty(t, result.Source)
		})
	}
}
