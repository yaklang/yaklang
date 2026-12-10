package python2ssa_test

import (
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type programGCCanary struct{ _ [64]byte }

func TestPythonImportGuardCyclicAndProgramGC(t *testing.T) {
	t.Run("cyclic imports terminate cleanly", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		vf.AddFile("a.py", "from b import fb\ndef fa():\n    return fb()\n")
		vf.AddFile("b.py", "from a import fa\ndef fb():\n    return 42\n")

		progs, err := ssaapi.ParseProjectWithFS(vf,
			ssaapi.WithLanguage(ssaconfig.PYTHON),
			ssaconfig.WithCompileConcurrency(2),
			ssaconfig.WithCompileMemoryCompile(true),
		)
		require.NoError(t, err)
		require.NotEmpty(t, progs)
		require.NotNil(t, progs[0].Program)
		require.NotEmpty(t, progs[0].Ref("fa"))
		require.NotEmpty(t, progs[0].Ref("fb"))
	})

	t.Run("completed program with import fallback is garbage collected", func(t *testing.T) {
		var finalized atomic.Bool
		compileAndDrop := func() {
			vf := filesys.NewVirtualFs()
			vf.AddFile("main.py", "import mod_a\nimport mod_b\nres = mod_a.fa() + mod_b.fb()\n")
			vf.AddFile("mod_a.py", "from mod_b import fb\ndef fa():\n    return fb() + 1\n")
			vf.AddFile("mod_b.py", "from mod_a import fa\ndef fb():\n    return 10\n")

			progs, err := ssaapi.ParseProjectWithFS(vf,
				ssaapi.WithLanguage(ssaconfig.PYTHON),
				ssaconfig.WithCompileConcurrency(2),
				ssaconfig.WithCompileMemoryCompile(true),
			)
			require.NoError(t, err)
			require.NotEmpty(t, progs)
			require.NotNil(t, progs[0].Program)

			canary := new(programGCCanary)
			runtime.SetFinalizer(canary, func(*programGCCanary) {
				finalized.Store(true)
			})
			progs[0].Program.AnalysisCache.Store("gc-canary", canary)
			progName := progs[0].GetProgramName()
			runtime.KeepAlive(progs)
			// ParseProjectWithFS registers compiled programs in ssaapi.ProgramCache (capacity 10);
			// evict the entry so the test isolates runtime/import-guard retention on the Program.
			ssaapi.ProgramCache.Remove(progName)
		}

		compileAndDrop()

		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			runtime.GC()
			runtime.Gosched()
			if finalized.Load() {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		require.True(t, finalized.Load(), "completed *ssa.Program should be reclaimed by GC (check AnalysisCache / global import guards)")
	})
}
