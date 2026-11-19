package yakcmds

import (
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils/memorybudget"
)

// A code scan keeps the compiled IR, the rule VM state and the SQLite page
// cache in one process. The runtime sizes its heap from the live set, so a
// scan that allocates 15GiB of short-lived objects can map 26GiB of heap.
// A soft limit bounds that high-water mark.
//
// The limit is a target, not a fact: when the live set itself grows past it,
// the collector can never reach the goal and the process spins in
// gcDrain. The watcher below raises the budget instead of letting the scan
// livelock, so the limit only ever trims headroom above the live set.
const (
	scanProcessMemoryRatio = 0.42
	scanProcessMemoryFloor = int64(8) << 30
	scanProcessMemoryCap   = int64(11) << 30
	scanMemoryWatchEvery   = 15 * time.Second
	scanMemoryRelaxFactor  = 1.25
)

func scanProcessMemoryBudget(total int64) int64 {
	if total <= 0 {
		return 0
	}
	budget := int64(float64(total) * scanProcessMemoryRatio)
	if budget < scanProcessMemoryFloor {
		budget = scanProcessMemoryFloor
	}
	if budget > scanProcessMemoryCap {
		budget = scanProcessMemoryCap
	}
	if budget >= total {
		budget = total / 2
	}
	return budget
}

// applyScanProcessMemoryBudget bounds the scan process heap and keeps the
// bound achievable. An explicit GOMEMLIMIT wins, so an operator keeps control.
func applyScanProcessMemoryBudget(command string) func() {
	if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) != "" {
		log.Infof("[%s] memory budget left to GOMEMLIMIT", command)
		return func() {}
	}
	total := memorybudget.Total()
	budget := scanProcessMemoryBudget(total)
	if budget <= 0 {
		return func() {}
	}
	// The ceiling keeps the relaxation inside the accepted resident budget for
	// a large project; past it the collector is the lesser cost.
	ceiling := int64(14) << 30
	if ceiling <= budget {
		ceiling = budget
	}
	previous := debug.SetMemoryLimit(budget)
	log.Infof("[%s] process memory budget=%dMiB ceiling=%dMiB", command, budget/(1<<20), ceiling/(1<<20))

	stop := make(chan struct{})
	var stopped atomic.Bool
	// debug.SetMemoryLimit returns the previous limit, so reading the current
	// one with SetMemoryLimit(-1) would silently remove it. Track our own.
	var active atomic.Int64
	active.Store(budget)
	var lastNumGC uint32
	go func() {
		ticker := time.NewTicker(scanMemoryWatchEvery)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
			var stats runtime.MemStats
			runtime.ReadMemStats(&stats)
			current := active.Load()
			gcDelta := stats.NumGC - lastNumGC
			lastNumGC = stats.NumGC
			// HeapAlloc counts garbage, so a high value alone is not pressure.
			// Only a collector that keeps running without bringing the heap
			// down says the live set is at the limit; raising it then avoids a
			// gcDrain livelock.
			if int64(stats.HeapAlloc) > current*9/10 && gcDelta >= 8 {
				next := int64(float64(current) * scanMemoryRelaxFactor)
				if next > ceiling {
					next = ceiling
				}
				if next > current {
					debug.SetMemoryLimit(next)
					active.Store(next)
					log.Warnf("[%s] memory budget raised to %dMiB: live heap %dMiB is at the previous limit",
						command, next/(1<<20), stats.HeapAlloc/(1<<20))
				}
			}
		}
	}()
	return func() {
		if stopped.CompareAndSwap(false, true) {
			close(stop)
			debug.SetMemoryLimit(previous)
		}
	}
}
