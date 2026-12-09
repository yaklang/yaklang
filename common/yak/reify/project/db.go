package project

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// writerDSN keeps one connection so writes serialise inside SQLite without
// SQLITE_BUSY recycling. WAL plus synchronous=NORMAL is the persistent default:
// a committed transaction survives a process crash without an fsync per write.
// WithSyncFull opts back into FULL for callers that need power-loss durability.
// _txlock=immediate makes a read-then-write transaction queue on the write lock
// instead of failing with SQLITE_BUSY outside busy_timeout.
const writerDSN = "_busy_timeout=10000&_foreign_keys=on&_journal_mode=WAL&_txlock=immediate&_cache_size=-16000"

const readerDSN = "_busy_timeout=10000&_foreign_keys=on&_journal_mode=WAL&_cache_size=-4000&_query_only=true"

func sqliteURI(path string) string {
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func openWriter(path string, syncFull bool) (*sql.DB, error) {
	synchronous := "NORMAL"
	if syncFull {
		synchronous = "FULL"
	}
	dsn := writerDSN + "&_synchronous=" + synchronous
	db, err := sql.Open("sqlite3", sqliteURI(path)+"?"+dsn+"&mode=rwc")
	if err != nil {
		return nil, fmt.Errorf("reify project: open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("reify project: open database %s: %w", path, err)
	}
	return db, nil
}

func openReader(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("reify project: open database %s: %w", path, err)
	}
	db, err := sql.Open("sqlite3", sqliteURI(path)+"?"+readerDSN+"&mode=ro")
	if err != nil {
		return nil, fmt.Errorf("reify project: open database: %w", err)
	}
	db.SetMaxOpenConns(4)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("reify project: open database %s: %w", path, err)
	}
	return db, nil
}

// createDatabase opens a new database exclusively enough to run the schema
// migration. The file is owner-only because a project stores binary metadata.
func createDatabase(path string, syncFull bool) (*sql.DB, error) {
	db, err := openWriter(path, syncFull)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil && !os.IsNotExist(err) {
		// The chmod only tightens the default umask; a failure here is not
		// fatal for correctness.
		_ = err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func nowMillis() int64 { return time.Now().UnixMilli() }

func millisToTime(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

func databaseBytes(path string) int64 {
	var total int64
	for _, suffix := range []string{"", "-wal"} {
		if info, err := os.Stat(path + suffix); err == nil {
			total += info.Size()
		}
	}
	return total
}

func ensureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("reify project: create store directory: %w", err)
	}
	return nil
}

func databasePath(dir, projectID string) string {
	return filepath.Join(dir, projectID+".sqlite")
}
