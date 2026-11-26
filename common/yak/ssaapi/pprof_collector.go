package ssaapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	_ "net/http/pprof"
	"os"
	"path/filepath"
	"runtime"
	runtimepprof "runtime/pprof"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/process"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// pprofCollector manages periodic pprof collection during a scan.
// It starts an HTTP pprof server and collects CPU, memory, goroutine, mutex,
// and block profiles at regular intervals.
//
// Collection strategy:
//   - Every 5 minutes, collect a 10-second CPU profile without overlapping
//     non-CPU snapshots
//   - Every 5 minutes, collect heap, goroutine (including debug=2 stacks), mutex,
//     block, DB stats, and runtime stats; early snapshots also capture these during
//     the first 4 minutes to preserve evidence for memory-guarded scans
//   - Collect allocs at startup and every 15 minutes
//   - Shutdown flushes any active CPU sample and collects final non-CPU snapshots
type pprofCollector struct {
	dir             string
	cpuDir          string
	memDir          string
	goroutineDir    string
	mutexDir        string
	blockDir        string
	allocsDir       string
	dbStatsDir      string
	runtimeStatsDir string
	skipDBStats     bool
	httpAddr        string
	wg              sync.WaitGroup
	lastDBStats     ssadb.DBOpStats
	lastDBStatsAt   time.Time
	dbStatsMu       sync.Mutex
	cpuMu           sync.Mutex
}

const (
	// pprof listens on a random free localhost port (not a fixed 18080) so
	// concurrent debug compiles / leftover servers do not collide.
	// 10s every 5 minutes is about 3% duty cycle. The previous 30s sample
	// every minute kept the process-wide profiler on for half the scan and
	// showed up as ~17% of the Hue CPU profile.
	pprofCPUInterval = 5 * time.Minute
	pprofCPUDuration = 10 * time.Second
	// A full heap profile of a 20 GB heap costs about 1 GB of transient
	// allocations while the runtime encodes it, so sampling every minute is a
	// measurable tax on the compiler. Five minutes keeps the shape without it.
	pprofInterval       = 5 * time.Minute
	pprofHTTPTimeout    = 10 * time.Minute
	pprofListenAttempts = 8
	pprofAllocInterval  = 15 * time.Minute
	// Fraction 10 records about 1/10 mutex events. Block rate is nanoseconds
	// per sample; 1ms still shows stalls without recording every channel wait.
	pprofMutexProfileFraction = 10
	pprofBlockProfileRate     = 1_000_000

	// OOM investigations need early evidence. Large source scans have been
	// killed by the kernel around 3-5 minutes, before the first periodic
	// snapshot at 5 minutes; capture intermediate runtime/heap/goroutine state
	// each minute for the first four minutes.
	pprofEarlyInterval = 15 * time.Second
)

// PprofCollectorOptions tunes what the collector is allowed to touch.
type PprofCollectorOptions struct {
	// SkipDBStats keeps the collector from opening the SSA database. Memory-mode
	// compiles own no database, and opening one just to read callbacks would
	// create the very ssadb.db the caller asked us not to write.
	SkipDBStats bool
}

// PprofCollectorOption mutates PprofCollectorOptions.
type PprofCollectorOption func(*PprofCollectorOptions)

// WithoutPprofDBStats disables every database touch inside the collector.
func WithoutPprofDBStats() PprofCollectorOption {
	return func(o *PprofCollectorOptions) { o.SkipDBStats = true }
}

func newPprofCollectorOptions(opts []PprofCollectorOption) *PprofCollectorOptions {
	o := &PprofCollectorOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(o)
		}
	}
	return o
}

// ensureDBOpCallbacksImpl is an indirection so tests can prove that a
// memory-mode collector never touches the SSA database.
var ensureDBOpCallbacksImpl = func() {
	ssadb.EnsureDBOpCallbacks(ssadb.GetDB())
}

