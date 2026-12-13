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

// readerDSN must not set _journal_mode=WAL: the driver would open the WAL
// with O_RDWR|O_CREAT and write SHM page markers even for mode=ro. Leaving the
// journal mode unset lets SQLite open an existing WAL read-only.
const readerDSN = "_busy_timeout=10000&_foreign_keys=on&_cache_size=-4000&_query_only=true"

func sqliteURI(path string) string {
	slashed := filepath.ToSlash(path)
	if len(slashed) >= 2 && slashed[1] == ':' && ((slashed[0] >= 'A' && slashed[0] <= 'Z') || (slashed[0] >= 'a' && slashed[0] <= 'z')) {
		slashed = "/" + slashed
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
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

func openReader(path string, immutable bool) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("reify project: open database %s: %w", path, err)
	}
	dsn := readerDSN + "&mode=ro"
	// A checkpointed database has no WAL frames. immutable=1 then skips WAL/SHM
	// creation and locking entirely, so show/index leave no write syscalls. A
	// read-write handle must never use immutable: it would not see its own new
	// job rows after the read snapshot was opened.
	if immutable {
		if info, err := os.Stat(path + "-wal"); err != nil || info.Size() == 0 {
			dsn += "&immutable=1"
		}
	}
	db, err := sql.Open("sqlite3", sqliteURI(path)+"?"+dsn)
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
