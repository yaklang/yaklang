package ssaapi

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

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
