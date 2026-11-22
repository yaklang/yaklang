package ssaapi

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"

	yaklog "github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Per-batch memory telemetry. The hard requirement is that every batch gives
// memory back: this prints the RSS and heap on both sides of the barrier so a
// flat curve is visible in the log instead of hiding inside a peak number.
//
// YAK_SSA_BATCH_MEM=1       enable the samples
// YAK_SSA_BATCH_MEM_GC=1    also force a GC after the flush and sample again
// YAK_SSA_BATCH_MEM_FILE=.. append the samples as JSON lines
func batchMemEnabled() bool {
	return strings.TrimSpace(os.Getenv("YAK_SSA_BATCH_MEM")) == "1"
}

func holderAuditEvery() int {
	raw := strings.TrimSpace(os.Getenv("YAK_SSA_HOLDER_AUDIT_EVERY"))
	if raw == "" {
		return 0
	}
	if v, err := strconv.Atoi(raw); err == nil && v > 0 {
		return v
	}
	return 0
}

func batchFreeOSEnabled() bool {
	return strings.TrimSpace(os.Getenv("YAK_SSA_BATCH_FREE_OS")) != "0"
}

func batchMemGCEnabled() bool {
	return strings.TrimSpace(os.Getenv("YAK_SSA_BATCH_MEM_GC")) == "1"
}

// processRSSBytes reads VmRSS from /proc; zero when unavailable.
func processRSSBytes() uint64 {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0
		}
		kib, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0
		}
		return kib * 1024
	}
	return 0
}

func sampleBatchMemory(task compileBatchCleanup, stage string) {
	if !batchMemEnabled() {
		return
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	rss := processRSSBytes()
	sealedPrograms := 0
	if task.config != nil && task.config.unitCompletion != nil {
		sealedPrograms = task.config.unitCompletion.sealed
	}
	// heap_sys separates "Go still holds these pages" from "live data grew".
	// Without it a plateau looks like a leak: RSS 27GB at batch 5 with
	// heap_inuse 5.4GB means the peak is mostly outside the live heap (heap_sys,
	// SQLite page cache and mmap, cgo), and only heap_inuse grows per batch.
	line := fmt.Sprintf("[BATCH-MEM] batch=%d/%d stage=%s units=%d files=%d bytes=%d sealed_programs=%d rss=%.2fGB heap_alloc=%.2fGB heap_inuse=%.2fGB heap_sys=%.2fGB objects=%d",
		task.batchIndex+1, task.batchCount, stage, len(task.batch.units), task.batch.files, task.batch.bytes, sealedPrograms,
		float64(rss)/(1<<30), float64(m.HeapAlloc)/(1<<30), float64(m.HeapInuse)/(1<<30), float64(m.HeapSys)/(1<<30), m.HeapObjects)
	yaklog.Errorf("%s", line)
	// The batch peak happens after every unit of the batch was built and
	// before the barrier releases anything, so pre_flush is where the holder
	// set of the peak is visible. YAK_SSA_HOLDER_AUDIT_PRE=1 adds it.
	auditStage := stage == "post_gc" || (stage == "pre_flush" && strings.TrimSpace(os.Getenv("YAK_SSA_HOLDER_AUDIT_PRE")) == "1")
	if auditStage && holderAuditEvery() > 0 && (task.batchIndex+1)%holderAuditEvery() == 0 {
		counts := ssa.SnapshotHolders(task.program)
		keys := make([]string, 0, len(counts))
		for k := range counts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		for _, k := range keys {
			fmt.Fprintf(&b, "%s=%d ", k, counts[k])
		}
		yaklog.Errorf("[BATCH-HOLDERS] batch=%d/%d %s", task.batchIndex+1, task.batchCount, strings.TrimSpace(b.String()))
	}
	if path := strings.TrimSpace(os.Getenv("YAK_SSA_BATCH_MEM_FILE")); path != "" {
		if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			_, _ = f.WriteString(strings.TrimPrefix(line, "[BATCH-MEM] ") + "\n")
			_ = f.Close()
		}
	}
}
