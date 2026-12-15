package ssaapi

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memorybudget"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Environment knobs for opt-in SSA compile GC overrides. Large-project parsing
// also has an automatic soft memory limit; it must defer to these overrides.
const (
	ssaCompileAdaptiveGCEnv = "YAK_SSA_COMPILE_ADAPTIVE_GC"
	ssaCompileGOGCEnv       = "YAK_SSA_COMPILE_GOGC"
	ssaCompileMemLimitEnv   = "YAK_SSA_COMPILE_MEM_LIMIT"
)

const (
	defaultSSACompileGOGC     = 1000
	defaultSSACompileMemLimit = 680 * 1024 * 1024
	smallTypeScriptHeapBudget = 704 << 20
)

var ssaCompileGCMu sync.Mutex

var compileUnitMemoryLimits struct {
	sync.Mutex
	baseline int64
	active   map[int64]int
}

// constrainCompileUnits scopes the soft Go heap budget to the compile. A
// caller's explicit memory limit takes precedence over the defaults.
func (c *Config) constrainCompileUnits(batches []compileUnitExecutionBatch) func() {
	if c.GetCompileMemory() || compileMemoryLimitBlockedByEnv() ||
		(c.SSACompile != nil && c.SSACompile.MemoryLimit > 0) {
		return nil
	}
	var budget int64
	if size := c.GetCompileProjectBytes(); size > 0 && size <= 2<<20 {
		switch c.GetLanguage() {
		case ssaconfig.C:
			budget = 324 << 20
		case ssaconfig.CSHARP:
			budget = 240 << 20
		case ssaconfig.TS:
			budget = smallTypeScriptHeapBudget
		}
	}
	for _, batch := range batches {
		if batch.files > defaultCompileUnitBatchMaxFiles {
			budget = 3328 << 20
			break
		}
	}
	if budget == 0 {
		return nil
	}
	compileUnitMemoryLimits.Lock()
	if len(compileUnitMemoryLimits.active) == 0 {
		compileUnitMemoryLimits.baseline = debug.SetMemoryLimit(-1)
		compileUnitMemoryLimits.active = make(map[int64]int)
	}
	compileUnitMemoryLimits.active[budget]++
	updateCompileUnitMemoryLimit()
	compileUnitMemoryLimits.Unlock()
	return func() {
		compileUnitMemoryLimits.Lock()
		defer compileUnitMemoryLimits.Unlock()
		compileUnitMemoryLimits.active[budget]--
		if compileUnitMemoryLimits.active[budget] == 0 {
			delete(compileUnitMemoryLimits.active, budget)
		}
		updateCompileUnitMemoryLimit()
	}
}

// MemoryLimitFloor raises a heap cap so the collector keeps room above the live
// heap. A cap at or below live makes the runtime mark the whole heap
// back-to-back (goal/live ~1.0, roughly one core per live GiB): a 1.9GB Java
// tree measured 93% of 20 cores in gcDrain and review stalled at 63%. A cap
// above that floor is returned unchanged, as is an unset limit.
func MemoryLimitFloor(capBytes int64) int64 {
	if capBytes <= 0 || capBytes == math.MaxInt64 {
		return capBytes
	}
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	if floor := int64(stats.HeapAlloc) * 2; floor > capBytes {
		return floor
	}
	return capBytes
}

// largeProjectHeapLimit records the budget the large-project path resolved for
// this process. limitLocalSQLiteCompileHeap registers its 2304MiB SQLite budget
// while the heap is still ~34MiB, and updateCompileUnitMemoryLimit keeps the
// smallest active budget: the large-project limit then never applied, next_gc
// stayed equal to heap_alloc for all 22 batches and gcDrain took 94% of CPU.
// Recording the large-project budget here lets the refresh below promote it.
var largeProjectHeapLimit atomic.Int64

