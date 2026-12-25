package ssaapi

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func bashEntryReachabilityFS() *filesys.VirtualFS {
	vf := filesys.NewVirtualFs()
	vf.AddFile("scripts/main.sh", `
#!/bin/bash
source ./lib.sh

echo "$GREETING"
`)
	vf.AddFile("scripts/lib.sh", `#!/bin/bash
GREETING="hello"
`)
	vf.AddFile("scripts/unrelated.sh", `#!/bin/bash
echo "unrelated"
`)
	return vf
}

func bashCompiledFiles(programs ssaapi.Programs) []string {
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

func bashHasFile(files []string, suffix string) bool {
	for _, file := range files {
		if strings.HasSuffix(file, suffix) {
			return true
		}
	}
	return false
}

// TestCompileEntryReachabilityBashUsesStaticSourceGraph verifies the Bash
// frontend's complete static graph: literal source/operands resolve to project
// scripts, so entry reachability keeps sourced files and prunes unrelated ones.
func TestCompileEntryReachabilityBashUsesStaticSourceGraph(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(bashEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.BASH),
		ssaapi.WithFileSystemEntry("scripts/main.sh"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, programs)

	files := bashCompiledFiles(programs)
	require.True(t, bashHasFile(files, "scripts/main.sh"))
	require.True(t, bashHasFile(files, "scripts/lib.sh"), "static source graph must keep sourced files: %v", files)
	require.False(t, bashHasFile(files, "scripts/unrelated.sh"), "static source graph must prune unrelated units: %v", files)
}

func TestCompileEntryReachabilityBashDynamicSourceKeepsAll(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("scripts/main.sh", "source \"$LIB_PATH\"\necho ok\n")
	vf.AddFile("scripts/lib.sh", "GREETING=hello\n")
	vf.AddFile("scripts/unrelated.sh", "echo unrelated\n")
	programs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.BASH),
		ssaapi.WithFileSystemEntry("scripts/main.sh"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, programs)

	files := bashCompiledFiles(programs)
	require.True(t, bashHasFile(files, "scripts/main.sh"))
	require.True(t, bashHasFile(files, "scripts/lib.sh"), "dynamic source fallback must keep every unit: %v", files)
	require.True(t, bashHasFile(files, "scripts/unrelated.sh"), "dynamic source fallback must keep every unit: %v", files)
}
