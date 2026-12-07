package ssa

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// The review stage drops resident instructions and reads them back by id. A
// release is only safe if the reloaded instruction carries the same IR content
// the rules match on: opcode, name, text and source range. This test evicts the
// resident writer after persisting a function and compares those fields of every
// reloaded instruction against the pre-eviction snapshot.
//
// Block and function linkage is NOT covered here: in this split-write fixture the
// block row is not part of the flushed unit, so a reloaded instruction reports no
// block. Programs that persist block rows (the compile path) restore the location
// ids, but that path needs its own equality test before any review-side release.
func TestInstructionReloadByIDMatchesEvictedContent(t *testing.T) {
	prog := newSplitWriteProgram(t)
	fn := prog.NewFunction("reload_target")
	builder := fn.GetOrCreateBuilder()
	a := builder.EmitConstInst(7)
	b := builder.EmitConstInst(11)
	sum := builder.EmitBinOp(OpAdd, a, b)
	builder.CreateVariable("acc")
	builder.AssignVariable(builder.CreateVariable("acc"), sum)
	builder.Finish()
	prog.Cache.FlushCompileUnit("unit")
	prog.Cache.FlushInstructionSaver()

	store := prog.Cache.instructions
	type snapshot struct {
		id     int64
		opcode string
		name   string
		text   string
		start  int64
		end    int64
	}
	take := func(inst Instruction) snapshot {
		s := snapshot{id: inst.GetId(), opcode: inst.GetOpcode().String(), name: inst.GetName(), text: inst.String()}
		if r := inst.GetRange(); r != nil {
			s.start, s.end = int64(r.GetStartOffset()), int64(r.GetEndOffset())
		}
		return s
	}

	ids := []int64{a.GetId(), b.GetId(), sum.GetId()}
	before := make([]snapshot, len(ids))
	for i, id := range ids {
		inst := store.Get(id)
		require.NotNil(t, inst, fmt.Sprintf("instruction %d must be resident before the release", id))
		before[i] = take(inst)
	}

	// Drop the resident copy the way a batch release does, then read each
	// instruction back by id.
	store.writer.CloseWithoutSave()
	for i, id := range ids {
		reloaded, err := store.loadInstruction(id)
		require.NoError(t, err)
		require.NotNil(t, reloaded)
		require.Equal(t, before[i], take(reloaded), "reloaded instruction %d must match the evicted one", id)
	}
}
