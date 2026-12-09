package project

import (
	"context"
	"os"
	"testing"
)

func TestOpenTempCloseAndRemove(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	project, err := store.OpenTemp(context.Background(), executable)
	if err != nil {
		t.Fatalf("open temp: %v", err)
	}
	if !project.Temp() {
		t.Fatal("temp project did not report Temp")
	}
	dbPath := project.DatabasePath()
	lockPath := dbPath + ".lock"
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("temp database missing: %v", err)
	}
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("temp lock missing: %v", err)
	}
	if err := project.CloseAndRemove(); err != nil {
		t.Fatalf("close and remove: %v", err)
	}
	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm", lockPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("temp file survived cleanup: %s (%v)", path, err)
		}
	}
}
