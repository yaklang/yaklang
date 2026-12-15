package ssaapi

import (
	"fmt"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// compileBatchCleanup owns the post-build work for one completed batch. It is
// a barrier before the next batch touches shared Program and cache state.
type compileBatchCleanup struct {
	config         *Config
	program        *ssa.Program
	apiProgram     *Program
	batch          compileUnitExecutionBatch
	unitKeys       []string
	structScan     bool
	holdSSAIR      bool
	incremental    bool
	batchIndex     int
	batchCount     int
	buildStarted   time.Time
	loadProgress   func() float64
	reportProgress func(float64, string, ...any)
}

// releaseBuiltBodies spills finished function bodies while the pipeline
// is between waves. The batch barrier still runs the full cleanup.
func (task compileBatchCleanup) releaseBuiltBodies() {
	// Both structural scans and an explicit hold require the whole batch.
	if task.holdSSAIR || task.incremental || task.program == nil || task.program.Cache == nil {
		return
	}
	// Keep finished body scopes until the batch barrier.  Detaching here made
	// the surviving scope set depend on goroutine timing; the barrier below
	// still releases them before the flush.
	task.program.Cache.FlushCompileUnit("batch")
	task.program.Cache.FlushInstructionSaver()
	task.program.ReleasePersistedOrdinaryValues()
	task.program.Cache.FlushAuxSavers()
	task.program.Cache.FlushInstructionSaver()
	task.program.ReleasePersistedOrdinaryValues()
	task.program.ReleaseSettledIndexes()
}

func (task compileBatchCleanup) run() error {
	if task.structScan {
		// Finish entry functions only after every unit body of this batch has
		// been built.  The old path finished before executeCompileUnitBatch
		// when len(batches)==1, which made ssa-compile and code-scan build in
		// different orders.
		if task.batchCount == 1 {
			task.program.Finish()
		}
		index := &structResidentOpcodeIndex{prog: task.program}
		for _, unit := range task.batch.units {
			if unit != nil {
				index.files = append(index.files, unit.Files...)
			}
		}
		for _, unit := range task.batch.units {
			if unit == nil {
				continue
			}
			task.reportProgress(task.loadProgress(), fmt.Sprintf("[struct_scan] package=%s", unit.Key))
			task.config.structScan.scanStructWithOpcodeIndex(task.apiProgram, unit, index)
			if task.config.isStop() {
				return ErrContextCancel
			}
		}
		task.config.structScan.WaitSaves()
	}

	// The cache owns database selection. A batch may hand off persistence only
	// after its unit bodies have finished building.
	if task.program.Cache != nil {
		task.program.Cache.HoldCompileUnitSideEffects(false)
		if task.holdSSAIR && task.incremental {
			task.program.Cache.EnableInstructionSpill()
		}
		// One barrier line per batch. Without it a slow scan cannot be
		// attributed between building, spilling, auxiliary stores and
		// release: the per-batch wall clock alone does not say which step
		// held the compile thread.
		var barrierStart = time.Now()
		stepStart := barrierStart
		step := func() time.Duration {
			d := time.Since(stepStart)
			stepStart = time.Now()
			return d
		}
		// Nil finished body scopes before the flush evicts their blocks.
		// Otherwise the block leaves the resident map while Parameter.block
		// still owns the scope, and the version maps stay until the process ends.
		task.program.DetachFinishedFunctionBodyScopes()
		// Large packages retain the full IR until the structural scan has
		// finished. Reclaim the parse tree, scopes, and query temporaries
		// before they can share the working set with the SQLite write buffers.
		if task.program.Cache.HaveDatabaseBackend() && !task.incremental &&
			(task.program.Cache.CountInstruction() >= 4*defaultFlushCompileUnitThreshold || debug.SetMemoryLimit(-1) <= 4<<30 && hasLargeGoPackage(task.batch.units)) {
			debug.FreeOSMemory()
		}
		if !task.incremental {
			task.program.Cache.FlushCompileUnit(strings.Join(task.unitKeys, ","))
		}
		flushUnit := step()
		task.program.Cache.FlushInstructionSaver()
		flushInst := step()
		// Unlink ordinary scope values as soon as the instruction saver has
		// settled, before FlushAuxSavers can trigger another round of evictions.
		// FlushCompileUnit also evicts finished private BasicBlocks; waiting
		// until after FlushAuxSavers meant those blocks were already gone from
		// the resident map, so their scopes were never visited and stayed
		// reachable through Function.builder.CurrentBlock.
		task.program.ReleasePersistedOrdinaryValues()
		task.program.Cache.FlushAuxSavers()
		// Type/index serialization can reload instructions and enqueue their
		// eviction again; settle those writes before the final scope pass.
		flushAux := step()
		task.program.Cache.FlushInstructionSaver()
		flushInst2 := step()
		task.program.ReleasePersistedOrdinaryValues()
		releaseOrdinary := step()
		task.program.ReleaseSettledIndexes()
		// The offset dedup set only has to catch repeats inside one batch. Its
		// entries are the single largest aux structure left after the flush
		// (465 MB at 3.8M offsets on a yaklang scan), so drop them here.
		task.program.ResetOffsetDedupSet()
		// Offset items whose value and variable were both released keep only
		// their offset key: drop the map entries and rebuild the sorted slice.
		task.program.TrimPersistedOffsetMap()
		// ObjectType.Keys holds live *ConstInst keys that pin a finished batch's
		// blocks, variables and ranges, and the type store keeps every type for
		// the whole compile. Replace them with shared detached constants.
		task.program.DetachObjectTypeKeys()
		// Index dedup keys whose value has left the instruction store are dead
		// weight: the rows are already written and the value cannot be indexed
		// again. Resident values keep their keys so a cross-unit re-resolution
		// does not append a duplicate ir_indices_v1 row.
		task.program.TrimIndexDedupSet()
		// Interned variable ranges key on *MemEditor: keeping them pins every
		// parsed file's editor and one range clone per variable reference. They
		// are only shared while a unit is built, so the barrier drops them.
		task.program.ClearVariableRanges()
		if debug.SetMemoryLimit(-1) <= 4<<30 && hasLargeGoPackage(task.batch.units) {
			debug.FreeOSMemory()
		}
		releaseIndex := step()
		if task.program.Cache.UsesResidentCache() {
			// The next batch and SQLite's final index builds allocate against
			// the same working set. Return idle spans from the completed batch.
			sample := []metrics.Sample{{Name: "/memory/classes/heap/free:bytes"}}
			metrics.Read(sample)
			if sample[0].Value.Uint64() >= 64<<20 {
				debug.FreeOSMemory()
			}
		}
		if task.holdSSAIR && !task.incremental {
			// Restoring capacity and TTL tracking on the entire package
			// would enqueue evictions ahead of the bounded explicit flush.
			task.program.Cache.EnableInstructionSpill()
		}
		// The live heap grows across batches; re-apply the budget so it keeps a
		// GC goal above it instead of pinning next_gc to heap_alloc.
		refreshCompileUnitMemoryLimit()
		task.program.CheckMemoryPressure(task.batchIndex+1, task.batchCount)
		memPressure := step()
		if stats := task.program.Cache.InstructionCacheStats(); true {
			log.Infof("[compile-barrier] batch=%d/%d units=%d flush_unit=%s flush_inst=%s flush_aux=%s flush_inst2=%s release_ordinary=%s release_index=%s mem_pressure=%s total=%s resident=%d saver{%s}",
				task.batchIndex+1, task.batchCount, len(task.batch.units),
				flushUnit, flushInst, flushAux, flushInst2, releaseOrdinary, releaseIndex, memPressure,
				time.Since(barrierStart), stats.ResidentCount, stats.Saver)
		}
	}
	if compileUnitLogEnabled() {
		task.program.ProcessInfof("compile unit batch(%d/%d) build finished units=%s cost=%v",
			task.batchIndex+1, task.batchCount, strings.Join(task.unitKeys, ","), time.Since(task.buildStarted))
	}
	logPhaseHeap(fmt.Sprintf("unit_batch_%03d", task.batchIndex+1))
	return nil
}

// bodyCheckpoint runs between completed top-level bodies of a single
// oversized package. The scheduler must serialize this batch so that no
// other library is active when we inspect scopes and flush settled rows.
func (task compileBatchCleanup) bodyCheckpoint() func() {
	p := task.program
	if !hasLargeGoPackage(task.batch.units) || task.holdSSAIR || task.incremental || task.structScan ||
		p == nil || p.Cache == nil || p.DatabaseKind != ssa.ProgramCacheDBWrite || p.Cache.IsInstructionSpillDisabled() {
		return nil
	}
	last := p.Cache.CountInstruction()
	threshold := max(1, flushCompileUnitThreshold()/3)
	return func() {
		if p.Cache.CountInstruction()-last < threshold {
			return
		}
		p.DetachFinishedFunctionBodyScopes()
		task.releaseBuiltBodies()
		p.ClearVariableRanges()
		p.ResetOffsetDedupSet()
		p.TrimIndexDedupSet()
		// Object type keys are shared with methods whose lazy bodies
		// have not yet run. Preserve the original key identity until the
		// batch barrier, even when the owning field is already persisted.
		p.DetachTemporaryObjectTypeKeys()
		p.TrimPersistedOffsetMap()
		last = p.Cache.CountInstruction()
		debug.FreeOSMemory()
	}
}

func hasLargeGoPackage(units []*CompileUnit) bool {
	for _, u := range units {
		if u != nil && u.Language == ssaconfig.GO && u.Bytes >= 8*defaultCompileUnitBatchMinBytes {
			return true
		}
	}
	return false
}