// StartPprofCollector creates the output directories, starts the pprof HTTP server,
// and launches a background goroutine that periodically collects pprof snapshots.
// The returned cleanup function stops the collector, waits for in-progress
// collections to flush on cancellation, and collects a final non-CPU snapshot.
func StartPprofCollector(debugDir string, opts ...PprofCollectorOption) (func(), error) {
	options := newPprofCollectorOptions(opts)
	cpuDir := filepath.Join(debugDir, "cpu-pprof")
	memDir := filepath.Join(debugDir, "memory-pprof")
	goroutineDir := filepath.Join(debugDir, "goroutine-pprof")
	mutexDir := filepath.Join(debugDir, "mutex-pprof")
	blockDir := filepath.Join(debugDir, "block-pprof")
	allocsDir := filepath.Join(debugDir, "allocs-pprof")
	dbStatsDir := filepath.Join(debugDir, "db-stats")
	runtimeStatsDir := filepath.Join(debugDir, "runtime-stats")

	for _, dir := range []string{cpuDir, memDir, goroutineDir, mutexDir, blockDir, allocsDir, dbStatsDir, runtimeStatsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create pprof dir %s: %w", dir, err)
		}
	}

	previousMutexFraction := runtime.SetMutexProfileFraction(pprofMutexProfileFraction)
	runtime.SetBlockProfileRate(pprofBlockProfileRate)
	log.Infof("[pprof] runtime profile rates active: MutexProfileFraction=%d BlockProfileRate=%d (previous mutex fraction=%d)",
		pprofMutexProfileFraction, pprofBlockProfileRate, previousMutexFraction)

	addr, err := startPprofHTTPServer()
	if err != nil {
		return nil, err
	}
	// Keep the actual endpoint in the run diagnostics even when the package
	// logger suppresses info messages. External collectors must not guess ports.
	serverLog, err := os.OpenFile(filepath.Join(debugDir, "pprof-server.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	_, writeErr := fmt.Fprintf(serverLog, "%s HTTP server on %s\n", time.Now().Format(time.RFC3339), addr)
	closeErr := serverLog.Close()
	if writeErr != nil {
		return nil, writeErr
	}
	if closeErr != nil {
		return nil, closeErr
	}

	if !options.SkipDBStats {
		ensureDBOpCallbacksImpl()
	}

	ctx, cancel := context.WithCancel(context.Background())
	collector := &pprofCollector{
		dir:             debugDir,
		cpuDir:          cpuDir,
		memDir:          memDir,
		goroutineDir:    goroutineDir,
		mutexDir:        mutexDir,
		blockDir:        blockDir,
		allocsDir:       allocsDir,
		dbStatsDir:      dbStatsDir,
		runtimeStatsDir: runtimeStatsDir,
		httpAddr:        addr,
		skipDBStats:     options.SkipDBStats,
		lastDBStats:     ssadb.SnapshotDBOpStats(),
		lastDBStatsAt:   time.Now(),
	}

	collector.wg.Add(1)
	go collector.collectLoop(ctx)

	cleanup := func() {
		cancel()
		collector.wg.Wait()
		// Active CPU samples have been flushed. Sampling an idle process here
		// only adds latency and obscures the task CPU utilization.
		collector.collectSnapshotFinal("final")
		log.Infof("[pprof] collector stopped, snapshots saved in %s", debugDir)
	}

	log.Infof("[pprof] collector started, HTTP server on %s, saving to %s", addr, debugDir)
	return cleanup, nil
}

var (
	pprofServerMu      sync.Mutex
	pprofServerStarted bool
	pprofServerAddr    string
)

// startPprofHTTPServer binds net/http/pprof on a random free localhost port.
// One process shares a single server; later callers reuse the bound address.
func startPprofHTTPServer() (string, error) {
	pprofServerMu.Lock()
	defer pprofServerMu.Unlock()
	if pprofServerStarted && pprofServerAddr != "" {
		return pprofServerAddr, nil
	}

	var lastErr error
	for attempt := 0; attempt < pprofListenAttempts; attempt++ {
		port := utils.GetRandomAvailableTCPPort()
		addr := utils.HostPort("127.0.0.1", port)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			lastErr = err
			continue
		}
		bound := ln.Addr().String()
		pprofServerAddr = bound
		pprofServerStarted = true
		go func(listener net.Listener, listenAddr string) {
			log.Infof("[pprof] starting HTTP server on %s", listenAddr)
			if err := http.Serve(listener, sharedPprofHandler()); err != nil {
				log.Errorf("[pprof] HTTP server error: %v", err)
			}
		}(ln, bound)
		// Brief wait so Accept is ready for the first profile fetch.
		time.Sleep(50 * time.Millisecond)
		return bound, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no free localhost port after %d attempts", pprofListenAttempts)
	}
	return "", fmt.Errorf("start pprof HTTP server: %w", lastErr)
}

