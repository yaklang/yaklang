package python

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func pyEntryReachabilityFS() *filesys.VirtualFS {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/app/main.py", `
from pkg.util.util import hello

hello()
`)
	vf.AddFile("src/pkg/util/util.py", `
def hello():
    print("hello")
`)
	vf.AddFile("src/pkg/other/other.py", `
def other():
    print("other")
`)
	return vf
}

func pyCompiledFiles(programs ssaapi.Programs) []string {
	seen := make(map[string]struct{})
	for _, prog := range programs {
		for file := range prog.Program.FileList {
			seen[file] = struct{}{}
		}
	}
	files := make([]string, 0, len(seen))
	for file := range seen {
		files = append(files, file)
	}
	sort.Strings(files)
	return files
}

func pyHasFile(files []string, suffix string) bool {
	for _, file := range files {
		if strings.HasSuffix(file, suffix) {
			return true
		}
	}
	return false
}

// TestCompileEntryReachabilityPython checks that an import closure keeps the
// imported module and drops an unrelated package, and that the imported symbol
// still resolves in the pruned program.
func TestCompileEntryReachabilityPython(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(pyEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.PYTHON),
		ssaapi.WithFileSystemEntry("src/app/main.py"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, programs)

	files := pyCompiledFiles(programs)
	require.True(t, pyHasFile(files, "src/app/main.py"))
	require.True(t, pyHasFile(files, "src/pkg/util/util.py"), "imported module must compile: %v", files)
	require.False(t, pyHasFile(files, "src/pkg/other/other.py"), "unreachable module must not compile: %v", files)

	require.NotEmpty(t, programs[0].Ref("hello"), "cross-module symbol must survive the cut")
}

func TestCompileEntryReachabilityPythonNoEntryCompilesAll(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(pyEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.PYTHON),
	)
	require.NoError(t, err)
	files := pyCompiledFiles(programs)
	require.True(t, pyHasFile(files, "src/app/main.py"))
	require.True(t, pyHasFile(files, "src/pkg/util/util.py"))
	require.True(t, pyHasFile(files, "src/pkg/other/other.py"))
}
