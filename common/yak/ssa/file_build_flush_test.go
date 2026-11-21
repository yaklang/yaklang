package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A package with hundreds of files used to hold every finished function until
// the batch barrier. The flush below is the barrier's own spill, moved to the
// end of one file's build.
func TestFlushFinishedFileBuildRespectsThreshold(t *testing.T) {
	prog := newSplitWriteProgram(t)
	fn := prog.NewFunction("flushWindow")
	builder := fn.GetOrCreateBuilder()
	require.NotNil(t, builder.EmitConstInst(1))
	fn.Finish()
	require.NotZero(t, prog.Cache.CountInstruction(), "the fixture must have resident IR")

	t.Setenv("YAK_SSA_FILE_FLUSH_THRESHOLD", "1000000")
	prog.Cache.FlushFinishedFileBuild()
	require.Zero(t, prog.Cache.FileBuildFlushCount(), "a resident set under the window must not flush")

	t.Setenv("YAK_SSA_FILE_FLUSH_THRESHOLD", "1")
	prog.Cache.FlushFinishedFileBuild()
	require.EqualValues(t, 1, prog.Cache.FileBuildFlushCount(), "the finished file build must spill once")
}
