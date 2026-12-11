package ssa

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Compile units share upstream library Programs, so several goroutines can
// drain the same Program at once. Import repair callbacks must run exactly
// once per attempt: running the same callback twice replaces the same fake
// import value concurrently and ends in "fatal error: concurrent map iteration
// and map write" from Call.ReplaceValue (apache/superset).
func TestDrainProgramLazyRunsFixImportCallbackOnce(t *testing.T) {
	prog := &Program{}
	var runs atomic.Int64
	prog.appendFixImportCallback(func() bool {
		runs.Add(1)
		return true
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

// A drain consumes the callbacks it settles. Callbacks appended afterwards
// belong to the next drain and must not re-run the earlier ones.
func TestDrainProgramLazyConsumesCallbacks(t *testing.T) {
	prog := &Program{}
	var runs atomic.Int64
	prog.appendFixImportCallback(func() bool {
		runs.Add(1)
		return true
	})

	drainProgramLazy(prog)
	prog.appendFixImportCallback(func() bool {
		runs.Add(1)
		return true
	})
	drainProgramLazy(prog)

	require.Equal(t, int64(2), runs.Load())
}

// A repair whose export is not published yet must stay queued: dropping it
// would leave the imported reference on the placeholder forever, because the
// upstream library may only publish when its own deferred work runs, after the
// importer was drained (this is the reviewer's "not yet exported" case).
func TestDrainProgramLazyRetriesUnreadyImportRepair(t *testing.T) {
	prog := &Program{}
	var attempts atomic.Int64
	ready := atomic.Bool{}
	prog.appendFixImportCallback(func() bool {
		attempts.Add(1)
		return ready.Load()
	})

	drainProgramLazy(prog)
	require.Equal(t, int64(1), attempts.Load())
	require.Len(t, prog.fixImportCallback, 1, "unready repair must stay queued")

	drainProgramLazy(prog)
	require.Equal(t, int64(2), attempts.Load(), "queued repair must be retried")

	ready.Store(true)
	drainProgramLazy(prog)
	require.Equal(t, int64(3), attempts.Load())
	require.Empty(t, prog.fixImportCallback, "settled repair must be consumed")

	drainProgramLazy(prog)
	require.Equal(t, int64(3), attempts.Load(), "settled repair must not run again")
}

// End-to-end version of the same ordering gap with real import machinery: the
// first drain cannot resolve the fake value, the upstream library then
// publishes the real export, and the next drain must rebind the reference.
func TestDrainProgramLazyRepairsImportAfterUpstreamExport(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(t.Name()))
	require.NoError(t, err)
	app := NewProgram(cfg, ProgramCacheMemory, Application, nil, "", 0)

	lib, err := app.GenerateVirtualLib("pkg")
	require.NoError(t, err)
	require.NotNil(t, lib)
	lib.config.VirtualImport = true

	importer := app.NewLibrary("importer", []string{"importer"})
	require.NotNil(t, importer)

	require.NoError(t, importer.ImportValueFromLib(lib, "NAME"))
	fake, ok := importer.ReadImportValueWithPkg(lib.Name, "NAME")
	require.True(t, ok)
	require.NotNil(t, fake)
	require.True(t, fake.IsUndefined(), "a missing export must bind a placeholder")

	builder := importer.GetAndCreateFunctionBuilder("", string(MainFunctionName))
	require.NotNil(t, builder)
	require.NotNil(t, builder.EmitReturn([]Value{fake}))
	require.NotEmpty(t, fake.GetUsers())

	// First drain: the library export is still the shared placeholder, so the
	// repair is not settled and the reference keeps pointing at the fake.
	drainProgramLazy(importer)
	current, ok := importer.ReadImportValueWithPkg(lib.Name, "NAME")
	require.True(t, ok)
	require.Same(t, fake, current)
	require.Len(t, importer.fixImportCallback, 1, "unresolved repair must stay queued")

	// The upstream publishes the real export after the importer was drained.
	libBuilder := lib.GetAndCreateFunctionBuilder(lib.PkgName, string(MainFunctionName))
	require.NotNil(t, libBuilder)
	real := libBuilder.EmitConstInst("real-export")
	require.NotNil(t, real)
	lib.SetExportValue("NAME", real)

	drainProgramLazy(importer)
	resolved, ok := importer.ReadImportValueWithPkg(lib.Name, "NAME")
	require.True(t, ok)
	require.Same(t, real, resolved)
	require.Empty(t, importer.fixImportCallback, "settled repair must be consumed")
	require.Empty(t, fake.GetUsers(), "users of the placeholder must be rebound")
}

// finalizeImportRepairs is the uniform close-out: it retries once and then
// drops the repairs the dependency graph never satisfied, so they do not
// retry on every later drain.
func TestFinalizeImportRepairsDropsUnresolved(t *testing.T) {
	prog := &Program{}
	var attempts atomic.Int64
	prog.appendFixImportCallback(func() bool {
		attempts.Add(1)
		return false
	})

	prog.finalizeImportRepairs()
	require.Equal(t, int64(1), attempts.Load(), "close-out must retry once")
	require.Empty(t, prog.fixImportCallback, "unresolved repairs must be dropped")

	drainProgramLazy(prog)
	require.Equal(t, int64(1), attempts.Load(), "dropped repairs must not retry")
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
	repair := func() bool {
		entered <- struct{}{}
		<-release
		return true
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
