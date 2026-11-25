package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The two-pass body pass may only drop a body that can no longer receive
// instructions. addFinished is where completion is decided today, so it must
// publish that closure on the function itself.
func TestAddFinishedMarksBodyClosed(t *testing.T) {
	prog, builder := newTestBuilder(t)
	chunk := &drainBodyChunk{prog: prog, size: 1 << 20}

	done := builder.NewFunc("closed-body")
	done.Finish()
	require.NoError(t, chunk.addFinished(done))
	require.True(t, done.IsBodyClosed(), "a finished body with no pending work is closed")

	open := builder.NewFunc("open-body")
	require.False(t, open.IsBodyClosed(), "an unfinished body is not closed")
}
