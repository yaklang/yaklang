package ssa

import (
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/dbcache"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A compile that is killed after a compile-unit boundary must still expose the
// functions that finished. Function rows used to be written only by Close, so
// an interrupted compile lost every declaration while its parameters and blocks
// were already durable.
func TestCompileUnitBoundaryCheckpointsFinishedFunction(t *testing.T) {
	programName := uuid.NewString()
	require.NoError(t, ssadb.EnsureProgramCompiling(programName, Application))
	// Simulate a kill: the program cache is never closed or saved. The rows
	// written at the boundary are all a later reader can see.
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), programName) })

	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(programName))
	require.NoError(t, err)
	cfg.SetCompileUnitSplit(true)

	prog := NewProgram(cfg, ProgramCacheDBWrite, Application, nil, "", 1)
	t.Cleanup(prog.Cache.CloseWithoutSave)
	builder := prog.GetAndCreateFunctionBuilder("", "finishedFunction")
	param := builder.NewParam("arg")
	blockID := builder.Function.EnterBlock
	builder.EmitUndefined("body")
	builder.Finish()

	prog.Cache.FlushCompileUnit("unit-a")
	prog.Cache.FlushInstructionSaver()

	// The declaration and the rows it points at are durable without a close.
	for name, id := range map[string]int64{
		"function": builder.Function.GetId(),
		"param":    param.GetId(),
		"block":    blockID,
	} {
		require.NotNil(t, ssadb.GetIrCodeItemById(ssadb.GetDB(), programName, id),
			"%s row must be durable after the boundary", name)
	}
	// The function object itself stays resident for cross-unit resolution.
	require.True(t, prog.Cache.hasResidentInstruction(builder.Function.GetId()),
		"checkpoint must not evict the declaration")

	irProg, err := ssadb.GetProgram(programName, Application)
	require.NoError(t, err)
	require.Equal(t, string(ssadb.CompileStateCompiling), irProg.CompileState)
	require.False(t, irProg.IsCompileComplete(), "a killed compile must stay identifiable")

	// A completed compile flips the state and upserts the same row.
	require.NoError(t, prog.Cache.SaveToDatabase())
	irProg, err = ssadb.GetProgram(programName, Application)
	require.NoError(t, err)
	require.Equal(t, string(ssadb.CompileStateFinished), irProg.CompileState)
	require.True(t, irProg.IsCompileComplete())
	require.Equal(t, int64(1), countIrCodes(t, programName, builder.Function.GetId()),
		"the final save must update the checkpointed row, not insert a second one")
}

// An unfinished function still needs its live scopes, so the boundary must not
// write a partial declaration: only Finish() makes a function durable.
func TestCompileUnitBoundarySkipsUnfinishedFunction(t *testing.T) {
	programName := uuid.NewString()
	require.NoError(t, ssadb.EnsureProgramCompiling(programName, Application))
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), programName) })

	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(programName))
	require.NoError(t, err)
	cfg.SetCompileUnitSplit(true)

	prog := NewProgram(cfg, ProgramCacheDBWrite, Application, nil, "", 1)
	t.Cleanup(prog.Cache.CloseWithoutSave)
	builder := prog.GetAndCreateFunctionBuilder("", "unfinishedFunction")
	builder.EmitUndefined("body")

	prog.Cache.FlushCompileUnit("unit-a")
	prog.Cache.FlushInstructionSaver()

	require.Nil(t, ssadb.GetIrCodeItemById(ssadb.GetDB(), programName, builder.Function.GetId()),
		"an unfinished function must not be checkpointed")
	require.True(t, prog.Cache.hasResidentInstruction(builder.Function.GetId()))
}

func countIrCodes(t *testing.T, programName string, id int64) int64 {
	t.Helper()
	var count int64
	require.NoError(t, ssadb.GetDB().Model(&ssadb.IrCode{}).
		Where("program_name = ? AND code_id = ?", programName, id).
		Count(&count).Error)
	return count
}

