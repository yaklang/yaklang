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
// findings already produced are kept and the rule is counted as partial, not
// as a complete success.
var errScanMemoryPressure = errors.New("scan memory pressure limit exceeded")

const (
	defaultScanMemoryGuardInterval  = 500 * time.Millisecond
	defaultScanEmergencyCooldown    = time.Second
	defaultScanEscalationGrace      = 2 * time.Second
	defaultScanReclaimCooldown      = 10 * time.Second
	defaultScanPredictionWindow     = 10 * time.Second
	defaultScanMinGrowthBytesPerSec = 128 << 20
	defaultScanCriticalSamples      = 2
)

type guardedScanRule struct {
	id         uint64
	cancel     context.CancelCauseFunc
	rule       string
	target     string
	canceledAt time.Time
}

// scanMemoryGuard samples Go managed memory plus the cgroup v2 working set
// while a scan is running.
//
// Thresholds are based on the real cgroup/host memory total, not the previous
// Go-only soft-limit percentage: warning is 75% of the total and critical is
// 90%, leaving a real OOM margin. A rapid growth rate that would cross the
// critical mark within predictionWindow also counts as critical. Critical must
// be observed for consecutive samples before cancelling, so a normal steady
// peak near a threshold does not turn a complete rule into partial results.
//
// On the first confirmed critical period the oldest active rule is cancelled
// but stays tracked. If memory stays critical after the escalation grace and
// the rule has not exited, the guard escalates: it cancels every remaining
// active rule and asks the scan to stop admitting more work.
type scanMemoryGuard struct {
	interval        time.Duration
	warning         uint64
	critical        uint64
	criticalSamples int

	sampler func() uint64
	reclaim func()
	now     func() time.Time

	emergencyCooldown    time.Duration
	escalationGrace      time.Duration
	reclaimCooldown      time.Duration
	predictionWindow     time.Duration
	minGrowthBytesPerSec float64

	mu               sync.Mutex
	active           map[uint64]*guardedScanRule
	nextID           uint64
	lastEmergency    time.Time
	lastReclaim      time.Time
	firstCancelAt    time.Time
	lastSampleAt     time.Time
	lastSampleBytes  uint64
	haveSample       bool
	haveGrowth       bool
	growthRate       float64
	criticalStreak   int
	emergencyCancels int
	warningReclaims  int
	escalations      int
	escalated        bool
	onEscalate       func()
	started          bool
	stopped          bool
	stopCh           chan struct{}
	doneCh           chan struct{}
}

// scanMemoryGuardFactory lets tests inject a deterministic sampler while the
// scan scheduler still runs through the production guard lifecycle.
var scanMemoryGuardFactory = newScanMemoryGuard

