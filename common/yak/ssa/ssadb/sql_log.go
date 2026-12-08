package ssadb

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/gorm"
)

const nativeSQLLogMin = 100 * time.Millisecond

// sqlLogLimitBytes bounds db.log. SQL text is diagnostic: once the file is
// large enough to be hard to open, recording more misses has no value. The
// limit is a variable so tests can exercise the cap without writing 64 MiB.
var sqlLogLimitBytes int64 = 64 << 20

var (
	sqlLogMu      sync.Mutex
	sqlLogFile    *os.File
	sqlLogBytes   int64
	sqlLogDropped int64
	sqlLogCapped  bool
)

// StartSQLFileLog appends GORM SQL (and slow/failed native reads) to
// {debugDir}/db.log. SQL text is written once, to this diagnostic file;
// without a file it is available only at DEBUG level in the process log.
func StartSQLFileLog(debugDir string) (func(), error) {
	debugDir = strings.TrimSpace(debugDir)
	if debugDir == "" {
		return func() {}, nil
	}
	if err := os.MkdirAll(debugDir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(debugDir, "db.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	sqlLogMu.Lock()
	prev := sqlLogFile
	sqlLogFile = f
	sqlLogBytes = 0
	sqlLogDropped = 0
	sqlLogCapped = false
	if stat, statErr := f.Stat(); statErr == nil {
		sqlLogBytes = stat.Size()
	}
	sqlLogMu.Unlock()
	if prev != nil && prev != f {
		_ = prev.Close()
	}
	header := fmt.Sprintf("# ssadb SQL log started %s\n", time.Now().Format(time.RFC3339))
	_, _ = f.WriteString(header)
	log.Infof("[ssadb] SQL log: %s", path)
	return func() {
		sqlLogMu.Lock()
		if sqlLogFile == f {
			if sqlLogDropped > 0 {
				_, _ = f.WriteString(fmt.Sprintf("# ssadb SQL log capped at %d bytes; %d later lines were dropped\n", sqlLogLimitBytes, sqlLogDropped))
			}
			sqlLogFile = nil
		}
		sqlLogMu.Unlock()
		_ = f.Close()
	}, nil
}

func sqlLogEnabled() bool {
	sqlLogMu.Lock()
	defer sqlLogMu.Unlock()
	return sqlLogFile != nil
}

func attachSQLLogger(db *gorm.DB) {
	if db == nil || !sqlLogEnabled() {
		return
	}
	db.SetLogger(ssadbSQLLogger{})
	db.LogMode(true)
}

type ssadbSQLLogger struct{}

func (ssadbSQLLogger) Print(values ...interface{}) {
	line := formatGormSQLLog(values...)
	if line == "" {
		return
	}
	if !writeSQLLogLine(line) {
		log.Debugf("[ssadb] %s", line)
	}
	// Do not leak SQL/arguments at INFO/WARN/ERROR. Keep a visible indication
	// of failures even when SQL diagnostics are disabled.
	level, _ := values[0].(string)
	var failErr error
	failed := level == "error"
	// GORM v1 sends DB errors as Print("log", source, err), rather than
	// Print("error", ...). Record-not-found is an ordinary lookup miss.
	for _, value := range values[1:] {
		err, ok := value.(error)
		if !ok || err == nil || gorm.IsRecordNotFoundError(err) {
			continue
		}
		if level == "error" || level == "log" {
			failed = true
			failErr = err
			break
		}
	}
	if failed {
		if failErr != nil {
			log.Errorf("[ssadb] GORM operation failed: %v", failErr)
		} else {
			log.Errorf("[ssadb] GORM operation failed")
		}
	}
}

func formatGormSQLLog(values ...interface{}) string {
	if len(values) == 0 {
		return ""
	}
	level, _ := values[0].(string)
	switch level {
	case "sql":
		if len(values) < 6 {
			return fmt.Sprint(values...)
		}
		dur, _ := values[2].(time.Duration)
		query := fmt.Sprint(values[3])
		return fmt.Sprintf("%s gorm [%s] %s", time.Now().Format("2006-01-02 15:04:05.000"), dur, query)
	case "error", "log":
		return fmt.Sprintf("%s gorm-%s %v", time.Now().Format("2006-01-02 15:04:05.000"), level, values[1:])
	default:
		return fmt.Sprintf("%s gorm %v", time.Now().Format("2006-01-02 15:04:05.000"), values)
	}
}

func writeSQLLogLine(line string) bool {
	line = strings.TrimRight(line, "\n")
	if line == "" {
		return false
	}
	sqlLogMu.Lock()
	defer sqlLogMu.Unlock()
	f := sqlLogFile
	if f == nil {
		return false
	}
	if sqlLogCapped {
		sqlLogDropped++
		return true
	}
	n, err := f.WriteString(line + "\n")
	if err != nil {
		return false
	}
	sqlLogBytes += int64(n)
	if sqlLogBytes >= sqlLogLimitBytes {
		sqlLogCapped = true
		_, _ = f.WriteString(fmt.Sprintf("# ssadb SQL log reached its %d byte limit; later lines are counted and dropped\n", sqlLogLimitBytes))
	}
	return true
}

// logNativeSQL records native IR reads. Fast successful reads are omitted so a
// hadoop-scale scan does not fill db.log; slow or failed statements are kept.
func logNativeSQL(query string, d time.Duration, err error) {
	miss := errors.Is(err, sql.ErrNoRows)
	if (err == nil || miss) && d < nativeSQLLogMin {
		return
	}
	if err != nil && !miss {
		log.Errorf("[ssadb] native query failed after %s (cancellation=%t); details in SQL debug log", d, nativeContextErr(err))
	}
	status := "ok"
	if err != nil {
		status = err.Error()
	}
	line := fmt.Sprintf("%s native [%s] %s status=%s", time.Now().Format("2006-01-02 15:04:05.000"), d, query, status)
	if !writeSQLLogLine(line) {
		log.Debugf("[ssadb] %s", line)
	}
}