func (c *pprofCollector) collectLoop(ctx context.Context) {
	defer c.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			log.Errorf("[pprof] collector loop panicked: %v", r)
		}
	}()

	if ctx.Err() != nil {
		return
	}
	allocsTicker := time.NewTicker(pprofAllocInterval)
	defer allocsTicker.Stop()
	cpuTicker := time.NewTicker(pprofCPUInterval)
	defer cpuTicker.Stop()
	c.collectCPUSample(ctx, "initial")
	c.collectSnapshot("initial")

	earlyTicker := time.NewTicker(pprofEarlyInterval)
	defer earlyTicker.Stop()
	earlySamples := 0
	ticker := time.NewTicker(pprofInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-earlyTicker.C:
			// Capture the first four one-minute non-CPU samples, then fall back to
			// the normal 5-minute cadence.
			if earlySamples >= 4 {
				earlyTicker.Stop()
				continue
			}
			earlySamples++
			c.collectSnapshot(fmt.Sprintf("early%02d", earlySamples))
		case <-ticker.C:
			c.collectSnapshot(time.Now().Format("150405"))
		case <-cpuTicker.C:
			c.collectCPUSample(ctx, time.Now().Format("150405"))
		case <-allocsTicker.C:
			c.fetchNamedProfile(time.Now().Format("20060102-150405-allocs"), "allocs", "")
		}
	}
}

// collectSnapshot captures the non-CPU state at startup, early OOM-evidence
// intervals, and the regular 5-minute cadence.
func (c *pprofCollector) collectSnapshot(tag string) {
	ts := time.Now().Format("20060102-150405")
	label := fmt.Sprintf("%s-%s", ts, tag)

	// Serialize snapshots on the collector loop, outside the CPU sample.
	c.fetchHeap(label)
	c.fetchGoroutine(label)
	c.fetchGoroutineDebug2(label)
	c.fetchNamedProfile(label, "allocs", "")
	c.fetchNamedProfile(label, "mutex", "")
	c.fetchNamedProfile(label, "block", "")
	c.fetchDBStats(label)
	c.fetchRuntimeStats(label)
}

// Collect on the same loop as snapshots: encoding their stacks and allocations
// inside the CPU window would profile the collector rather than the workload.
func (c *pprofCollector) collectCPUSample(ctx context.Context, tag string) {
	ts := time.Now().Format("20060102-150405")
	label := fmt.Sprintf("%s-%s", ts, tag)
	c.fetchCPU(ctx, label, pprofCPUDuration)
}

// collectSnapshotFinal captures final retained state. CPU sampling has already
// stopped with the workload; do not sample the idle shutdown period.
func (c *pprofCollector) collectSnapshotFinal(tag string) {
	ts := time.Now().Format("20060102-150405")
	label := fmt.Sprintf("%s-%s", ts, tag)

	c.fetchHeap(label)
	c.fetchGoroutine(label)
	c.fetchGoroutineDebug2(label)
	c.fetchNamedProfile(label, "allocs", "")
	c.fetchNamedProfile(label, "mutex", "")
	c.fetchNamedProfile(label, "block", "")
	c.fetchDBStats(label)
	c.fetchRuntimeStats(label)
}

