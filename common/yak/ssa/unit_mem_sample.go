package ssa

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"sync/atomic"
)

// unitMemSampleEnabled reports whether unit-level memory sampling is on.
func unitMemSampleEnabled() bool {
	return strings.TrimSpace(os.Getenv("YAK_SSA_UNIT_MEM_FILE")) != ""
}

func unitMemSampleEvery() int {
	raw := strings.TrimSpace(os.Getenv("YAK_SSA_UNIT_MEM_EVERY"))
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return n
	}
	return 200
}

// unitMemProcStats returns VmRSS, RssAnon and RssFile. Splitting anon from
// file-backed pages separates "the Go/SQLite heap grew" from "mmap/file pages
// were touched", which the Go heap profile cannot answer.
func unitMemProcStats() (rss, anon, file uint64) {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, 0, 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		kib, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "VmRSS:":
			rss = kib * 1024
		case "RssAnon:":
			anon = kib * 1024
		case "RssFile:":
			file = kib * 1024
		}
	}
	return rss, anon, file
}

func unitMemProcessRSS() uint64 {
	rss, _, _ := unitMemProcStats()
	return rss
}

// ProcessRSSStats exposes the /proc/self/status split to packages outside ssa.
// Callers that need to separate anonymous from file-backed pages use this
// instead of reading /proc again with their own parser.
func ProcessRSSStats() (rss, anon, file uint64) {
	return unitMemProcStats()
}

var (
	unitMemBuilders atomic.Int64
	unitMemWriteMu  sync.Mutex
)

// sampleUnitMem records one line of the intra-unit curve: how many builders
// were drained, the function that just finished, and where memory sits. The
// batch sampler only sees batch stages, so the peak inside a dense unit (after
// post_free_os) has no sample today. Every N builders keeps the cost at a few
// reads of /proc/self/status per thousand functions.
func sampleUnitMem(prog *Program, lastFunc, stage string) {
	path := strings.TrimSpace(os.Getenv("YAK_SSA_UNIT_MEM_FILE"))
	if path == "" {
		return
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	builders := unitMemBuilders.Load()
	funcs := 0
	unitName := ""
	if prog != nil {
		unitName = prog.GetProgramName()
		if prog.Funcs != nil {
			funcs = prog.Funcs.Len()
		}
	}
	rss, anon, file := unitMemProcStats()
	sqlUsed, sqlHigh := sqliteMemProbe()
	line := fmt.Sprintf("unit=%s stage=%s builders=%d funcs=%d last_func=%s rss=%.2fGB rss_anon=%.2fGB rss_file=%.2fGB heap_alloc=%.2fGB heap_inuse=%.2fGB heap_sys=%.2fGB other_sys=%.2fGB gc_sys=%.2fGB stack_sys=%.2fGB objects=%d",
		unitName, stage, builders, funcs, lastFunc,
		float64(rss)/(1<<30), float64(anon)/(1<<30), float64(file)/(1<<30),
		float64(m.HeapAlloc)/(1<<30),
		float64(m.HeapInuse)/(1<<30),
		float64(m.HeapSys)/(1<<30),
		float64(m.OtherSys)/(1<<30),
		float64(m.GCSys)/(1<<30),
		float64(m.StackSys)/(1<<30),
		m.HeapObjects)
	if sqlUsed > 0 {
		line += fmt.Sprintf(" sqlite_used=%.2fGB sqlite_high=%.2fGB", float64(sqlUsed)/(1<<30), float64(sqlHigh)/(1<<30))
	}
	unitMemWriteMu.Lock()
	defer unitMemWriteMu.Unlock()
	if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		_, _ = f.WriteString(line + "\n")
		_ = f.Close()
	}
}

// unitMemTick advances the builder counter and samples every N builders.
func unitMemTick(prog *Program, lastFunc string) {
	if !unitMemSampleEnabled() {
		return
	}
	n := unitMemBuilders.Add(1)
	if n%int64(unitMemSampleEvery()) != 0 {
		return
	}
	sampleUnitMem(prog, lastFunc, "build")
}

// SampleUnitMem writes one intra-unit sample on behalf of a caller outside this
// package (the per-file build loop lives in ssaapi). It is a no-op unless
// YAK_SSA_UNIT_MEM_FILE is set.
func SampleUnitMem(prog *Program, label, stage string) {
	if !unitMemSampleEnabled() {
		return
	}
	sampleUnitMem(prog, label, stage)
}

var (
	sqliteMemMu   sync.Mutex
	sqliteMemLast time.Time
)

// sqliteMemProbe reports SQLite's own allocator numbers (CGO driver only).
// It runs at most once per second: sqlite3_memory_used() is cheap, but the
// sampler can fire thousands of times per second at EVERY=1.
func sqliteMemProbe() (used, high int64) {
	if os.Getenv("YAK_SSA_SQLITE_MEM") == "" {
		return 0, 0
	}
	sqliteMemMu.Lock()
	if time.Since(sqliteMemLast) < time.Second {
		sqliteMemMu.Unlock()
		return 0, 0
	}
	sqliteMemLast = time.Now()
	sqliteMemMu.Unlock()
	db := ssadb.GetDB()
	if db == nil || db.DB() == nil {
		return 0, 0
	}
	_ = db.DB().QueryRow("SELECT sqlite3_memory_used(), sqlite3_memory_highwater(1)").Scan(&used, &high)
	return used, high
}

// StartUnitMemTicker samples on a wall-clock interval instead of on events.
// An 8 GiB burst that happens inside one call is invisible to event sampling;
// a 50 ms ticker turns it into a curve.
func StartUnitMemTicker(interval time.Duration) func() {
	path := strings.TrimSpace(os.Getenv("YAK_SSA_UNIT_MEM_TICK_FILE"))
	if path == "" || interval <= 0 {
		return func() {}
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				rss, anon, file := unitMemProcStats()
				line := fmt.Sprintf("tick rss=%.2fGB anon=%.2fGB file=%.2fGB inuse=%.2fGB sys=%.2fGB other=%.2fGB objects=%d",
					float64(rss)/(1<<30), float64(anon)/(1<<30), float64(file)/(1<<30),
					float64(m.HeapInuse)/(1<<30), float64(m.HeapSys)/(1<<30), float64(m.OtherSys)/(1<<30), m.HeapObjects)
				unitMemWriteMu.Lock()
				if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
					_, _ = f.WriteString(line + "\n")
					_ = f.Close()
				}
				unitMemWriteMu.Unlock()
			}
		}
	}()
	return func() { close(stop) }
}
