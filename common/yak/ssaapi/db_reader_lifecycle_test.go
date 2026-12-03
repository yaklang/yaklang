package ssaapi_test

import (
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type dbReaderCanary struct {
	_ [64]byte
}

func TestDBLoadedProgramReaderLifecycleAndGC(t *testing.T) {
	progName := "db-reader-gc-" + uuid.NewString()
	t.Cleanup(func() {
		ssaapi.ProgramCache.Remove(progName)
		ssadb.DeleteProgram(ssadb.GetDB(), progName)
	})

	func() {
		vf := filesys.NewVirtualFs()
		vf.AddFile("app.py", "def sink(v):\n    return v\n\ndef entry(user):\n    x = user + '_tag'\n    return sink(x)\n")

		compiled, err := ssaapi.ParseProjectWithFS(vf,
			ssaapi.WithLanguage(ssaconfig.PYTHON),
			ssaapi.WithProgramName(progName),
		)
		require.NoError(t, err)
		require.NotEmpty(t, compiled)
		compiled[0].Close()
		ssaapi.ProgramCache.Remove(progName)
	}()

	runtime.GC()
	runtime.GC()
	baseG := runtime.NumGoroutine()

	var r1Finalized, r2Finalized atomic.Bool

	loadAndQuery := func(finalized *atomic.Bool) *ssaapi.Program {
		r, err := ssaapi.FromDatabase(progName)
		require.NoError(t, err)
		require.NotNil(t, r)
		require.NotNil(t, r.Program)
		require.Equal(t, ssa.ProgramCacheDBRead, r.Program.DatabaseKind)
		ssaapi.ProgramCache.Remove(progName)

		res, err := r.SyntaxFlowWithError(`sink(* as $arg)`, ssaapi.QueryWithNoFinalize())
		require.NoError(t, err)
		require.NotNil(t, res)
		require.NotEmpty(t, res.GetValues("arg"))

		canary := new(dbReaderCanary)
		runtime.SetFinalizer(canary, func(*dbReaderCanary) { finalized.Store(true) })
		r.Program.AnalysisCache.Store("gc-canary", canary)
		return r
	}

	// Keep r2 alive in a separate scope while r1 is created, queried, and dropped
	// inside its own frame so no dead stack slot in the outer function pins r1.
	var r2 *ssaapi.Program
	func() {
		r1 := loadAndQuery(&r1Finalized)
		r2 = loadAndQuery(&r2Finalized)
		require.NotSame(t, r1, r2)
	}()

	deadline1 := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline1) {
		runtime.GC()
		runtime.Gosched()
		if r1Finalized.Load() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	require.True(t, r1Finalized.Load(), "dropped DB reader r1 should be garbage collected")
	require.False(t, r2.Program.Cache.IsClosed(), "active DB reader r2 must stay open after r1 is dropped")

	func() {
		res2After, err := r2.SyntaxFlowWithError(`sink(* as $arg)`, ssaapi.QueryWithNoFinalize())
		require.NoError(t, err)
		require.NotNil(t, res2After)
		require.NotEmpty(t, res2After.GetValues("arg"))
	}()
	runtime.KeepAlive(r2)

	// Drop the last reader r2 inside an inner scope? Nil r2 and clear via helper frame.
	r2 = nil
	deadline2 := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline2) {
		runtime.GC()
		runtime.Gosched()
		if r2Finalized.Load() && runtime.NumGoroutine() <= baseG+8 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	require.True(t, r2Finalized.Load(), "last dropped DB reader r2 should be garbage collected")
	require.LessOrEqual(t, runtime.NumGoroutine(), baseG+8,
		"DB-loaded Program readers leaked goroutines: base=%d current=%d", baseG, runtime.NumGoroutine())
}
