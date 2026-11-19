package ssaapi

import (
	"os"
	"runtime"
	"runtime/debug"
	"strings"
)

// Large compiles allocate far more than they keep: the scavenger returns pages
// lazily, so HeapSys reached 24.5GiB while the live heap was 7.6GiB on the
// yaklang self-scan. GC percent alone cannot bound that, because the goal is a
// multiple of the live heap. A soft memory limit makes the collector keep the
// heap near a budget instead of near twice the live set.
const (
	compileMemoryBudgetRatio = 0.60
	compileMemoryBudgetFloor = int64(6) << 30
	compileMemoryBudgetCap   = int64(10) << 30
	compileMemoryReleaseMin  = int64(2) << 30
)

// compileMemoryBudgetBytes derives the heap budget from total system memory.
func compileMemoryBudgetBytes(total int64) int64 {
	if total <= 0 {
		return 0
	}
	budget := int64(float64(total) * compileMemoryBudgetRatio)
	if budget < compileMemoryBudgetFloor {
		budget = compileMemoryBudgetFloor
	}
	if budget > compileMemoryBudgetCap {
		budget = compileMemoryBudgetCap
	}
	if budget >= total {
		// Never hand the collector a budget the machine cannot back.
		budget = total / 2
	}
	return budget
}

// applyCompileMemoryBudget caps the heap for a large project compile and
// returns a restore function. An explicit GOMEMLIMIT wins: operators who set it
// keep full control, and the scan must not silently override it.
func (c *Config) applyCompileMemoryBudget() func() {
	if c == nil || c.GetCompileProjectBytes() < largeProjectByteCap {
		return nil
	}
	if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) != "" {
		log.Infof("[ssa-compile] memory budget left to GOMEMLIMIT")
		return nil
	}
	budget := compileMemoryBudgetBytes(systemMemoryTotalBytes())
	if budget <= 0 {
		return nil
	}
	previous := debug.SetMemoryLimit(budget)
	log.Infof("[ssa-compile] memory budget=%s (previous=%s) for %s of inputs, restore after compile",
		formatFileSize(int(budget)), formatFileSize(int(previous)), formatFileSize(int(c.GetCompileProjectBytes())))
	return func() { debug.SetMemoryLimit(previous) }
}

// releaseCompileIdleMemory returns idle heap pages to the OS once they are
// worth the page faults. It is cheap when the heap is already tight.
func releaseCompileIdleMemory(reason string) {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	if int64(stats.HeapIdle) < compileMemoryReleaseMin {
		return
	}
	before := int64(stats.HeapSys)
	debug.FreeOSMemory()
	runtime.ReadMemStats(&stats)
	log.Infof("[ssa-compile] released idle heap after %s: heap_sys %s -> %s, released %s",
		reason, formatFileSize(int(before)), formatFileSize(int(stats.HeapSys)), formatFileSize(int(stats.HeapReleased)))
}
