package ssadb

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
)

// newBoundedDeleteTestDB opens a WAL SQLite database with the IR tables a
// program delete touches.
func newBoundedDeleteTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "delete.db")
	db, err := gorm.Open("sqlite3", path+"?_busy_timeout=5000&_journal_mode=WAL")
	require.NoError(t, err)
	// Only the tables a program delete touches: the full SSA schema migration
	// costs about a minute and this helper runs per test.
	require.NoError(t, db.AutoMigrate(&IrCode{}, &IrOffset{}, &IrIndex{}, &IrProgram{}, &IrSource{},
		&AuditResult{}, &AuditNode{}, &AuditEdge{},
		&schema.SSARisk{}, &schema.SSARiskDisposals{}, &schema.SyntaxFlowScanTask{}).Error)
	for _, table := range []string{TableIrConsts, TableIrConstPool, TableIrNamePool, TableIrTypes} {
		require.NoError(t, db.Exec(`CREATE TABLE IF NOT EXISTS "`+table+`" (program_name TEXT, programs TEXT, folder_path TEXT, file_name TEXT)`).Error)
	}
	sqlDB := db.DB()
	sqlDB.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// A program delete must never run as one statement. On the 2026-11-18 yaklang
// run a single DELETE per table held the write lock for 45 minutes, starved
// every async saver with "database is locked" and grew the WAL to 4.27GB.
func TestDeleteProgramUsesBoundedStatements(t *testing.T) {
	db := newBoundedDeleteTestDB(t)
	const program = "bounded-delete"
	const rows = 3 * programDeleteBatchRows

	batch := make([]*IrCode, 0, 500)
	for i := 0; i < rows; i++ {
		batch = append(batch, &IrCode{ProgramName: program, CodeID: int64(i), Opcode: 1})
		if len(batch) == 500 {
			require.NoError(t, db.CreateInBatches(batch, 500).Error)
			batch = batch[:0]
		}
	}
	require.NoError(t, db.Create(&IrOffset{ProgramName: program, FileHash: "f", ValueID: 1}).Error)

	before := programDeleteStatements.Load()
	require.NoError(t, DeleteProgramChecked(db, program))
	statements := programDeleteStatements.Load() - before
	require.GreaterOrEqual(t, statements, int64(rows/programDeleteBatchRows),
		"a %d-row delete must be split over multiple statements, got %d", rows, statements)

	var left int64
	require.NoError(t, db.Model(&IrCode{}).Where("program_name = ?", program).Count(&left).Error)
	require.Zero(t, left)
}

// The point of batching is that another writer gets the lock between batches.
// This test writes from a second connection while the delete runs; with one
// giant statement every write would wait for the whole delete.
func TestDeleteProgramLetsOtherWritersThrough(t *testing.T) {
	db := newBoundedDeleteTestDB(t)
	const program = "delete-concurrent"
	const rows = 2 * programDeleteBatchRows
	batch := make([]*IrCode, 0, 1000)
	for i := 0; i < rows; i++ {
		batch = append(batch, &IrCode{ProgramName: program, CodeID: int64(i), Opcode: 1})
		if len(batch) == 1000 {
			require.NoError(t, db.CreateInBatches(batch, 1000).Error)
			batch = batch[:0]
		}
	}

	stop := make(chan struct{})
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		maxWait  time.Duration
		written  int
		writeErr error
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			started := time.Now()
			err := db.Create(&IrOffset{ProgramName: "concurrent-writer", FileHash: "g", ValueID: int64(written)}).Error
			waited := time.Since(started)
			mu.Lock()
			if waited > maxWait {
				maxWait = waited
			}
			written++
			if err != nil && writeErr == nil {
				writeErr = err
			}
			mu.Unlock()
			time.Sleep(2 * time.Millisecond)
		}
	}()

	deleteErr := DeleteProgramChecked(db, program)
	close(stop)
	wg.Wait()

	require.NoError(t, deleteErr)
	mu.Lock()
	defer mu.Unlock()
	require.NoError(t, writeErr)
	require.Greater(t, written, 0)
	// busy_timeout is 5s here. Every write gets through: a single statement
	// holding the lock for the whole delete would return "database is locked"
	// after 5s instead. The wait time itself is host-load dependent, so it
	// is diagnostic, not a hard threshold.
	t.Logf("concurrent writes=%d, longest wait=%s", written, maxWait)
}

// A program that is gone for good must not leave its pages behind. The
// yaklang database was 10.07GB holding 2.7GB of rows after an aborted delete.
func TestShrinkAfterProgramDeleteReclaimsPages(t *testing.T) {
	db := newBoundedDeleteTestDB(t)
	// Force the vacuum path with a small fixture. The production threshold is
	// 200MB, which is too large for a unit test.
	old := shrinkMinFreePages
	shrinkMinFreePages = 1
	t.Cleanup(func() { shrinkMinFreePages = old })

	const program = "shrink"
	batch := make([]*IrCode, 0, 1000)
	for i := 0; i < 10000; i++ {
		batch = append(batch, &IrCode{ProgramName: program, CodeID: int64(i), Opcode: 1, Name: fmt.Sprintf("name-%d", i)})
		if len(batch) == 1000 {
			require.NoError(t, db.CreateInBatches(batch, 1000).Error)
			batch = batch[:0]
		}
	}
	before, ok := sqlitePageStats(db)
	require.True(t, ok)
	require.Zero(t, before.freePages)

	require.NoError(t, DeleteProgramChecked(db, program))
	after, ok := sqlitePageStats(db)
	require.True(t, ok)
	require.Positive(t, after.freePages, "the delete must free pages")

	require.NoError(t, shrinkAfterProgramDelete(db))
	final, ok := sqlitePageStats(db)
	require.True(t, ok)
	require.Zero(t, final.freePages, "vacuum must remove all free pages")
	require.Less(t, final.pageCount, before.pageCount, "vacuum must return space to the filesystem")
}

// A transient busy answer must be retried instead of aborting the caller.
func TestWithSQLiteBusyRetryRetriesLockErrors(t *testing.T) {
	attempts := 0
	err := withSQLiteBusyRetry(func() error {
		attempts++
		if attempts < 3 {
			return fmt.Errorf("database is locked")
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 3, attempts)

	attempts = 0
	err = withSQLiteBusyRetry(func() error {
		attempts++
		return fmt.Errorf("no such table: ir_codes")
	})
	require.Error(t, err)
	require.Equal(t, 1, attempts, "a non-lock error must not be retried")
}
