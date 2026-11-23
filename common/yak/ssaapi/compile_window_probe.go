package ssaapi

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// compileWindowProbe records the batch tail that runs between the last
// per-unit body build and the batch barrier.
//
// Neither existing sampler covers that tail. The batch sampler writes one line
// per stage, so when the guard stops the process inside the tail the batch's
// pre_flush line is never written (measured on yak-ur2: f3 finished 331/331 at
// t=244 s, the barrier never started, and RSS grew 6.9 -> 15.3 GiB while
// objects grew 36M -> 114M). The 100 ms ticker shows the growth but not its
// cause, and the heap profiles taken at that time are dominated by the
// instructions the window itself produces.
//
// The probe therefore samples this window on its own 2 s clock, writes a heap
// profile every 30 s under --debug, and runs exactly one GC so that a live
// object graph can be told apart from uncollected garbage.
//
// Opt-in: YAK_SSA_WINDOW_PROBE=1. Without it every method is a no-op.
type compileWindowProbe struct {
	label string
	dir   string
	start time.Time
	prog  *ssa.Program

	mu       sync.Mutex
	files    *os.File
	stopCh   chan struct{}
	wg       sync.WaitGroup
	stopOnce sync.Once
	gcDone   bool
	profiles int
	startUse uint64
}

const (
	windowProbeTick    = 2 * time.Second
	windowProbeProfile = 30 * time.Second
	// windowProbeGCDeadline bounds the wait for the single GC observation. The
	// GC normally fires on growth (windowProbeGCGrowth), because the answer
	// matters where the heap is large, not five seconds into an empty window.
	windowProbeGCDeadline = 90 * time.Second
	// windowProbeGCGrowth is the heap growth that makes the GC observation
	// worth its pause.
	windowProbeGCGrowth = 2 << 30
)

// windowProbeInterval resolves one probe interval, keeping the production
// constants unless a test overrides them. Only the ticker needs the knob: a
// test would otherwise wait 30 s for a heap shot.
func windowProbeInterval(env string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(env))
	if raw == "" {
		return fallback
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return d
	}
	return fallback
}

func windowProbeEnabled() bool {
	return strings.TrimSpace(os.Getenv("YAK_SSA_WINDOW_PROBE")) == "1"
}

