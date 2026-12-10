package sysproc

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestProcessesWatcher_Start(t *testing.T) {
	watcher := NewProcessesWatcher()
	const exitedPID = -1
	watcher.activeProcesses[exitedPID] = &ProcessBasicInfo{Pid: exitedPID}
	currentPID := int32(os.Getpid())
	created := make(chan struct{})
	exited := make(chan struct{})

	// The initial scan should report this process and drop the stale entry.
	watcher.Start(context.Background(), func(_ context.Context, p *ProcessBasicInfo) {
		if p.Pid == currentPID {
			close(created)
		}
	}, func(_ context.Context, p *ProcessBasicInfo) {
		if p.Pid == exitedPID {
			close(exited)
		}
	}, time.Hour)
	defer watcher.Stop()

	deadline := time.After(10 * time.Second)
	select {
	case <-created:
	case <-deadline:
		t.Fatal("initial scan did not report the test process")
	}
	select {
	case <-exited:
	case <-deadline:
		t.Fatal("initial scan did not report the stale process exit")
	}
}
