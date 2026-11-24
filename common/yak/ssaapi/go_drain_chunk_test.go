package ssaapi

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Go groups files by directory, but library Programs use the declared package
// name. Thus the first drain of "shared" is not its last emitting unit.
func TestGoDrainSharedLibraryAcrossBatches(t *testing.T) {
	t.Setenv(compileUnitBatchMinFilesEnv, "1")
	t.Setenv(compileUnitBatchMinBytesEnv, "0")
	t.Setenv(compileUnitBatchMaxFilesEnv, "1")
	fs := filesys.NewVirtualFs()
	fs.AddFile("a/a.go", `package shared
 type Reader interface { Read() string }
 type first struct{}
 func (first) Read() string { return "method" }
 func A() { println("first-unit") }`)
	fs.AddFile("b/b.go", `package shared
 func B() { println("second-unit") }`)
	for _, size := range []string{"0", "1"} {
		t.Run("chunk="+size, func(t *testing.T) {
			t.Setenv("YAK_SSA_DRAIN_CHUNK", size)
			trace := filepath.Join(t.TempDir(), "drains.txt")
			t.Setenv("YAK_SSA_DRAIN_CHUNK_STATS", trace)
			name := uuid.NewString()
			t.Cleanup(func() { ProgramCache.Remove(name); ssadb.DeleteProgram(ssadb.GetDB(), name) })
			_, err := ParseProjectWithFS(fs, WithLanguage(ssaconfig.GO), WithProgramName(name),
				ssaconfig.WithCompileConcurrency(1), ssaconfig.WithCompileIrCacheTTL(time.Hour))
			require.NoError(t, err)
			if size != "0" {
				data, err := os.ReadFile(trace)
				require.NoError(t, err)
				// One chunk-start per compile unit: the two directories of
				// package "shared" must drain separately, or the second unit
				// would never see the first one's exported IR.
				require.GreaterOrEqual(t, strings.Count(string(data), `chunk-start program="shared"`), 2)
			}
			ProgramCache.Remove(name)
			loaded, err := FromDatabase(name)
			require.NoError(t, err)
			r, err := loaded.SyntaxFlowWithError(`println(* as $source) as $call`)
			require.NoError(t, err)
			require.Len(t, r.GetValues("call"), 2)
			var sources []string
			for _, v := range r.GetValues("source") {
				sources = append(sources, v.String())
			}
			require.ElementsMatch(t, []string{`"first-unit"`, `"second-unit"`}, sources)
		})
	}
}

// read exercises call return flow after a DB reload; update needs a lexical
// capture and a branch merge. Check actual source values, not only row counts.
func TestGoDrainChunkPreservesReloadedFlow(t *testing.T) {
	fs := filesys.NewVirtualFs()
	fs.AddFile("p/model.go", `package p
func read(flag bool) string {
 x := "left"
 if flag { x = "right" }
 return x
}
func consume(s string) {}
func update(flag bool) {
 x := "initial"
 change := func() { x = read(flag) }
 change()
 consume(x)
}`)
	var reference []string
	for _, size := range []string{"0", "1", "256"} {
		t.Run(size, func(t *testing.T) {
			t.Setenv("YAK_SSA_DRAIN_CHUNK", size)
			stats := filepath.Join(t.TempDir(), "chunks.log")
			t.Setenv("YAK_SSA_DRAIN_CHUNK_STATS", stats)
			name := uuid.NewString()
			t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
			_, err := ParseProjectWithFS(fs, WithLanguage(ssaconfig.GO), WithProgramName(name),
				ssaconfig.WithCompileConcurrency(1), ssaconfig.WithCompileIrCacheTTL(time.Hour))
			require.NoError(t, err)
			if size != "0" {
				data, err := os.ReadFile(stats)
				require.NoError(t, err)
				require.Contains(t, string(data), " flush ", "exercise the scheduler checkpoint, not only the fallback")
			}
			p, err := FromDatabase(name)
			require.NoError(t, err)
			r, err := p.SyntaxFlowWithError(`consume(* #-> * as $source)`)
			require.NoError(t, err)
			var sources []string
			for _, v := range r.GetValues("source") {
				sources = append(sources, v.String())
			}
			sort.Strings(sources)
			require.Contains(t, sources, `"left"`)
			require.Contains(t, sources, `"right"`)
			if reference == nil {
				reference = sources
			} else {
				require.Equal(t, reference, sources)
			}
		})
	}
}
