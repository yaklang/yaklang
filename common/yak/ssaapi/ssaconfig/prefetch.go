package ssaconfig

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/utils/filesys"
)

// PrefetchTuning carries the source-preparation bounds of one compile. The
// filesys package holds no environment knowledge; this layer reads the knobs
// and passes them to the cache as options.
type PrefetchTuning struct {
	SlowRead       time.Duration
	FileTimeout    time.Duration
	PatrolPeriod   time.Duration
	PrepareTimeout time.Duration
	ArchiveWindow  int
}

// PrefetchTuningFromEnv reads the prepare-stage knobs. An unset or invalid
// value keeps the default so a typo cannot disable a guard.
func PrefetchTuningFromEnv() PrefetchTuning {
	return PrefetchTuning{
		SlowRead:       envDuration("YAK_SSA_DECOMPILE_SLOW", 5*time.Second),
		FileTimeout:    envDuration("YAK_SSA_DECOMPILE_FILE_TIMEOUT", 30*time.Second),
		PatrolPeriod:   envDuration("YAK_SSA_PREFETCH_PATROL", 30*time.Second),
		PrepareTimeout: envDuration("YAK_SSA_PREPARE_TIMEOUT", 0),
		ArchiveWindow:  envPositiveInt("YAK_SSA_ARCHIVE_WINDOW", filesys.DefaultArchiveWindow),
	}
}

// Options converts the tuning into filesys cache options.
func (t PrefetchTuning) Options() []filesys.PrefetchOption {
	return []filesys.PrefetchOption{
		filesys.WithPrefetchSlowRead(t.SlowRead),
		filesys.WithPrefetchFileTimeout(t.FileTimeout),
		filesys.WithPrefetchPatrolPeriod(t.PatrolPeriod),
		filesys.WithPrefetchPrepareTimeout(t.PrepareTimeout),
	}
}

func envDuration(name string, def time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return def
	}
	return d
}

func envPositiveInt(name string, def int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	return n
}
