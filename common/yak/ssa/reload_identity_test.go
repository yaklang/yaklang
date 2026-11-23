package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// R1 of the two-pass design: a value that was released and reloaded must keep
// its identity, and persisting it again must not add a row. The body pass
// releases every function it finishes, so a later unit that references one of
// those values goes through exactly this path.
func countProgramCodes(t *testing.T, programName string) int64 {
	t.Helper()
	var count int64
	require.NoError(t, ssadb.GetDB().Table("ir_codes").
		Where("program_name = ?", programName).Count(&count).Error)
	return count
}

func flushProgramCodes(t *testing.T, prog *Program) {
	t.Helper()
	store := prog.Cache.instructions
	require.NoError(t, store.residentCache.Flush(false))
	prog.Cache.FlushInstructionSaver()
	require.NoError(t, store.BarrierErr())
}

func TestReleasedConstReloadsWithSameIdentityAndRow(t *testing.T) {
	prog := newResidentDeltaProgram(t)
	name := prog.GetProgramName()

	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	number := builder.EmitConstInst(42)
	text := builder.EmitConstInst("hello")
	builder.Finish()
	numberID, textID := number.GetId(), text.GetId()
	require.NotZero(t, numberID)
	require.NotZero(t, textID)
	require.NotEqual(t, numberID, textID)

	flushProgramCodes(t, prog)
	before := countProgramCodes(t, name)
	require.True(t, prog.Cache.instructions.isPersisted(numberID))
	require.True(t, prog.Cache.instructions.isPersisted(textID))

	// Release the bodies, then reach them again the way a later unit does.
	prog.ReleasePersistedOrdinaryValues()
	require.False(t, prog.Cache.hasResidentInstruction(numberID), "the const must leave the resident map")

	reloadedNumber, ok := prog.GetInstructionById(numberID)
	require.True(t, ok)
	require.Equal(t, numberID, reloadedNumber.GetId(), "a reload must reuse the persisted id")
	require.Equal(t, SSAOpcodeConstInst, reloadedNumber.GetOpcode())

	reloadedText, ok := prog.GetInstructionById(textID)
	require.True(t, ok)
	require.Equal(t, textID, reloadedText.GetId())

	// Reading a reloaded const must not turn it into a write.
	flushProgramCodes(t, prog)
	require.Equal(t, before, countProgramCodes(t, name),
		"reload and re-persist must not add ir_codes rows")
	require.True(t, prog.Cache.instructions.isPersisted(numberID))
}

// The same guarantee for a normal instruction with users, not just a constant:
// a later unit resolves it by id, and that read must not fork a second row.
func TestReleasedInstructionReloadDoesNotDuplicateRows(t *testing.T) {
	prog := newResidentDeltaProgram(t)
	name := prog.GetProgramName()

	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	base := builder.EmitConstInst(7)
	sum := builder.EmitBinOp(OpAdd, base, builder.EmitConstInst(8))
	builder.Finish()
	require.NotNil(t, sum)

	flushProgramCodes(t, prog)
	before := countProgramCodes(t, name)

	prog.ReleasePersistedOrdinaryValues()
	reloaded, ok := prog.GetInstructionById(sum.GetId())
	require.True(t, ok)
	require.Equal(t, sum.GetId(), reloaded.GetId())

	flushProgramCodes(t, prog)
	require.Equal(t, before, countProgramCodes(t, name))
}
