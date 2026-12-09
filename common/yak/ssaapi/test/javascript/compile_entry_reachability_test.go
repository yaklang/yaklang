package javascript

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func jsEntryReachabilityFS() *filesys.VirtualFS {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/app/main.ts", `
import { hello } from "../lib/util";

hello();
`)
	vf.AddFile("src/lib/util.ts", `
export function hello() {
    console.log("hello");
}
`)
	vf.AddFile("src/other/other.ts", `
export function other() {
    console.log("other");
}
`)
	return vf
}

func jsCompiledFiles(programs ssaapi.Programs) []string {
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

func jsHasFile(files []string, suffix string) bool {
	for _, file := range files {
		if strings.HasSuffix(file, suffix) {
			return true
		}
	}
	return false
}

// TestCompileEntryReachabilityTypeScript checks the module import closure for
// the typescript frontend, which also serves JavaScript.
func TestCompileEntryReachabilityTypeScript(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(jsEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.TS),
		ssaapi.WithFileSystemEntry("src/app/main.ts"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, programs)

	files := jsCompiledFiles(programs)
	require.True(t, jsHasFile(files, "src/app/main.ts"))
	require.True(t, jsHasFile(files, "src/lib/util.ts"), "imported module must compile: %v", files)
	require.False(t, jsHasFile(files, "src/other/other.ts"), "unreachable module must not compile: %v", files)

	require.NotEmpty(t, programs[0].Ref("hello"), "imported symbol must survive the cut")
}

func TestCompileEntryReachabilityTypeScriptNoEntryCompilesAll(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(jsEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.TS),
	)
	require.NoError(t, err)
	files := jsCompiledFiles(programs)
	require.True(t, jsHasFile(files, "src/lib/util.ts"))
	require.True(t, jsHasFile(files, "src/other/other.ts"))
}
