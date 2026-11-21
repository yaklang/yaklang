package ssaapi

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	yaklog "github.com/yaklang/yaklang/common/log"
)

// Per-batch time telemetry. The memory work showed that a batch boundary can
// hold most of a scan's wall clock (flush, seal, GC, FreeOSMemory), so the
// compile reports every phase of every batch on one line and, optionally, as a
// JSON line for charts.
//
// YAK_SSA_BATCH_TIME=1        enable the report
// YAK_SSA_BATCH_TIME_FILE=..  append one JSON object per batch
type batchTiming struct {
	Batch int   `json:"batch"`
	Total int   `json:"total"`
	Units int   `json:"units"`
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`

	Wall          float64 `json:"wall_s"`
	PreHandler    float64 `json:"prehandler_s"`
	AfterPre      float64 `json:"after_prehandler_s"`
	Binding       float64 `json:"binding_s"`
	BodyBuild     float64 `json:"body_build_s"`
	Pipeline      float64 `json:"pipeline_build_s"`
	Barrier       float64 `json:"barrier_s"`
	SealFunctions float64 `json:"seal_functions_s"`
	SealPrograms  float64 `json:"seal_programs_s"`
	ParseRelease  float64 `json:"parse_release_s"`
	Detach        float64 `json:"detach_scopes_s"`
	FlushUnit     float64 `json:"flush_unit_s"`
	FlushInst     float64 `json:"flush_inst_s"`
	FlushInst2    float64 `json:"flush_inst_2_s"`
	FlushAux      float64 `json:"flush_aux_s"`
	ReleaseOrd    float64 `json:"release_ordinary_s"`
	ReleaseIndex  float64 `json:"release_index_s"`
	GC            float64 `json:"gc_s"`
	FreeOS        float64 `json:"free_os_s"`
	Pressure      float64 `json:"pressure_s"`

	LazyReloads  int64 `json:"lazy_reloads"`
	EditorMisses int64 `json:"editor_misses"`
	FileFlushes  int64 `json:"file_flushes"`

	SealedFunctions int64 `json:"sealed_functions"`
	SealedPrograms  int64 `json:"sealed_programs"`
	ParseCaches     int64 `json:"parse_caches"`
}

func batchTimeEnabled() bool {
	return strings.TrimSpace(os.Getenv("YAK_SSA_BATCH_TIME")) == "1"
}

func (t *batchTiming) addSealFunctions(d time.Duration, n int) {
	if t == nil {
		return
	}
	t.SealFunctions += d.Seconds()
	t.SealedFunctions += int64(n)
}

func (t *batchTiming) emit() {
	if t == nil || !batchTimeEnabled() {
		return
	}
	yaklog.Infof("[BATCH-TIME] batch=%d/%d units=%d files=%d wall=%.3fs pre=%.3f after=%.3f binding=%.3f build=%.3f pipeline=%.3f barrier=%.3f seal_fn=%.3f(%d) seal_lib=%.3f(%d) parse_rel=%.3f(%d) detach=%.3f flush_unit=%.3f flush_inst=%.3f release=%.3f flush_aux=%.3f release_idx=%.3f gc=%.3f freeos=%.3f pressure=%.3f lazy_reloads=%d editor_misses=%d file_flushes=%d",
		t.Batch, t.Total, t.Units, t.Files, t.Wall, t.PreHandler, t.AfterPre, t.Binding, t.BodyBuild, t.Pipeline,
		t.Barrier, t.SealFunctions, t.SealedFunctions, t.SealPrograms, t.SealedPrograms,
		t.ParseRelease, t.ParseCaches, t.Detach, t.FlushUnit, t.FlushInst, t.ReleaseOrd,
		t.FlushAux, t.ReleaseIndex, t.GC, t.FreeOS, t.Pressure, t.LazyReloads, t.EditorMisses, t.FileFlushes)
	path := strings.TrimSpace(os.Getenv("YAK_SSA_BATCH_TIME_FILE"))
	if path == "" {
		return
	}
	payload, err := json.Marshal(t)
	if err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s\n", payload)
}
