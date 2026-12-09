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

// TestCompileEntryReachabilityBashFallsBackToFullCompile pins the explicit
// fallback: bash `source` operands are shell-expanded, so the frontend reports
// an incomplete dependency graph and the engine must keep every unit even when
// entry files are configured. A regression here would silently drop sourced
// files.
func TestCompileEntryReachabilityBashFallsBackToFullCompile(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(bashEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.BASH),
		ssaapi.WithFileSystemEntry("scripts/main.sh"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, programs)

	files := bashCompiledFiles(programs)
	require.True(t, bashHasFile(files, "scripts/main.sh"))
	require.True(t, bashHasFile(files, "scripts/lib.sh"), "fallback must keep sourced files: %v", files)
	require.True(t, bashHasFile(files, "scripts/unrelated.sh"), "fallback must keep every unit: %v", files)
}