// setLargeProjectHeapLimit records the unified large-project budget and applies
// it through the ordinary compile-unit path, so the process keeps one limit
// source (compile_memory_limit) and one place that logs it.
func setLargeProjectHeapLimit(limit int64) {
	if limit <= 0 {
		return
	}
	compileUnitMemoryLimits.Lock()
	defer compileUnitMemoryLimits.Unlock()
	largeProjectHeapLimit.Store(limit)
	updateCompileUnitMemoryLimit()
}

// refreshCompileUnitMemoryLimit re-applies the limit between batches. The live
// heap grows across batches, and MemoryLimitFloor must see the new size so the
// budget never sits on top of it.
func refreshCompileUnitMemoryLimit() {
	if largeProjectHeapLimit.Load() > 0 {
		compileUnitMemoryLimits.Lock()
		defer compileUnitMemoryLimits.Unlock()
		updateCompileUnitMemoryLimit()
	}
}

// Caller holds compileUnitMemoryLimits. Both active budgets and the SQLite
// user count can change as another project starts or finishes compiling.
func updateCompileUnitMemoryLimit() {
	var largest int64
	for budget := range compileUnitMemoryLimits.active {
		if budget > largest {
			largest = budget
		}
	}
	limit := compileUnitMemoryLimits.baseline
	if largest > 0 && largest < limit {
		limit = largest
	}
	if localSQLiteCompileHeap.users == 1 && len(compileUnitMemoryLimits.active) == 2 &&
		compileUnitMemoryLimits.active[smallTypeScriptHeapBudget] == 1 {
		// The outer SQLite budget is a fallback. A small TypeScript compile
		// needs room for SQLite's page caches even at the peak of IR encoding.
		limit = min(limit, smallTypeScriptHeapBudget)
	}
	if large := largeProjectHeapLimit.Load(); large > 0 && limit < large {
		// The large-project budget outranks the per-unit SQLite budget.
		limit = large
	}
	// A scan holds a multi-GB live IR heap while a compile unit runs, so a
	// fixed budget would pin the GC goal to that live set. Keep the budget as
	// a floor and let the live heap raise it.
	debug.SetMemoryLimit(MemoryLimitFloor(limit))
}

// Automatic large-project tuning must not replace an explicit environment or
// adaptive compile policy. In particular adaptive GC installs its limit before
// GetFileHandler runs; replacing it with 80% of host RAM defeats that policy.
func compileMemoryLimitBlockedByEnv() bool {
	return strings.TrimSpace(os.Getenv("GOMEMLIMIT")) != "" ||
		strings.TrimSpace(os.Getenv(ssaCompileMemLimitEnv)) != "" ||
		envFlagEnabled(ssaCompileAdaptiveGCEnv)
}

func automaticSSACompileMemoryLimit(totalMemory int64) (int64, bool) {
	if totalMemory <= 0 || compileMemoryLimitBlockedByEnv() {
		return 0, false
	}
	return memorybudget.UsableFrom(totalMemory), true
}

func (c *Config) resolveCompileMemoryLimit(totalMemory int64) (int64, bool) {
	if compileMemoryLimitBlockedByEnv() {
		return 0, false
	}
	if c != nil && c.Config != nil && c.SSACompile != nil && c.SSACompile.MemoryLimit > 0 {
		return c.SSACompile.MemoryLimit, true
	}
	if totalMemory <= 0 {
		return 0, false
	}
	return memorybudget.UsableFrom(totalMemory), true
}

// startSSACompileCPUProfile starts a CPU profile when YAK_SSA_CPU_PROFILE is
// set to a writable path; otherwise it is a no-op. The returned func stops and
// closes the profile and must be deferred by the caller.
func startSSACompileCPUProfile() func() {
	target := strings.TrimSpace(os.Getenv("YAK_SSA_CPU_PROFILE"))
	if target == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "[ssa.cpu] profile mkdir failed %s: %v\n", filepath.Dir(target), err)
		return nil
	}
	f, err := os.Create(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[ssa.cpu] profile create failed %s: %v\n", target, err)
		return nil
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		fmt.Fprintf(os.Stderr, "[ssa.cpu] profile start failed %s: %v\n", target, err)
		_ = f.Close()
		return nil
	}
	fmt.Fprintf(os.Stderr, "[ssa.cpu] profile started %s\n", target)
	return func() {
		pprof.StopCPUProfile()
		if err := f.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "[ssa.cpu] profile close failed %s: %v\n", target, err)
			return
		}
		fmt.Fprintf(os.Stderr, "[ssa.cpu] profile saved %s\n", target)
	}
}