func newScanMemoryGuard() *scanMemoryGuard {
	total := memorybudget.Total()
	if total <= 0 {
		return nil
	}
	warning := total / 4 * 3
	critical := total - total/10
	if warning <= 0 || critical <= warning {
		return nil
	}
	return &scanMemoryGuard{
		interval:             defaultScanMemoryGuardInterval,
		warning:              uint64(warning),
		critical:             uint64(critical),
		criticalSamples:      defaultScanCriticalSamples,
		sampler:              readScanMemoryUsage,
		reclaim:              reclaimScanCaches,
		now:                  time.Now,
		emergencyCooldown:    defaultScanEmergencyCooldown,
		escalationGrace:      defaultScanEscalationGrace,
		reclaimCooldown:      defaultScanReclaimCooldown,
		predictionWindow:     defaultScanPredictionWindow,
		minGrowthBytesPerSec: float64(defaultScanMinGrowthBytesPerSec),
		active:               make(map[uint64]*guardedScanRule),
		stopCh:               make(chan struct{}),
		doneCh:               make(chan struct{}),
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

func readScanMemoryUsage() uint64 {
	observed := readManagedMemoryBytes()
	if ws := memorybudget.WorkingSet(); ws > 0 && uint64(ws) > observed {
		observed = uint64(ws)
	}
	return observed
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
	// Check escalation under the same lock that registers active rules. If
	// escalation committed first, this rule must be cancelled immediately
	// instead of joining active after the guard's one-shot cancel scan.
	if g.escalated {
		g.mu.Unlock()
		cancel(errScanMemoryPressure)
		return func() {}
	}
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

// Escalated reports that the guard exhausted per-rule cancellation and asked
// the scan to stop. The scan loop stops admitting new work and lets active
// rules finish through their partial-result paths.
func (g *scanMemoryGuard) Escalated() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.escalated
}

func (g *scanMemoryGuard) check(now time.Time) {
	if g == nil || g.sampler == nil {
		return
	}
	observed := g.sampler()

	type cancelAction struct {
		cancel context.CancelCauseFunc
		target string
		rule   string
	}
	var toCancel []cancelAction
	var doReclaim, doEscalate bool
	var escalateReason string
	var onEscalate func()

	g.mu.Lock()
	// Update smoothed growth rate (bytes/sec) from the previous sample.
	if !g.haveSample {
		g.haveSample = true
		g.lastSampleAt = now
		g.lastSampleBytes = observed
	} else if now.After(g.lastSampleAt) {
		dt := now.Sub(g.lastSampleAt).Seconds()
		if dt > 0 {
			delta := float64(observed) - float64(g.lastSampleBytes)
			if delta < 0 {
				delta = 0
			}
			instant := delta / dt
			if !g.haveGrowth {
				g.growthRate = instant
				g.haveGrowth = true
			} else {
				g.growthRate = 0.5*g.growthRate + 0.5*instant
			}
		}
		g.lastSampleAt = now
		g.lastSampleBytes = observed
	}

	overWarning := observed >= g.warning
	overCritical := observed >= g.critical
	predictedCritical := overWarning &&
		g.minGrowthBytesPerSec > 0 &&
		g.growthRate >= g.minGrowthBytesPerSec &&
		float64(observed)+g.growthRate*g.predictionWindow.Seconds() >= float64(g.critical)
	if overCritical || predictedCritical {
		g.criticalStreak++
	} else {
		g.criticalStreak = 0
		if !overWarning {
			// Memory returned below the warning mark; a future episode starts
			// its escalation grace fresh.
			g.firstCancelAt = time.Time{}
		}
	}

	if overWarning && (g.lastReclaim.IsZero() || now.Sub(g.lastReclaim) >= g.reclaimCooldown) {
		g.lastReclaim = now
		g.warningReclaims++
		doReclaim = true
	}

	if g.criticalStreak >= g.criticalSamples && !g.escalated {
		if g.firstCancelAt.IsZero() {
			if g.lastEmergency.IsZero() || now.Sub(g.lastEmergency) >= g.emergencyCooldown {
				var victim *guardedScanRule
				for _, candidate := range g.active {
					if !candidate.canceledAt.IsZero() {
						continue
					}
					if victim == nil || candidate.id < victim.id {
						victim = candidate
					}
				}
				if victim != nil {
					victim.canceledAt = now
					g.lastEmergency = now
					g.firstCancelAt = now
					g.emergencyCancels++
					toCancel = append(toCancel, cancelAction{cancel: victim.cancel, target: victim.target, rule: victim.rule})
				}
			}
		} else if now.Sub(g.firstCancelAt) >= g.escalationGrace &&
			(g.lastEmergency.IsZero() || now.Sub(g.lastEmergency) >= g.emergencyCooldown) {
			// The per-rule cancel did not relieve memory within the grace
			// period. Escalate to cancelling every active rule and stopping
			// admission instead of waiting for the cgroup OOM killer.
			for _, victim := range g.active {
				if !victim.canceledAt.IsZero() {
					continue
				}
				victim.canceledAt = now
				g.emergencyCancels++
				toCancel = append(toCancel, cancelAction{cancel: victim.cancel, target: victim.target, rule: victim.rule})
			}
			g.lastEmergency = now
			g.escalated = true
			g.escalations++
			doEscalate = true
			escalateReason = "memory remained critical after per-rule cancel"
			onEscalate = g.onEscalate
		}
	}
	g.mu.Unlock()

	if doReclaim && g.reclaim != nil {
		log.Warnf("[ssa-memory] managed=%s >= warning=%s; reclaiming idle heap and recomputable caches",
			utils.ByteSize(observed), utils.ByteSize(g.warning))
		g.reclaim()
	}
	for _, action := range toCancel {
		log.Warnf("[ssa-memory] cancel rule program=%q rule=%q observed=%s critical=%s escalated=%t",
			action.target, action.rule, utils.ByteSize(observed), utils.ByteSize(g.critical), doEscalate)
		action.cancel(errScanMemoryPressure)
	}
	if doEscalate {
		log.Warnf("[ssa-memory] escalated: cancelling remaining rules and stopping scan admission (%s)", escalateReason)
		if onEscalate != nil {
			onEscalate()
		}
	}
}

func (g *scanMemoryGuard) stats() (emergencyCancels, warningReclaims, escalations int) {
	if g == nil {
		return 0, 0, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.emergencyCancels, g.warningReclaims, g.escalations
}
