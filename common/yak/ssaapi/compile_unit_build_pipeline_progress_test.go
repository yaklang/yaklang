package ssaapi

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestExecuteCompileUnitBatchReportsProgressDuringBuild(t *testing.T) {
	prog := newPipelineTestProgram(t, "a", "b")
	plan, batch := pipelineTestPlan([]string{"a", "b"}, UnitRef{From: "java:b", To: "java:a"})

	var (
		mu       sync.Mutex
		messages []string
	)
	cleanup := compileBatchCleanup{
		program:      prog,
		batch:        batch,
		unitKeys:     batch.unitKeys,
		incremental:  true,
		batchIndex:   0,
		batchCount:   4,
		buildStarted: time.Now(),
		loadProgress: func() float64 { return 0.4392 },
		reportProgress: func(p float64, msg string, args ...any) {
			mu.Lock()
			defer mu.Unlock()
			if len(args) > 0 {
				msg = fmt.Sprintf(msg, args...)
			}
			messages = append(messages, msg)
		},
	}

	_, err := executeCompileUnitBatch(context.Background(), prog, plan, batch, 1, 0, cleanup, false)
	require.NoError(t, err)

	mu.Lock()
	defer mu.Unlock()
	require.NotEmpty(t, messages, "executeCompileUnitBatch should report pipeline progress updates during batch build")
}

func TestExecuteCompileUnitBatchEmitsHeartbeatDuringSlowSCC(t *testing.T) {
	prevInterval := compileUnitPipelineHeartbeatInterval
	compileUnitPipelineHeartbeatInterval = 20 * time.Millisecond
	t.Cleanup(func() {
		compileUnitPipelineHeartbeatInterval = prevInterval
	})

	prog := newPipelineTestProgram(t, "slow")
	started := make(chan struct{})
	release := make(chan struct{})
	heartbeatSeen := make(chan struct{})
	var heartbeatOnce sync.Once

	prog.ProgramForCompileUnit("java:slow").NewFunction("work").AddLazyBuilder(func() {
		close(started)
		<-release
	})
	plan, batch := pipelineTestPlan([]string{"slow"})

	cleanup := compileBatchCleanup{
		program:      prog,
		batch:        batch,
		unitKeys:     batch.unitKeys,
		incremental:  true,
		batchIndex:   0,
		batchCount:   4,
		buildStarted: time.Now(),
		loadProgress: func() float64 { return 0.4392 },
		reportProgress: func(p float64, msg string, args ...any) {
			heartbeatOnce.Do(func() { close(heartbeatSeen) })
		},
	}

	done := make(chan error, 1)
	go func() {
		_, err := executeCompileUnitBatch(context.Background(), prog, plan, batch, 1, 0, cleanup, false)
		done <- err
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("slow SCC did not start")
	}

	select {
	case <-heartbeatSeen:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("expected periodic pipeline heartbeat while slow SCC is running")
	}

	close(release)
	require.NoError(t, <-done)
}
