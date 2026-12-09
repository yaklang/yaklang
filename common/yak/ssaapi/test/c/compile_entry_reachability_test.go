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

func cEntryReachabilityFS() *filesys.VirtualFS {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/app/main.c", `
#include "../lib/util.h"

int main() {
    return hello();
}
`)
	vf.AddFile("src/lib/util.h", `
int hello();
`)
	vf.AddFile("src/lib/util.c", `
#include "util.h"

int hello() {
    return 1;
}
`)
	vf.AddFile("src/other/other.c", `
int other() {
    return 2;
}
`)
	return vf
}

func cCompiledFiles(programs ssaapi.Programs) []string {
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

func cHasFile(files []string, suffix string) bool {
	for _, file := range files {
		if strings.HasSuffix(file, suffix) {
			return true
		}
	}
	return false
}

// TestCompileEntryReachabilityC checks the #include closure: the included
// header and its implementation unit stay, an unrelated translation unit is
// dropped.
func TestCompileEntryReachabilityC(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(cEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.C),
		ssaapi.WithFileSystemEntry("src/app/main.c"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, programs)

	files := cCompiledFiles(programs)
	require.True(t, cHasFile(files, "src/app/main.c"))
	// The header is preprocessed into the including translation unit, so it is
	// not a compiled file of its own; the unit that owns it is what must stay.
	require.True(t, cHasFile(files, "src/lib/util.c"), "unit that owns the included header must compile: %v", files)
	require.False(t, cHasFile(files, "src/other/other.c"), "unreachable translation unit must not compile: %v", files)

	require.NotEmpty(t, programs[0].Ref("hello"), "included symbol must survive the cut")
}

func TestCompileEntryReachabilityCNoEntryCompilesAll(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(cEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.C),
	)
	require.NoError(t, err)
	files := cCompiledFiles(programs)
	require.True(t, cHasFile(files, "src/lib/util.c"))
	require.True(t, cHasFile(files, "src/other/other.c"))
}