// startCompileWindowProbe opens <debugDir>/window-probe/window.log and starts
// the sampler. It returns nil when the probe is disabled or has no directory,
// so callers never need to branch.
func startCompileWindowProbe(label, debugDir string, prog *ssa.Program) *compileWindowProbe {
	if !windowProbeEnabled() {
		return nil
	}
	dir := strings.TrimSpace(os.Getenv("YAK_SSA_WINDOW_DIR"))
	if dir == "" {
		dir = debugDir
	}
	if dir == "" {
		dir = CurrentDebugOutputDir()
	}
	if dir == "" {
		log.Warnf("[window-probe] not started: no --debug directory")
		return nil
	}
	dir = filepath.Join(dir, "window-probe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Warnf("[window-probe] not started: create %s: %v", dir, err)
		return nil
	}
	f, err := os.OpenFile(filepath.Join(dir, "window.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Warnf("[window-probe] not started: open log: %v", err)
		return nil
	}
	p := &compileWindowProbe{
		label:  label,
		dir:    dir,
		start:  time.Now(),
		prog:   prog,
		files:  f,
		stopCh: make(chan struct{}),
	}
	var initial runtime.MemStats
	runtime.ReadMemStats(&initial)
	p.startUse = initial.HeapInuse
	p.write("probe-start")
	p.wg.Add(1)
	go p.loop()
	log.Warnf("[window-probe] started label=%s dir=%s", label, dir)
	return p
}

// Mark writes one phase line with the current memory state. It is the only way
// to tell which caller owns a growth step: samples alone have no phase.
func (p *compileWindowProbe) Mark(phase string) {
	if p == nil {
		return
	}
	p.write(phase)
}

// Finish marks the closing phase and stops the sampler.
func (p *compileWindowProbe) Finish(phase string) {
	if p == nil {
		return
	}
	p.write(phase)
	p.Stop()
}

// Stop is idempotent: the batch loop stops the probe after the batch returns,
// and the barrier stops it before pre_flush.
func (p *compileWindowProbe) Stop() {
	if p == nil {
		return
	}
	p.stopOnce.Do(func() {
		close(p.stopCh)
		p.wg.Wait()
		p.mu.Lock()
		if p.files != nil {
			_ = p.files.Close()
			p.files = nil
		}
		p.mu.Unlock()
		log.Warnf("[window-probe] stopped label=%s elapsed=%v profiles=%d", p.label, time.Since(p.start).Round(time.Millisecond), p.profiles)
	})
}

func (p *compileWindowProbe) loop() {
	defer p.wg.Done()
	tick := time.NewTicker(windowProbeInterval("YAK_SSA_WINDOW_PROBE_TICK", windowProbeTick))
	defer tick.Stop()
	profile := time.NewTicker(windowProbeInterval("YAK_SSA_WINDOW_PROBE_PROFILE", windowProbeProfile))
	defer profile.Stop()
	deadline := windowProbeInterval("YAK_SSA_WINDOW_PROBE_GC_AFTER", windowProbeGCDeadline)
	for {
		select {
		case <-p.stopCh:
			return
		case <-tick.C:
			p.write("tick")
			p.maybeObserveGC(deadline)
		case <-profile.C:
			p.heapshot()
		}
	}
}

// maybeObserveGC runs the single GC observation once the window has grown
// enough to make the answer meaningful, or when the window outlasts the
// deadline without growing.
func (p *compileWindowProbe) maybeObserveGC(deadline time.Duration) {
	p.mu.Lock()
	done := p.gcDone
	p.mu.Unlock()
	if done {
		return
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if m.HeapInuse < p.startUse+windowProbeGCGrowth && time.Since(p.start) < deadline {
		return
	}
	p.observeGC()
}

// observeGC answers the one question samples cannot: is the window's growth
// reachable, or merely uncollected? A GC that returns most of the heap means
// the release path is fine and only the trigger is late; a GC that keeps it
// means the window itself allocates live objects.
func (p *compileWindowProbe) observeGC() {
	p.mu.Lock()
	if p.gcDone {
		p.mu.Unlock()
		return
	}
	p.gcDone = true
	p.mu.Unlock()

	p.write("gc-start")
	started := time.Now()
	runtime.GC()
	p.Mark(fmt.Sprintf("gc-end cost=%v", time.Since(started).Round(time.Millisecond)))
}

func (p *compileWindowProbe) heapshot() {
	p.mu.Lock()
	p.profiles++
	index := p.profiles
	p.mu.Unlock()
	name := fmt.Sprintf("heap-%02d-t%03ds.prof", index, int(time.Since(p.start).Seconds()))
	path := filepath.Join(p.dir, name)
	f, err := os.Create(path)
	if err != nil {
		log.Infof("[window-probe] create profile %s: %v", path, err)
		return
	}
	if err := pprof.WriteHeapProfile(f); err != nil {
		log.Infof("[window-probe] write profile %s: %v", path, err)
	}
	_ = f.Close()
	p.write("heap-profile " + name)
}

func (p *compileWindowProbe) write(phase string) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	rss, _, _ := ssa.ProcessRSSStats()
	resident, total := 0, 0
	if p.prog != nil && p.prog.Cache != nil {
		resident = p.prog.Cache.InstructionCacheStats().ResidentCount
		total = p.prog.Cache.CountInstruction()
	}
	line := fmt.Sprintf("t=%.1fs label=%s phase=%s rss=%.2fGB heap_alloc=%.2fGB heap_inuse=%.2fGB heap_sys=%.2fGB objects=%d gc=%d resident=%d instr=%d",
		time.Since(p.start).Seconds(), p.label, phase,
		float64(rss)/(1<<30), float64(m.HeapAlloc)/(1<<30), float64(m.HeapInuse)/(1<<30),
		float64(m.HeapSys)/(1<<30), m.HeapObjects, m.NumGC, resident, total)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.files != nil {
		_, _ = p.files.WriteString(line + "\n")
	}
}
