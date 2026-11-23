package ssaapi

import (
	"io"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// debugOutputDir remembers the most recent --debug directory. The CLI wires
// pprof and the debug log through StartDebugOutput without passing the path
// into the compile config, so subsystems that need to drop their own artifact
// next to the profiles (the compile window probe) have no other way to find it.
var debugOutputDir atomic.Value // string

// CurrentDebugOutputDir returns the active --debug directory, or "".
func CurrentDebugOutputDir() string {
	if v, ok := debugOutputDir.Load().(string); ok {
		return v
	}
	return ""
}

// DebugOutputCleanup stops the pprof collector and closes the log file.
type DebugOutputCleanup func()

// noopDebugCleanup is returned when debug is disabled or setup fails non-fatally.
func noopDebugCleanup() {}

// startDebugOutputImpl is an indirection over StartDebugOutput so tests can
// simulate a panic during debug setup.
var startDebugOutputImpl = StartDebugOutput

// SetupDebugDir wires debug/pprof output when debugDir is non-empty.
// Empty debugDir returns a no-op cleanup so callers can always:
//
//	cleanup := ssaapi.SetupDebugDir(config.GetDebugDir(), false)
//	defer cleanup()
//
// Setup failures are logged and treated as non-fatal (no-op cleanup).
// See StartDebugOutput for redirectSSADB semantics.
func SetupDebugDir(debugDir string, redirectSSADB bool) (cleanup DebugOutputCleanup) {
	if debugDir == "" {
		return noopDebugCleanup
	}
	defer func() {
		if r := recover(); r != nil {
			log.Errorf("[debug] setup debug dir %s panicked: %v, continuing without debug", debugDir, r)
			cleanup = noopDebugCleanup
		}
	}()
	cleanup, err := startDebugOutputImpl(debugDir, redirectSSADB)
	if err != nil {
		log.Warnf("[debug] setup debug dir %s failed: %v, continuing without debug", debugDir, err)
		return noopDebugCleanup
	}
	if cleanup == nil {
		return noopDebugCleanup
	}
	return cleanup
}

// StartDebugOutput wires up debug/pprof output for a scan or compile run.
// It is the shared implementation used by SetupDebugDir and the CLI --debug path:
//   - creates debugDir (MkdirAll)
//   - redirects log output to <dir>/log
//   - writes GORM / slow native SQL to <dir>/db.log
//   - starts the periodic pprof collector (CPU/heap/goroutine snapshots)
//   - when redirectSSADB is true, redirects the SSA database to <dir>/ssadb.db
//
// For two-job compile -> scan flows the compile job must keep the shared
// Postgres SSA IR database so the scan job can reuse the compiled program, so
// callers should pass redirectSSADB=false for platform compile/scan jobs.
// Standalone CLI scans typically pass redirectSSADB=true.
// DebugOutputOptions tunes optional collectors wired by StartDebugOutput.
type DebugOutputOptions struct {
	// SkipDBStats keeps pprof from opening the SSA database.
	SkipDBStats bool
}

// DebugOutputOption mutates DebugOutputOptions.
type DebugOutputOption func(*DebugOutputOptions)

// WithoutDebugDBStats disables every database touch inside debug output.
func WithoutDebugDBStats() DebugOutputOption {
	return func(o *DebugOutputOptions) { o.SkipDBStats = true }
}

func newDebugOutputOptions(opts []DebugOutputOption) *DebugOutputOptions {
	o := &DebugOutputOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(o)
		}
	}
	return o
}

func StartDebugOutput(debugDir string, redirectSSADB bool, opts ...DebugOutputOption) (DebugOutputCleanup, error) {
	options := newDebugOutputOptions(opts)
	if debugDir == "" {
		return noopDebugCleanup, nil
	}
	if err := os.MkdirAll(debugDir, 0o755); err != nil {
		return nil, err
	}
	debugOutputDir.Store(debugDir)

	if redirectSSADB {
		ssadbPath := filepath.Join(debugDir, "ssadb.db")
		if err := consts.SetGormSSAProjectDatabaseByInfo(ssadbPath); err != nil {
			log.Warnf("[debug] set SSA database to %s failed: %v", ssadbPath, err)
		} else {
			log.Infof("[debug] SSA database: %s", ssadbPath)
		}
	}

	// Redirect log to <debugDir>/log (in addition to stdout).
	logPath := filepath.Join(debugDir, "log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		log.Warnf("[debug] create log file %s failed: %v", logPath, err)
		logFile = nil
	} else {
		log.Infof("[debug] log output: %s", logPath)
		log.SetOutput(io.MultiWriter(logFile, os.Stdout))
	}

	sqlLogCleanup, err := ssadb.StartSQLFileLog(debugDir)
	if err != nil {
		log.Warnf("[debug] start SSA SQL log failed: %v", err)
		sqlLogCleanup = func() {}
	}

	// Start pprof collector (periodic CPU/heap/goroutine snapshots).
	pprofOpts := make([]PprofCollectorOption, 0, 1)
	if options.SkipDBStats {
		pprofOpts = append(pprofOpts, WithoutPprofDBStats())
	}
	cleanup, err := StartPprofCollector(debugDir, pprofOpts...)
	if err != nil {
		log.Warnf("[debug] start pprof collector failed: %v, continuing without pprof", err)
		if logFile != nil {
			_ = logFile.Close()
		}
		sqlLogCleanup()
		return noopDebugCleanup, nil
	}

	return func() {
		cleanup()
		sqlLogCleanup()
		if logFile != nil {
			_ = logFile.Close()
		}
	}, nil
}