func (c *pprofCollector) fetchDBStats(label string) {
	if c == nil || c.dbStatsDir == "" || c.skipDBStats {
		return
	}
	now := time.Now()
	current := ssadb.SnapshotDBOpStats()
	c.dbStatsMu.Lock()
	delta := ssadb.DeltaDBOpStats(c.lastDBStats, current)
	// DB counters accumulate across the full interval between snapshots, unlike
	// CPU profiles, which sample for 10 seconds every 5 minutes. Record the actual
	// wall window for UI share %.
	if !c.lastDBStatsAt.IsZero() {
		windowMs := now.Sub(c.lastDBStatsAt).Milliseconds()
		if windowMs < 0 {
			windowMs = 0
		}
		delta.WindowMs = windowMs
	}
	c.lastDBStats = current
	c.lastDBStatsAt = now
	c.dbStatsMu.Unlock()

	raw, err := json.MarshalIndent(delta, "", "  ")
	if err != nil {
		log.Errorf("[pprof] marshal db stats failed: %v", err)
		return
	}
	target := filepath.Join(c.dbStatsDir, label+".db.json")
	if err := os.WriteFile(target, raw, 0o644); err != nil {
		log.Errorf("[pprof] write db stats failed: %v", err)
		return
	}
	log.Infof("[pprof] db stats saved: %s window=%dms total_ms=%d total=%d query=%d create=%d update=%d delete=%d",
		target,
		delta.WindowMs,
		delta.TotalMs,
		delta.TotalCount,
		delta.Ops[ssadb.DBOpQuery].Count,
		delta.Ops[ssadb.DBOpCreate].Count,
		delta.Ops[ssadb.DBOpUpdate].Count,
		delta.Ops[ssadb.DBOpDelete].Count,
	)
}

// RuntimeStatsSnapshot captures host vs scan-task CPU/memory at one sample.
type RuntimeStatsSnapshot struct {
	Timestamp                string  `json:"timestamp"`
	NumCPU                   int     `json:"num_cpu"`
	Load1                    float64 `json:"load1,omitempty"`
	HostCPUPercent           float64 `json:"host_cpu_percent"`
	ProcessCPUPercent        float64 `json:"process_cpu_percent"`
	HostMemTotalBytes        uint64  `json:"host_mem_total_bytes"`
	HostMemUsedBytes         uint64  `json:"host_mem_used_bytes"`
	HostMemAvailableBytes    uint64  `json:"host_mem_available_bytes"`
	ProcessRSSBytes          uint64  `json:"process_rss_bytes"`
	ProcessHeapAllocBytes    uint64  `json:"process_heap_alloc_bytes"`
	ProcessHeapSysBytes      uint64  `json:"process_heap_sys_bytes"`
	ProcessHeapIdleBytes     uint64  `json:"process_heap_idle_bytes"`
	ProcessHeapInuseBytes    uint64  `json:"process_heap_inuse_bytes"`
	ProcessHeapReleasedBytes uint64  `json:"process_heap_released_bytes"`
	Goroutines               int     `json:"goroutines"`
}

const runtimeStatsSampleWindow = 200 * time.Millisecond

func (c *pprofCollector) fetchRuntimeStats(label string) {
	if c == nil || c.runtimeStatsDir == "" {
		return
	}
	snapshot, err := captureRuntimeStats()
	if err != nil {
		log.Warnf("[pprof] capture runtime stats failed: %v", err)
		return
	}
	raw, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		log.Errorf("[pprof] marshal runtime stats failed: %v", err)
		return
	}
	target := filepath.Join(c.runtimeStatsDir, label+".runtime.json")
	if err := os.WriteFile(target, raw, 0o644); err != nil {
		log.Errorf("[pprof] write runtime stats failed: %v", err)
		return
	}
	log.Infof(
		"[pprof] runtime stats saved: %s host_cpu=%.1f%% task_cpu=%.1f%% host_mem=%dMiB task_rss=%dMiB",
		target,
		snapshot.HostCPUPercent,
		snapshot.ProcessCPUPercent,
		snapshot.HostMemUsedBytes/(1024*1024),
		snapshot.ProcessRSSBytes/(1024*1024),
	)
}

func captureRuntimeStats() (*RuntimeStatsSnapshot, error) {
	snapshot := &RuntimeStatsSnapshot{
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
		NumCPU:     runtime.NumCPU(),
		Goroutines: runtime.NumGoroutine(),
	}

	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	snapshot.ProcessHeapAllocBytes = memStats.HeapAlloc
	snapshot.ProcessHeapSysBytes = memStats.HeapSys
	snapshot.ProcessHeapIdleBytes = memStats.HeapIdle
	snapshot.ProcessHeapInuseBytes = memStats.HeapInuse
	snapshot.ProcessHeapReleasedBytes = memStats.HeapReleased

	if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
		snapshot.HostMemTotalBytes = vm.Total
		snapshot.HostMemUsedBytes = vm.Used
		snapshot.HostMemAvailableBytes = vm.Available
	} else if err != nil {
		return snapshot, err
	}

	if avg, err := load.Avg(); err == nil && avg != nil {
		snapshot.Load1 = avg.Load1
	}

	hostPercents, err := cpu.Percent(runtimeStatsSampleWindow, false)
	if err != nil {
		return snapshot, err
	}
	if len(hostPercents) > 0 {
		snapshot.HostCPUPercent = hostPercents[0]
	}

	proc, err := process.NewProcess(int32(os.Getpid()))
	if err != nil {
		return snapshot, err
	}
	if rss, err := proc.MemoryInfo(); err == nil && rss != nil {
		snapshot.ProcessRSSBytes = rss.RSS
	}
	if pct, err := proc.Percent(runtimeStatsSampleWindow); err == nil {
		snapshot.ProcessCPUPercent = pct
	}

	return snapshot, nil
}

