package ssadb

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yaklang/gorm"
)

// programDeleteBatchRows bounds one DELETE statement.
//
// A multi-million-row program used to be removed by a single DELETE per table.
// On a 10GB database that statement held SQLite's write lock for the whole
// delete (45 minutes in the 2026-11-18 yaklang run), so every asynchronous IR
// saver failed with "database is locked", and a checkpoint could not advance
// past the open write transaction: the WAL grew to 4.27GB while the same pages
// were rewritten into the database file. Deleting in bounded batches ends the
// lock hold at every batch, which lets both the savers and the checkpointer
// make progress, and keeps the WAL at a few megabytes.
const programDeleteBatchRows = 4000

// sqliteBusyRetries is the number of extra attempts a write makes when SQLite
// answers SQLITE_BUSY/SQLITE_LOCKED. busy_timeout already blocks inside SQLite
// for ten seconds; this outer retry covers the case where a checkpoint or a
// long batch still owns the lock when that timeout expires. A transient lock
// must not abort a compile: the 2026-11-18 yaklang run lost the compile at 89%
// after its savers reported "database is locked".
const (
	sqliteBusyRetries   = 6
	sqliteBusyBaseDelay = 50 * time.Millisecond
)

// isSQLiteBusyError reports the transient lock answers. "database is locked"
// is the message mattn/go-sqlite3 returns for SQLITE_BUSY and SQLITE_LOCKED.
func isSQLiteBusyError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database table is locked") ||
		strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "sqlite_locked")
}

// withSQLiteBusyRetry runs op and retries it with exponential backoff while it
// fails with a transient lock error. Every other error is returned at once.
func withSQLiteBusyRetry(op func() error) error {
	var err error
	delay := sqliteBusyBaseDelay
	for attempt := 0; attempt <= sqliteBusyRetries; attempt++ {
		if err = op(); err == nil {
			return nil
		}
		if !isSQLiteBusyError(err) {
			return err
		}
		if attempt == sqliteBusyRetries {
			break
		}
		time.Sleep(delay)
		delay *= 2
	}
	return fmt.Errorf("still busy after %d attempts: %w", sqliteBusyRetries+1, err)
}

// sqliteDatabasePath asks SQLite for the main database file path of the
// connection's "main" schema. It is empty for an in-memory database.
func sqliteDatabasePath(db *gorm.DB) string {
	if db == nil || db.DB() == nil {
		return ""
	}
	rows, err := db.DB().Query("PRAGMA database_list")
	if err != nil {
		return ""
	}
	defer rows.Close()
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return ""
		}
		if name == "main" {
			return file
		}
	}
	return ""
}

// walFileBytes is the on-disk WAL size in bytes. A missing WAL is zero.
func walFileBytes(db *gorm.DB) int64 {
	path := sqliteDatabasePath(db)
	if path == "" {
		return 0
	}
	info, err := os.Stat(path + "-wal")
	if err != nil {
		return 0
	}
	return info.Size()
}

// checkpointIfWALGrown runs a passive checkpoint once the WAL exceeds
// walCheckpointThresholdBytes. Passive never blocks a writer: it copies the
// pages no reader needs and returns, so it can run inside a delete loop.
//
// Without it, a long write phase leaves the WAL to wal_autocheckpoint, which
// only fires between statements; a single multi-gigabyte statement therefore
// grows the WAL without bound. The yaklang run reached 4.27GB.
func checkpointIfWALGrown(db *gorm.DB) {
	if !isSQLiteDB(db) {
		return
	}
	if walFileBytes(db) < walCheckpointThresholdBytes {
		return
	}
	_ = withSQLiteBusyRetry(func() error {
		return db.Exec("PRAGMA wal_checkpoint(PASSIVE)").Error
	})
}

// walCheckpointThresholdBytes is 256MB: large enough that an ordinary batch
// does not trigger a checkpoint, small enough that the WAL never doubles the
// database file size.
const walCheckpointThresholdBytes int64 = 256 << 20

