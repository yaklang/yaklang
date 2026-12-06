package ssadb

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
)

func TestConcurrentSQLiteBulkDeletes(t *testing.T) {
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "catalog.db")+"?_busy_timeout=5000&_synchronous=NORMAL")
	require.NoError(t, err)
	defer db.Close()
	db.DB().SetMaxOpenConns(3)
	require.NoError(t, db.Exec("CREATE TABLE old_ir(program TEXT)").Error)
	require.NoError(t, db.Exec("INSERT INTO old_ir VALUES ('one'),('two')").Error)
	start := make(chan struct{})
	entered := make(chan struct{}, 2)
	done := make(chan error, 2)
	for _, program := range []string{"one", "two"} {
		go func(name string) {
			done <- WithSQLiteBulkDelete(context.Background(), db, func(tx *gorm.DB) error {
				var syncMode int
				if err := tx.Raw("PRAGMA synchronous").Row().Scan(&syncMode); err != nil {
					return err
				}
				if syncMode != 0 {
					return fmt.Errorf("unexpected synchronous %d", syncMode)
				}
				entered <- struct{}{}
				<-start
				return tx.Exec("DELETE FROM old_ir WHERE program=?", name).Error
			})
		}(program)
	}
	<-entered
	<-entered
	during := sqlitePragmaInt(t, db, "synchronous")
	close(start)
	require.NoError(t, <-done)
	require.NoError(t, <-done)
	require.Equal(t, 1, during)
	require.Equal(t, 3, db.DB().Stats().MaxOpenConnections)
	for i := 0; i < 3; i++ {
		conn, err := db.DB().Conn(context.Background())
		require.NoError(t, err)
		defer conn.Close()
		var mode int
		require.NoError(t, conn.QueryRowContext(context.Background(), "PRAGMA synchronous").Scan(&mode))
		require.Equal(t, 1, mode)
	}
}

func TestBeginSQLiteBulkDeleteNilIsNoop(t *testing.T) {
	require.NotPanics(t, func() {
		BeginSQLiteBulkDelete(nil)()
		BeginSQLiteSingleConn(nil)()
	})
}

func sqlitePragmaInt(t *testing.T, db *gorm.DB, name string) int {
	t.Helper()
	var value int
	require.NoError(t, db.Raw("PRAGMA "+name).Row().Scan(&value))
	return value
}
