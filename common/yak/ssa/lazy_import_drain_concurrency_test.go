package ssa

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Compile units share upstream library Programs, so several goroutines can
// drain the same Program at once. Import repair callbacks must run exactly
// once: running the same callback twice replaces the same fake import value
// concurrently and ends in "fatal error: concurrent map iteration and map
// write" from Call.ReplaceValue (apache/superset).
func TestDrainProgramLazyRunsFixImportCallbackOnce(t *testing.T) {
	prog := &Program{}
	var runs atomic.Int64
	prog.appendFixImportCallback(func() {
		runs.Add(1)
	})

	const workers = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			drainProgramLazy(prog)
		}()
	}
	close(start)
	wg.Wait()

	require.Equal(t, int64(1), runs.Load())
}

// A drain consumes the callbacks it runs. Callbacks appended afterwards belong
// to the next drain and must not re-run the earlier ones.
func TestDrainProgramLazyConsumesCallbacks(t *testing.T) {
	prog := &Program{}
	var runs atomic.Int64
	prog.appendFixImportCallback(func() {
		runs.Add(1)
	})

	drainProgramLazy(prog)
	prog.appendFixImportCallback(func() {
		runs.Add(1)
	})
	drainProgramLazy(prog)

	require.Equal(t, int64(2), runs.Load())
}

// fakeImportValue caches the placeholder on the imported library, so importers
// in different Programs can register repairs for the same fake value. Those
// repairs must not run at the same time.
func TestDrainProgramLazySerializesImportRepairsAcrossPrograms(t *testing.T) {
	app := &Program{}
	first := &Program{Application: app}
	second := &Program{Application: app}

	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	repair := func() {
		entered <- struct{}{}
		<-release
	}
	first.appendFixImportCallback(repair)
	second.appendFixImportCallback(repair)

	var wg sync.WaitGroup
	for _, prog := range []*Program{first, second} {
		wg.Add(1)
		go func(p *Program) {
			defer wg.Done()
			drainProgramLazy(p)
		}(prog)
	}

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no import repair started")
	}
	select {
	case <-entered:
		close(release)
		wg.Wait()
		t.Fatal("import repairs from different Programs ran concurrently")
	case <-time.After(500 * time.Millisecond):
	}
	close(release)
	wg.Wait()
}
