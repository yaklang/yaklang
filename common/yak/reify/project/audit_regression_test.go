package project

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// TestAuditConcurrentImportWindowsFileLock guards RES-02:
// Concurrent Store.Import on the same binary must not delete an active sibling's
// staging database via removeStaleStaging (requires a real Windows LockFileEx).
func TestAuditConcurrentImportWindowsFileLock(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if !isStagingPrimaryPath("/tmp/a.sqlite.building.123.456.1", "/tmp/a.sqlite") {
		t.Fatal("expected primary staging path to match")
	}
	for _, sidecar := range []string{
		"/tmp/a.sqlite.building.123.456.1-journal",
		"/tmp/a.sqlite.building.123.456.1-wal",
		"/tmp/a.sqlite.building.123.456.1-shm",
		"/tmp/a.sqlite.building.123.456.1.lock",
	} {
		if isStagingPrimaryPath(sidecar, "/tmp/a.sqlite") {
			t.Fatalf("sidecar %s must not be treated as primary staging path", sidecar)
		}
	}
	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := store.Import(context.Background(), executable)
			if err != nil {
				errs <- err
				return
			}
			_ = p.Close()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Import failed: %v", err)
		}
	}
}

// TestAuditStaleTempCleanup guards RES-02:
// Orphaned temp-*.sqlite files left in <store>/tmp are reclaimed on OpenStore.
func TestAuditStaleTempCleanup(t *testing.T) {
	root := t.TempDir()
	tmpDir := filepath.Join(root, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		t.Fatalf("mkdir tmp: %v", err)
	}
	orphan := filepath.Join(tmpDir, "temp-orphan-12345.sqlite")
	if err := os.WriteFile(orphan, []byte("orphan"), 0o600); err != nil {
		t.Fatalf("write orphan: %v", err)
	}
	if _, err := OpenStore(root); err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("expected orphaned temp sqlite %s to be cleaned up, stat err=%v", orphan, err)
	}
}

// TestAuditConcurrentLiftAndCloseNoRace guards RES-03:
// Concurrent sourceArtifact()/Lift() and Project.Close() must not race on the
// underlying binary handle or SQLite write connection.
func TestAuditConcurrentLiftAndCloseNoRace(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	p, err := store.Import(context.Background(), executable)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	fn := pickTestFunction(t, p, "TestAuditConcurrentLiftAndCloseNoRace")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = p.Lift(context.Background(), fn.Name, LiftASM)
	}()
	go func() {
		defer wg.Done()
		_ = p.Close()
	}()
	wg.Wait()
}