// deleteRowsBounded removes every row matching condition in bounded batches.
//
// SQLite gets the batched loop; other dialects keep one statement because they
// implement their own row-level locking and batched deletes would only add
// round trips. All statements go through the busy retry so a lock that outlives
// busy_timeout is retried instead of aborting the caller.
func deleteRowsBounded(db *gorm.DB, table, condition string, args ...any) error {
	del := func() error {
		return db.Exec("DELETE FROM "+table+" WHERE "+condition, args...).Error
	}
	if !isSQLiteDB(db) {
		return withSQLiteBusyRetry(del)
	}
	for {
		var affected int64
		programDeleteStatements.Add(1)
		err := withSQLiteBusyRetry(func() error {
			batchArgs := make([]any, 0, len(args)+1)
			batchArgs = append(batchArgs, args...)
			batchArgs = append(batchArgs, programDeleteBatchRows)
			res := db.Exec(
				"DELETE FROM "+table+" WHERE rowid IN (SELECT rowid FROM "+table+" WHERE "+condition+" LIMIT ?)",
				batchArgs...,
			)
			if res.Error != nil {
				return res.Error
			}
			affected = res.RowsAffected
			return nil
		})
		if err != nil {
			return err
		}
		if affected == 0 {
			return nil
		}
		checkpointIfWALGrown(db)
		// Give another writer the lock. Without the yield a 4000-row batch is
		// followed immediately by the next one and a concurrent saver can wait
		// for the whole delete (22s on a 16k-row test), which is the same
		// starvation the batching exists to remove.
		time.Sleep(time.Millisecond)
	}
}

// programDeleteStatements counts the DELETE statements the bounded delete
// issued. Tests assert that a multi-batch delete really is batched; a single
// statement would mean the write lock is held for the whole delete again.
var programDeleteStatements atomic.Int64

// shrinkAfterProgramDelete returns disk space after a program is removed from
// the database for good.
//
// Deleting rows only moves their pages to the freelist; the file stays at the
// high-water mark. The 2026-11-18 yaklang database was 10.07GB while holding
// 2.7GB of rows, and every later open had to mmap and scan that empty tail.
// Incremental vacuum is used when the database opted into it; otherwise a full
// VACUUM runs, but only when the freelist is big enough to pay for it.
func shrinkAfterProgramDelete(db *gorm.DB) error {
	if !isSQLiteDB(db) || db == nil {
		return nil
	}
	stats, ok := sqlitePageStats(db)
	if !ok || stats.freePages == 0 {
		return nil
	}
	if stats.freePages < shrinkMinFreePages {
		return nil
	}
	started := time.Now()
	if stats.autoVacuum != 0 {
		if err := db.Exec(fmt.Sprintf("PRAGMA incremental_vacuum(%d);", stats.freePages)).Error; err != nil {
			return fmt.Errorf("incremental vacuum: %w", err)
		}
		log.Infof("reclaimed %d free pages in %s (incremental vacuum)", stats.freePages, time.Since(started))
		return nil
	}
	if err := withSQLiteBusyRetry(func() error { return db.Exec("VACUUM").Error }); err != nil {
		return fmt.Errorf("vacuum: %w", err)
	}
	log.Infof("vacuumed ssadb after program delete: %d free pages reclaimed in %s", stats.freePages, time.Since(started))
	return nil
}

// shrinkMinFreePages is 50k pages, 200MB with the default page size. Below it a
// VACUUM rewrites the file for little gain. A variable so a test can exercise
// the path without a 200MB fixture.
var shrinkMinFreePages int64 = 50 * 1024

type sqlitePageStatsT struct {
	pageSize   int64
	pageCount  int64
	freePages  int64
	autoVacuum int64
}

func sqlitePageStats(db *gorm.DB) (sqlitePageStatsT, bool) {
	var stats sqlitePageStatsT
	row := db.Raw("PRAGMA page_size").Row()
	if row == nil || row.Scan(&stats.pageSize) != nil {
		return stats, false
	}
	row = db.Raw("PRAGMA page_count").Row()
	if row == nil || row.Scan(&stats.pageCount) != nil {
		return stats, false
	}
	row = db.Raw("PRAGMA freelist_count").Row()
	if row == nil || row.Scan(&stats.freePages) != nil {
		return stats, false
	}
	row = db.Raw("PRAGMA auto_vacuum").Row()
	if row == nil || row.Scan(&stats.autoVacuum) != nil {
		return stats, false
	}
	return stats, true
}
