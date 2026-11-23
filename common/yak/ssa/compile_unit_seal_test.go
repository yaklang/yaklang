package ssa

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// TestSealCompileUnitsMarksLibraryFunctions checks that sealing a compile unit
// marks the unfinished functions of the owning library. Go package functions
// never reach finished during a compile, so this flag is what makes their
// boundary values evictable.
func TestSealCompileUnitsMarksLibraryFunctions(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)
	prog := newProgramWithTTL(programName, 20*time.Millisecond, ProgramCacheDBWrite, filesys.NewVirtualFs())

	lib := prog.EnsureLibraryForCompileUnit("lib/pkg")
	require.NotNil(t, lib)
	builder := lib.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	require.NotNil(t, builder)
	fn := builder.Function
	require.False(t, fn.IsFinished())
	require.False(t, fn.IsCompileSealed())

	require.Equal(t, 1, prog.SealCompileUnits([]string{"lib/pkg"}))
	require.True(t, fn.IsCompileSealed())
	// Sealing twice must not report new functions.
	require.Equal(t, 0, prog.SealCompileUnits([]string{"lib/pkg"}))
}

// TestSealedBoundaryValueEvictable pins the release decision: a parameter
// member stays while its unit is open, and becomes evictable once the unit is
// sealed and the row is persisted.
func TestSealedBoundaryValueEvictable(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)
	prog := newProgramWithTTL(programName, 20*time.Millisecond, ProgramCacheDBWrite, filesys.NewVirtualFs())
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	require.NotNil(t, builder)

	param := builder.NewParam("receiver")
	member := builder.NewParameterMember("field", param, builder.EmitConstInst("key"))
	require.NotNil(t, member)

	require.False(t, sealedBoundaryValueEvictable(member, false), "an unsaved row can never be evicted")
	require.False(t, sealedBoundaryValueEvictable(member, true), "an open unit keeps the member resident")

	builder.Function.markCompileSealed()
	require.True(t, sealedBoundaryValueEvictable(member, true), "a sealed unit releases persisted members")
	require.False(t, sealedBoundaryValueEvictable(member, false), "sealing must not drop an unsaved row")

	// Non-boundary values follow the ordinary spill path, not this decision.
	require.False(t, sealedBoundaryValueEvictable(builder.EmitConstInst("plain"), true))
}

// TestCompactSavedVariableTableKeepsNames checks that a sealed unit trades the
// variable objects for their names and keeps the value resident.
func TestCompactSavedVariableTableKeepsNames(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)
	prog := newProgramWithTTL(programName, 20*time.Millisecond, ProgramCacheDBWrite, filesys.NewVirtualFs())
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	require.NotNil(t, builder)

	var value Instruction = builder.EmitConstInst("payload")
	variable := builder.CreateVariable("payloadVar")
	asValue, ok := ToValue(value)
	require.True(t, ok)
	builder.AssignVariable(variable, asValue)
	holder := value.(interface{ getAnValue() *anValue }).getAnValue()
	require.NotNil(t, holder.getVariablesMap())

	store := prog.Cache.instructions
	builder.Function.markCompileSealed()
	store.markPersisted(value.GetId())
	store.compactSavedVariableTable(value.GetId(), value)

	require.Nil(t, holder.variables, "the variable objects are dropped")
	require.Equal(t, []string{"payloadVar"}, holder.coldState().compactVarNames, "the name order is kept")
	require.NotNil(t, prog.Cache.GetInstruction(value.GetId()), "the value body stays resident")
}

// TestSealedOrdinaryValueEvictable pins the second release decision: an
// ordinary value that owns a variable table stays while its unit is open, and
// becomes evictable once the unit is sealed and the row is persisted.
func TestSealedOrdinaryValueEvictable(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)
	prog := newProgramWithTTL(programName, 20*time.Millisecond, ProgramCacheDBWrite, filesys.NewVirtualFs())
	builder := prog.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	require.NotNil(t, builder)

	var value Instruction = builder.EmitConstInst("payload")
	variable := builder.CreateVariable("payloadVar")
	asValue, ok := ToValue(value)
	require.True(t, ok)
	builder.AssignVariable(variable, asValue)
	require.NotNil(t, value.(interface{ getAnValue() *anValue }).getAnValue().getVariablesMap())

	require.False(t, sealedOrdinaryValueEvictable(value, false), "an unsaved row can never be evicted")
	require.False(t, sealedOrdinaryValueEvictable(value, true), "an open unit keeps a named value resident")

	builder.Function.markCompileSealed()
	require.True(t, sealedOrdinaryValueEvictable(value, true), "a sealed unit releases persisted named values")

	// Boundary values keep their own rule.
	param := builder.NewParam("receiver")
	member := builder.NewParameterMember("field", param, builder.EmitConstInst("key"))
	require.False(t, sealedOrdinaryValueEvictable(member, true), "boundary values are not ordinary values")
}