// A saver commits a row before it publishes the persisted bit. A checkpoint
// that scans in that window used to insert the same (program_name, code_id)
// again, and the UNIQUE violation rolled back every row in the checkpoint
// batch. The boundary must settle the in-flight saver first, otherwise a kill
// right after the boundary keeps the ordinary rows and loses all Function rows.
func TestCompileUnitBoundaryWaitsForInFlightSaver(t *testing.T) {
	programName := uuid.NewString()
	require.NoError(t, ssadb.EnsureProgramCompiling(programName, Application))
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), programName) })

	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(programName))
	require.NoError(t, err)
	cfg.SetCompileUnitSplit(true)

	prog := NewProgram(cfg, ProgramCacheDBWrite, Application, nil, "", 1)
	t.Cleanup(prog.Cache.CloseWithoutSave)
	builder := prog.GetAndCreateFunctionBuilder("", "gatedFunction")
	builder.NewParam("arg")
	builder.EmitUndefined("body")
	builder.Finish()

	store := prog.Cache.instructions
	originalWriter := store.writer
	require.NotNil(t, originalWriter)
	skeletonIDs := collectFinishedFunctionSkeletonIDs(builder.Function)
	residents := make([]Instruction, 0, len(skeletonIDs))
	for _, id := range skeletonIDs {
		inst, ok := originalWriter.GetResident(id)
		if ok && !utils.IsNil(inst) {
			residents = append(residents, inst)
		}
	}
	require.NotEmpty(t, residents)

	committed := make(chan struct{})
	release := make(chan struct{})
	var commitOnce, releaseOnce sync.Once
	signalCommitted := func() { commitOnce.Do(func() { close(committed) }) }
	releaseSaver := func() { releaseOnce.Do(func() { close(release) }) }

	// The replacement saver reproduces the real window: the transaction is
	// durable, but the persisted bit is still unset while the callback runs.
	writer := dbcache.NewCache[Instruction, *instructionPersistRecord](
		0, 0,
		store.marshalInstructionRecord,
		func(tasks []*instructionPersistRecord) error {
			codes := make([]*ssadb.IrCode, 0, len(tasks))
			for _, task := range tasks {
				if task != nil && task.IrCode != nil {
					codes = append(codes, task.IrCode)
				}
			}
			if err := ssadb.WithIrCodeTransaction(store.db, func(tx *gorm.DB) error {
				return ssadb.InsertIrCodes(tx, codes, 500)
			}); err != nil {
				return err
			}
			signalCommitted()
			<-release
			for _, task := range tasks {
				store.markPersisted(task.CodeID)
			}
			return nil
		},
		dbcache.LoadFunc[Instruction](nil),
	)
	t.Cleanup(func() {
		releaseSaver()
		store.writer = originalWriter
		writer.CloseWithoutSave()
	})
	store.writer = writer
	for _, inst := range residents {
		writer.Set(inst)
	}
	store.queueFinishedFunction(builder.Function)

	writer.MarkDirtyForTest(skeletonIDs, utils.EvictionReasonCapacityReached)
	select {
	case <-committed:
	case <-time.After(10 * time.Second):
		t.Fatal("async saver never committed the declaration rows")
	}

	done := make(chan error, 1)
	go func() { done <- store.checkpointFinishedFunctions(false) }()
	select {
	case err := <-done:
		t.Fatalf("checkpoint returned before the in-flight saver settled: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	releaseSaver()
	require.NoError(t, <-done)

	require.Equal(t, int64(1), countIrCodes(t, programName, builder.Function.GetId()),
		"a racing checkpoint must not insert a second function row")
	require.Equal(t, int64(1), countIrCodes(t, programName, builder.Function.EnterBlock),
		"the whole checkpoint batch must survive the race")

	irProg, err := ssadb.GetProgram(programName, Application)
	require.NoError(t, err)
	require.Equal(t, string(ssadb.CompileStateCompiling), irProg.CompileState)
}

// A root record is marshaled while the row is absent, but a relation expansion
// or a boundary checkpoint can publish the same row before the INSERT runs.
// The save must replay the batch as an upsert instead of failing the compile.
func TestSaveInstructionPersistRecordsRetriesDuplicateInsertAsUpsert(t *testing.T) {
	programName := uuid.NewString()
	require.NoError(t, ssadb.EnsureProgramCompiling(programName, Application))
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), programName) })

	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(programName))
	require.NoError(t, err)
	cfg.SetCompileUnitSplit(true)

	prog := NewProgram(cfg, ProgramCacheDBWrite, Application, nil, "", 1)
	t.Cleanup(prog.Cache.CloseWithoutSave)
	builder := prog.GetAndCreateFunctionBuilder("", "duplicateInsert")
	builder.NewParam("arg")
	builder.EmitUndefined("body")
	builder.Finish()

	store := prog.Cache.instructions
	require.NotNil(t, store.writer)
	record, err := store.marshalInstructionRecord(builder.Function, utils.EvictionReasonCapacityReached)
	require.NoError(t, err)
	require.NotNil(t, record)
	require.False(t, record.UpdateExisting, "the row must look absent when the record is marshaled")

	// Another writer publishes the row before this record reaches the DB.
	require.NoError(t, store.db.Create(record.IrCode).Error)
	require.False(t, store.isPersisted(builder.Function.GetId()))

	require.NoError(t, store.saveInstructionPersistRecordsWithOptions([]*instructionPersistRecord{record}, false))
	require.True(t, store.isPersisted(builder.Function.GetId()))
	require.Equal(t, int64(1), countIrCodes(t, programName, builder.Function.GetId()),
		"the retry must update the existing row, not insert a duplicate")
}

// A record is marshaled as INSERT when the row is absent. If another writer
// commits that row first, the stale INSERT is dropped: the row is already
// durable and must not reach the UNIQUE index. The fallback counter proves the
// conflict was prevented rather than recovered.
func TestSaveInstructionPersistRecordsSkipsAlreadyPersistedRecord(t *testing.T) {
	programName := uuid.NewString()
	require.NoError(t, ssadb.EnsureProgramCompiling(programName, Application))
	t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), programName) })

	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(programName))
	require.NoError(t, err)
	cfg.SetCompileUnitSplit(true)

	prog := NewProgram(cfg, ProgramCacheDBWrite, Application, nil, "", 1)
	t.Cleanup(prog.Cache.CloseWithoutSave)
	builder := prog.GetAndCreateFunctionBuilder("", "staleInsert")
	builder.NewParam("arg")
	builder.EmitUndefined("body")
	builder.Finish()

	store := prog.Cache.instructions
	record, err := store.marshalInstructionRecord(builder.Function, utils.EvictionReasonCapacityReached)
	require.NoError(t, err)
	require.NotNil(t, record)
	require.False(t, record.UpdateExisting, "the row must look absent when the record is marshaled")

	// Another writer commits the row and publishes the persisted bit before
	// this batch acquires the write lock.
	require.NoError(t, store.db.Create(record.IrCode).Error)
	require.True(t, store.markPersisted(builder.Function.GetId()))

	before := store.duplicateInsertRetries.Load()
	require.NoError(t, store.saveInstructionPersistRecordsWithOptions([]*instructionPersistRecord{record}, false))
	require.Equal(t, before, store.duplicateInsertRetries.Load(),
		"a committed row must be skipped, not rejected by the UNIQUE index")
	require.Equal(t, int64(1), countIrCodes(t, programName, builder.Function.GetId()))
}
