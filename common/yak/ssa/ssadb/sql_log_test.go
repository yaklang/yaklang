package ssadb

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	yaklog "github.com/yaklang/yaklang/common/log"
)

func TestSQLFileLogKeepsFailuresAndOmitsFastMisses(t *testing.T) {
	var process bytes.Buffer
	previous := log
	log = yaklog.GetLogger("sql-log-regression").SetLevel("debug")
	log.SetOutput(&process)
	t.Cleanup(func() { log = previous })
	dir := t.TempDir()
	stop, err := StartSQLFileLog(dir)
	require.NoError(t, err)
	t.Cleanup(stop)
	logNativeSQL("fast lookup miss", time.Millisecond, sql.ErrNoRows)
	logNativeSQL("fast success", time.Millisecond, nil)
	logNativeSQL("slow select", time.Second, nil)
	logNativeSQL("timed out select", time.Second, context.DeadlineExceeded)
	ssadbSQLLogger{}.Print("sql", "source", time.Millisecond, "gorm select", nil, 1)
	data, err := os.ReadFile(filepath.Join(dir, "db.log"))
	require.NoError(t, err)
	output := string(data)
	require.NotContains(t, output, "fast lookup miss")
	require.NotContains(t, output, "fast success")
	require.Contains(t, output, "status=context deadline exceeded")
	for _, query := range []string{"slow select", "timed out select", "gorm select"} {
		require.Equal(t, 1, strings.Count(output, query))
		require.NotContains(t, process.String(), query, "SQL must not be duplicated into process log")
	}
	require.Contains(t, process.String(), "native query failed")
}

func TestSQLTextDoesNotReachInfoLog(t *testing.T) {
	var process bytes.Buffer
	previous := log
	log = yaklog.GetLogger("sql-info-regression").SetLevel("info")
	log.SetOutput(&process)
	t.Cleanup(func() { log = previous })
	ssadbSQLLogger{}.Print("sql", "source", time.Second, "SELECT private_data", nil, 1)
	logNativeSQL("SELECT secret", time.Second, context.DeadlineExceeded)
	require.NotContains(t, process.String(), "SELECT")
	require.Contains(t, process.String(), "native query failed")
	process.Reset()
	ssadbSQLLogger{}.Print("log", "source", gorm.ErrRecordNotFound)
	require.Empty(t, process.String())
	ssadbSQLLogger{}.Print("log", "source", errors.New("database is locked"))
	require.Contains(t, process.String(), "GORM operation failed: database is locked")
	require.NotContains(t, process.String(), "SELECT")
}

// db.log is a diagnostic, not a data store. A query storm must not turn it into
// a multi-gigabyte file; past the limit the file records one note and stops.
func TestSQLFileLogStopsAtByteLimit(t *testing.T) {
	previousLimit := sqlLogLimitBytes
	sqlLogLimitBytes = 256
	t.Cleanup(func() { sqlLogLimitBytes = previousLimit })

	dir := t.TempDir()
	stop, err := StartSQLFileLog(dir)
	require.NoError(t, err)
	for i := 0; i < 200; i++ {
		require.True(t, writeSQLLogLine("SELECT a_column_from_a_long_statement FROM some_table WHERE id = 1234567890"))
	}
	stop()

	raw, err := os.ReadFile(filepath.Join(dir, "db.log"))
	require.NoError(t, err)
	require.Less(t, int64(len(raw)), 4*sqlLogLimitBytes, "detail lines must stop once the limit is reached")
	require.Contains(t, string(raw), "limit")
	require.Contains(t, string(raw), "dropped")
}