func (c *pprofCollector) fetchCPU(ctx context.Context, label string, duration time.Duration) {
	if !c.cpuMu.TryLock() {
		log.Warnf("[pprof] CPU profile skipped for %s: previous sample is still active", label)
		return // The active sample already covers this interval.
	}
	defer c.cpuMu.Unlock()
	target := filepath.Join(c.cpuDir, label+".cpu.prof")
	started := time.Now()
	if err := collectCPUProfile(ctx, target, duration); err != nil {
		log.Errorf("[pprof] CPU profile failed: %v", err)
		return
	}
	if info, err := os.Stat(target); err == nil {
		log.Infof("[pprof] CPU profile saved: %s (%v, %d bytes)", target, time.Since(started), info.Size())
	}
}

// Capture directly so cancellation stops sampling AND flushes the valid partial
// profile. Cancelling an HTTP request would discard its response body instead.
func collectCPUProfile(ctx context.Context, target string, duration time.Duration) error {
	f, err := os.Create(target)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := runtimepprof.StartCPUProfile(f); err != nil {
		return err
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
	runtimepprof.StopCPUProfile()
	return f.Close()
}

func (c *pprofCollector) fetchHeap(label string) {
	url := fmt.Sprintf("http://%s/debug/pprof/heap", c.httpAddr)
	target := filepath.Join(c.memDir, label+".mem.prof")
	if err := fetchPprof(url, target); err != nil {
		log.Errorf("[pprof] heap profile failed: %v", err)
		return
	}
	log.Infof("[pprof] heap profile saved: %s", target)
}

func (c *pprofCollector) fetchGoroutine(label string) {
	url := fmt.Sprintf("http://%s/debug/pprof/goroutine", c.httpAddr)
	target := filepath.Join(c.goroutineDir, label+".goroutine.prof")
	if err := fetchPprof(url, target); err != nil {
		log.Errorf("[pprof] goroutine profile failed: %v", err)
		return
	}
	log.Infof("[pprof] goroutine profile saved: %s", target)
}

func (c *pprofCollector) fetchGoroutineDebug2(label string) {
	url := fmt.Sprintf("http://%s/debug/pprof/goroutine?debug=2", c.httpAddr)
	target := filepath.Join(c.goroutineDir, label+".goroutine.txt")
	if err := fetchPprof(url, target); err != nil {
		log.Errorf("[pprof] goroutine debug=2 failed: %v", err)
		return
	}
	log.Infof("[pprof] goroutine debug=2 saved: %s", target)
}

func (c *pprofCollector) fetchNamedProfile(label, name, query string) {
	dir := filepath.Join(c.dir, name+"-pprof")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Errorf("[pprof] create %s dir failed: %v", name, err)
		return
	}
	url := fmt.Sprintf("http://%s/debug/pprof/%s%s", c.httpAddr, name, query)
	target := filepath.Join(dir, label+"."+name+".prof")
	if err := fetchPprof(url, target); err != nil {
		log.Errorf("[pprof] %s profile failed: %v", name, err)
		return
	}
	log.Infof("[pprof] %s profile saved: %s", name, target)
}

func fetchPprof(url, target string) error {
	client := &http.Client{Timeout: pprofHTTPTimeout}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("pprof HTTP %d for %s", resp.StatusCode, url)
	}

	f, err := os.Create(target)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	log.Infof("[pprof] profile downloaded: %s size=%d bytes", target, written)
	return nil
}
