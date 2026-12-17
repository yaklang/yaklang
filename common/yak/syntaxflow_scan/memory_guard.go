package syntaxflow_scan

import (
	"context"
	"errors"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memorybudget"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

// errScanMemoryPressure is the cancellation cause attached to a rule context
// when the runtime memory guard has to stop that rule to protect the process
// from being OOM-killed. The scan treats it like a per-rule budget bail: the
// findings already produced are kept and the rule is counted as successful but
// partial.
var errScanMemoryPressure = errors.New("scan memory pressure limit exceeded")

const (
	defaultScanMemoryGuardInterval = 500 * time.Millisecond
	defaultScanEmergencyCooldown   = time.Second
	defaultScanReclaimCooldown     = 10 * time.Second
)

type guardedScanRule struct {
	id     uint64
	cancel context.CancelCauseFunc
	rule   string
	target string
}

// scanMemoryGuard samples live Go managed memory while a scan is running.
//
// It is the runtime feedback layer that replaces static "lines / IR / rule
// title → worker count" budgeting:
//
//   - At the soft (warning) threshold it returns idle heap pages and drops
//     recomputable include results, throttled to one reclaim per cooldown.
//   - At the hard (critical) threshold it cancels the oldest active rule with
//     errScanMemoryPressure, one victim per cooldown. The rule keeps its
//     already-produced findings (the existing per-rule partial-result path)
//     and the remaining queued rules continue.
//
// Cancelling a rule is a backstop, not a correctness boundary: without it the
// cgroup kills the whole process and no rule result survives.
type scanMemoryGuard struct {
	interval time.Duration
	warning  uint64
	critical uint64

	sampler func() uint64
	reclaim func()
	now     func() time.Time

	emergencyCooldown time.Duration
	reclaimCooldown   time.Duration

	mu               sync.Mutex
	active           map[uint64]*guardedScanRule
	nextID           uint64
	lastEmergency    time.Time
	lastReclaim      time.Time
	emergencyCancels int
	warningReclaims  int
	started          bool
	stopped          bool
	stopCh           chan struct{}
	doneCh           chan struct{}
}

func newScanMemoryGuard() *scanMemoryGuard {
	total := memorybudget.Total()
	if total <= 0 {
		return nil
	}
	warning, critical := memorybudget.PressureThresholds(total, debug.SetMemoryLimit(-1))
	if warning <= 0 || critical <= warning {
		return nil
	}
	return &scanMemoryGuard{
		interval:          defaultScanMemoryGuardInterval,
		warning:           uint64(warning),
		critical:          uint64(critical),
		sampler:           readManagedMemoryBytes,
		reclaim:           reclaimScanCaches,
		now:               time.Now,
		emergencyCooldown: defaultScanEmergencyCooldown,
		reclaimCooldown:   defaultScanReclaimCooldown,
		active:            make(map[uint64]*guardedScanRule),
		stopCh:            make(chan struct{}),
		doneCh:            make(chan struct{}),
	}
}

func readManagedMemoryBytes() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if m.Sys <= m.HeapReleased {
		return 0
	}
	return m.Sys - m.HeapReleased
}

func reclaimScanCaches() {
	// Include results are pure recomputable caches; dropping them under
	// pressure avoids retaining Value graphs that a later rule can rebuild.
	ssaapi.PurgeSFIncludeCache()
	debug.FreeOSMemory()
}

func (g *scanMemoryGuard) Start() {
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.started || g.stopped {
		g.mu.Unlock()
		return
	}
	g.started = true
	g.mu.Unlock()
	go g.loop()
}

func (g *scanMemoryGuard) Stop() {
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		return
	}
	g.stopped = true
	started := g.started
	g.mu.Unlock()
	close(g.stopCh)
	if started {
		<-g.doneCh
	}
}

func (g *scanMemoryGuard) loop() {
	defer close(g.doneCh)
	ticker := time.NewTicker(g.interval)
	defer ticker.Stop()
	for {
		select {
		case <-g.stopCh:
			return
		case <-ticker.C:
			g.check(g.now())
		}
	}
}

// Track registers a running rule so the guard can cancel it on memory
// pressure. The returned function must be called when the rule finishes.
func (g *scanMemoryGuard) Track(cancel context.CancelCauseFunc, target, rule string) func() {
	if g == nil || cancel == nil {
		return func() {}
	}
	g.mu.Lock()
	g.nextID++
	id := g.nextID
	if g.active == nil {
		g.active = make(map[uint64]*guardedScanRule)
	}
	g.active[id] = &guardedScanRule{id: id, cancel: cancel, rule: rule, target: target}
	g.mu.Unlock()
	return func() {
		g.mu.Lock()
		delete(g.active, id)
		g.mu.Unlock()
	}
}

func (g *scanMemoryGuard) check(now time.Time) {
	if g == nil || g.sampler == nil {
		return
	}
	managed := g.sampler()
	if g.critical > 0 && managed >= g.critical {
		var victim *guardedScanRule
		var doReclaim bool
		g.mu.Lock()
		if now.Sub(g.lastEmergency) >= g.emergencyCooldown || g.lastEmergency.IsZero() {
			// Oldest active rule is the most likely owner of the accumulated
			// working set. Cancel one per cooldown so a single fast spike does
			// not abort every concurrent rule at once.
			for _, candidate := range g.active {
				if victim == nil || candidate.id < victim.id {
					victim = candidate
				}
			}
			if victim != nil {
				delete(g.active, victim.id)
				g.lastEmergency = now
				g.emergencyCancels++
			}
		}
		if now.Sub(g.lastReclaim) >= g.reclaimCooldown || g.lastReclaim.IsZero() {
			g.lastReclaim = now
			doReclaim = true
		}
		g.mu.Unlock()

		if victim != nil {
			log.Warnf("[ssa-memory] managed=%s >= critical=%s; interrupting program=%q rule=%q",
				utils.ByteSize(managed), utils.ByteSize(g.critical), victim.target, victim.rule)
			victim.cancel(errScanMemoryPressure)
		}
		if doReclaim && g.reclaim != nil {
			g.reclaim()
		}
		return
	}
	if g.warning > 0 && managed >= g.warning {
		g.mu.Lock()
		doReclaim := now.Sub(g.lastReclaim) >= g.reclaimCooldown || g.lastReclaim.IsZero()
		if doReclaim {
			g.lastReclaim = now
			g.warningReclaims++
		}
		g.mu.Unlock()
		if doReclaim {
			log.Warnf("[ssa-memory] managed=%s >= warning=%s; reclaiming idle heap and recomputable caches",
				utils.ByteSize(managed), utils.ByteSize(g.warning))
			if g.reclaim != nil {
				g.reclaim()
			}
		}
	}
}

func (g *scanMemoryGuard) stats() (emergencyCancels, warningReclaims int) {
	if g == nil {
		return 0, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.emergencyCancels, g.warningReclaims
}