// startSSACompileAdaptiveGC applies compile-time GC percent / soft memory limit
// tuning when explicitly requested. It is a no-op unless YAK_SSA_COMPILE_ADAPTIVE_GC
// is enabled or one of YAK_SSA_COMPILE_GOGC / YAK_SSA_COMPILE_MEM_LIMIT is set.
func startSSACompileAdaptiveGC(logf func(string, ...any)) func() {
	if raw := strings.TrimSpace(os.Getenv(ssaCompileAdaptiveGCEnv)); raw != "" && !envFlagEnabled(ssaCompileAdaptiveGCEnv) {
		return nil
	}

	adaptiveEnabled := envFlagEnabled(ssaCompileAdaptiveGCEnv)
	gcPercent, setGC := ssaCompileGCPercent()
	memLimit, setMemLimit := ssaCompileMemoryLimit()
	if adaptiveEnabled {
		if !setGC && strings.TrimSpace(os.Getenv("GOGC")) == "" {
			gcPercent, setGC = defaultSSACompileGOGC, true
		}
		if !setMemLimit && strings.TrimSpace(os.Getenv("GOMEMLIMIT")) == "" {
			memLimit, setMemLimit = defaultSSACompileMemLimit, true
		}
	}
	if !setGC && !setMemLimit {
		return nil
	}

	ssaCompileGCMu.Lock()
	var oldGC int
	var oldMemLimit int64
	if setGC {
		oldGC = debug.SetGCPercent(gcPercent)
	}
	if setMemLimit {
		oldMemLimit = debug.SetMemoryLimit(memLimit)
	}
	if logf != nil {
		logf("ssa compile adaptive GC enabled gogc=%s mem_limit=%s", gcPolicyValue(setGC, gcPercent), gcPolicyBytesValue(setMemLimit, memLimit))
	}
	return func() {
		if setMemLimit {
			debug.SetMemoryLimit(oldMemLimit)
		}
		if setGC {
			debug.SetGCPercent(oldGC)
		}
		ssaCompileGCMu.Unlock()
	}
}

func ssaCompileGCPercent() (int, bool) {
	if raw := strings.TrimSpace(os.Getenv(ssaCompileGOGCEnv)); raw != "" {
		switch strings.ToLower(raw) {
		case "0", "false", "no", "off", "disable", "disabled":
			return 0, false
		default:
			if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
				return v, true
			}
		}
	}
	if strings.TrimSpace(os.Getenv("GOGC")) != "" {
		return 0, false
	}
	return defaultSSACompileGOGC, false
}

func ssaCompileMemoryLimit() (int64, bool) {
	if raw := strings.TrimSpace(os.Getenv(ssaCompileMemLimitEnv)); raw != "" {
		switch strings.ToLower(raw) {
		case "0", "false", "no", "off", "disable", "disabled":
			return 0, false
		default:
			if v, err := utils.ToBytes(raw); err == nil && v > 0 {
				return int64(v), true
			}
			if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
				return v, true
			}
		}
	}
	if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) != "" {
		return 0, false
	}
	return defaultSSACompileMemLimit, false
}

func gcPolicyValue(enabled bool, value int) string {
	if !enabled {
		return "unchanged"
	}
	return strconv.Itoa(value)
}

func gcPolicyBytesValue(enabled bool, value int64) string {
	if !enabled {
		return "unchanged"
	}
	return utils.ByteSize(uint64(value))
}
