package ssadb

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	_ "github.com/yaklang/gorm/dialects/sqlite"
)

// newSingleConnYieldDB builds the minimal schema on a file-backed sqlite with a
// single pooled connection, the strictest deadlock setup: any code path that
// keeps the connection while waiting on the consumer would wedge every other
// query.
func newSingleConnYieldDB(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "yield.db"))
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&IrCode{}).Error)
	sqlDB := db.DB()
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })

	prog := "yield-deadlock-prog"
	rows := make([]*IrCode, 0, 6000)
	for i := 1; i <= 6000; i++ {
		rows = append(rows, &IrCode{CodeID: int64(i), ProgramName: prog, Opcode: 1, Name: fmt.Sprintf("n%d", i)})
	}
	require.NoError(t, db.CreateInBatches(rows, 500).Error)
	deleteCache(prog)
	return db, prog
}

// TestYieldIrCodesFromDBBlockedProducerDoesNotHoldDB pins the deadlock
// property of the bounded handoff: the producer blocks on the channel once the
// consumer stops, but it must not hold the pooled connection while blocked.
// With SetMaxOpenConns(1), any connection retained across the send would make
// the next query wait forever.
func TestYieldIrCodesFromDBBlockedProducerDoesNotHoldDB(t *testing.T) {
	db, prog := newSingleConnYieldDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ids := make([]int64, 0, 6000)
	for i := 1; i <= 6000; i++ {
		ids = append(ids, int64(i))
	}
	ch := yieldIrCodesFromDB(db, ctx, prog, ids)

	// Consume one row, then stop. The producer keeps filling the 256-slot
	// buffer and then parks on the send.
	first := <-ch
	require.NotNil(t, first)

	done := make(chan error, 1)
	go func() {
		var n int64
		done <- db.Model(&IrCode{}).Where("program_name = ?", prog).Count(&n).Error
	}()
	select {
	case err := <-done:
		require.NoError(t, err, "a query on the single connection must not wait for the parked producer")
	case <-time.After(10 * time.Second):
		t.Fatal("deadlock: producer holds the only DB connection while blocked on the yield channel")
	}

	// Cancellation must release the producer and close the channel.
	cancel()
	closed := make(chan struct{})
	go func() {
		for range ch {
		}
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("producer did not exit after context cancellation")
	}
}

// TestYieldIrCodesFromDBResumeKeepsEveryRow proves the bounded handoff does not
// drop rows when the consumer pauses: the same ids must come back after a
// pause that exceeds the buffer, unlike the previous 3s drop-on-stall feed.
func TestYieldIrCodesFromDBResumeKeepsEveryRow(t *testing.T) {
	db, prog := newSingleConnYieldDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ids := make([]int64, 0, 6000)
	for i := 1; i <= 6000; i++ {
		ids = append(ids, int64(i))
	}
	ch := yieldIrCodesFromDB(db, ctx, prog, ids)

	seen := make(map[int64]struct{}, len(ids))
	n := 0
	for ir := range ch {
		seen[ir.CodeID] = struct{}{}
		n++
		if n == 10 {
			time.Sleep(4 * time.Second) // longer than chanx's old 3s feed timeout
		}
	}
	require.Len(t, seen, len(ids), "resuming the consumer must not lose rows")
}
