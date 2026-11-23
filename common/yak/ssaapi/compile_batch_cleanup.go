package ssaapi

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	yaklog "github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// compileBatchCleanup owns the post-build work for one completed batch. It is
// a barrier before the next batch touches shared Program and cache state.
type compileBatchCleanup struct {
	config       *Config
	program      *ssa.Program
	apiProgram   *Program
	batch        compileUnitExecutionBatch
	unitKeys     []string
	structScan   bool
	incremental  bool
	batchIndex   int
	batchCount   int
	buildStarted time.Time
	// probe records the tail from the last body build to this barrier. nil
	// unless YAK_SSA_WINDOW_PROBE=1.
	probe *compileWindowProbe
	// batchStart is when this batch began (pre-handler), used for the wall clock.
	batchStart     time.Time
	timing         *batchTiming
	loadProgress   func() float64
	reportProgress func(float64, string, ...any)
}

// releaseBuiltBodies spills finished function bodies while the pipeline
// is between waves. The batch barrier still runs the full cleanup.
func (task compileBatchCleanup) releaseBuiltBodies() {
	if task.incremental || task.program == nil || task.program.Cache == nil {
		return
	}
	task.program.DetachFinishedFunctionBodyScopes()
	task.program.Cache.FlushCompileUnit("scc")
	task.program.Cache.FlushInstructionSaver()
	task.program.ReleasePersistedOrdinaryValues()
	task.program.Cache.FlushAuxSavers()
	task.program.Cache.FlushInstructionSaver()
	task.program.ReleasePersistedOrdinaryValues()
	task.program.ReleaseSettledIndexes()
}

// releaseMemberTablesEnabled keeps the member-table release opt-in until the
// analysis gate proves it does not change results: GetAllVariables rebuilds
// from ir_offsets, which is more expensive than the resident map.
func releaseMemberTablesEnabled() bool {
	return strings.TrimSpace(os.Getenv("YAK_SSA_RELEASE_MEMBERS")) == "1"
}

func (task compileBatchCleanup) run() error {
	task.probe.Mark("cleanup-enter")
	if task.structScan {
		if err := task.config.structScan.scanStructUnits(task.apiProgram, task.batch.units,
			task.config.GetCompileConcurrency(), func(unit *ssa.CompileUnit) {
				task.reportProgress(task.loadProgress(), fmt.Sprintf("[struct_scan] package=%s", unit.Key))
			}); err != nil {
			return err
		}
		if task.program.Cache != nil {
			task.program.Cache.EnableInstructionSpill()
		}
	}

	// The cache owns database selection. A batch may hand off persistence only
	// after its unit bodies have finished building.
	if task.program.Cache != nil {
		// One barrier line per batch. Without it a slow scan cannot be
		// attributed between building, spilling, auxiliary stores and
		// release: the per-batch wall clock alone does not say which step
		// held the compile thread.
		task.probe.Finish("pre_flush")
		sampleBatchMemory(task, "pre_flush")
		var barrierStart = time.Now()
		stepStart := barrierStart
		step := func() time.Duration {
			d := time.Since(stepStart)
			stepStart = time.Now()
			return d
		}
		timing := task.timing
		// Nil finished body scopes before the flush evicts their blocks.
		// Otherwise the block leaves the resident map while Parameter.block
		// still owns the scope, and the version maps stay until the process ends.
		sealStart := time.Now()
		if sealedUnits := task.program.SealCompileUnits(task.unitKeys); sealedUnits > 0 {
			log.Infof("[ssa-release] batch=%d/%d sealed_functions=%d units=%d", task.batchIndex+1, task.batchCount, sealedUnits, len(task.unitKeys))
			timing.addSealFunctions(time.Since(sealStart), sealedUnits)
		} else {
			timing.addSealFunctions(time.Since(sealStart), 0)
		}
		if task.config != nil && task.config.unitCompletion != nil {
			sealLibStart := time.Now()
			if sealedPrograms := task.config.unitCompletion.complete(task.unitKeys); sealedPrograms > 0 {
				log.Infof("[ssa-release] batch=%d/%d sealed_programs=%d", task.batchIndex+1, task.batchCount, sealedPrograms)
			}
			if timing != nil {
				timing.SealPrograms = time.Since(sealLibStart).Seconds()
				timing.SealedPrograms = int64(task.config.unitCompletion.sealed)
			}
		}
		// The grammar tables are a cache, not IR. Drop the states this batch's
		// parser learned before the flush measures the batch: a serial Go
		// pre-handler otherwise keeps every prediction state of every batch in
		// one worker cache until the compile ends.
		if task.config != nil {
			parseStart := time.Now()
			released := task.config.ReleaseParseCaches()
			if timing != nil {
				timing.ParseRelease = time.Since(parseStart).Seconds()
				timing.ParseCaches = int64(released)
			}
			if released > 0 {
				log.Infof("[ssa-release] batch=%d/%d parse_caches=%d", task.batchIndex+1, task.batchCount, released)
			}
		}
		detachStart := time.Now()
		task.program.DetachFinishedFunctionBodyScopes()
		if timing != nil {
			timing.Detach = time.Since(detachStart).Seconds()
		}
		// The units of this batch are fully built, so no later batch can emit
		// into their functions. Sealing lets the store evict their persisted
		// parameters and parameter members instead of pinning them until the
		// program closes. Go package functions never reach finished during the
		// compile, and on the yaklang self-scan those boundary values are 91%
		// of the live instruction heap.
		if !task.incremental {
			task.program.Cache.FlushCompileUnit(strings.Join(task.unitKeys, ","))
		}
		flushUnit := step()
		task.program.Cache.FlushInstructionSaver()
		flushInst := step() // Unlink ordinary scope values as soon as the instruction saver has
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
		task.program.ReleasePersistedTypes()
		task.program.ReleasePersistedOrdinaryValues()
		releaseOrdinary := step()
		// Version history of finished units is unreadable after this batch:
		// keep the newest version per name, drop older ones and persisted
		// values. Package containers stay, but only as name -> id.
		task.program.PruneFinishedScopeVersions()
		step() // prune time is folded into the next barrier sample
		if os.Getenv("YAK_SSA_VALUE_CENSUS") == "1" {
			yaklog.Infof("[ssa-census] batch=%d/%d %s", task.batchIndex+1, task.batchCount,
				task.program.CountValueOwners().String())
		}
		if releaseMemberTablesEnabled() {
			if released := task.program.ReleaseFinishedMemberTables(); released > 0 {
				log.Infof("[ssa-release] batch=%d/%d member_tables=%d", task.batchIndex+1, task.batchCount, released)
			}
		}
		task.program.ReleaseSettledIndexes()
		releaseIndex := step()
		sampleBatchMemory(task, "post_flush")
		var gcCost, freeOSCost time.Duration
		if batchMemGCEnabled() {
			gcStart := time.Now()
			runtime.GC()
			gcCost = time.Since(gcStart)
			sampleBatchMemory(task, "post_gc")
		}
		// Return the freed pages to the OS. Go keeps released heap mapped, so a
		// flat RSS after a batch does not mean the objects are still live.
		if batchFreeOSEnabled() {
			freeStart := time.Now()
			debug.FreeOSMemory()
			freeOSCost = time.Since(freeStart)
			sampleBatchMemory(task, "post_free_os")
		}
		task.program.CheckMemoryPressure(task.batchIndex+1, task.batchCount)
		memPressure := step()
		if timing != nil {
			timing.FlushUnit = flushUnit.Seconds()
			timing.FlushInst = flushInst.Seconds()
			timing.FlushAux = flushAux.Seconds()
			timing.FlushInst2 = flushInst2.Seconds()
			timing.ReleaseOrd = releaseOrdinary.Seconds()
			timing.ReleaseIndex = releaseIndex.Seconds()
			timing.GC = gcCost.Seconds()
			timing.FreeOS = freeOSCost.Seconds()
			timing.Pressure = memPressure.Seconds()
			timing.Barrier = time.Since(barrierStart).Seconds()
			task.program.LogMemberDupStats(fmt.Sprintf("batch=%d/%d", task.batchIndex+1, task.batchCount))
		}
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
	if timing := task.timing; timing != nil && !task.batchStart.IsZero() {
		timing.Wall = time.Since(task.batchStart).Seconds()
		timing.emit()
	}
	return nil
}
