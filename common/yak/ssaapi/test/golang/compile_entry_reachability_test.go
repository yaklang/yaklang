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

func goEntryReachabilityFS() *filesys.VirtualFS {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/go.mod", "module example.com/demo\n\ngo 1.20\n")
	vf.AddFile("src/cmd/app/main.go", `
package main

import "example.com/demo/pkg/util"

func main() {
	util.Hello()
}
`)
	vf.AddFile("src/pkg/util/util.go", `
package util

func Hello() {
	println("hello")
}
`)
	vf.AddFile("src/pkg/other/other.go", `
package other

func Other() {
	println("other")
}
`)
	return vf
}

func goCompiledUnitKeys(programs ssaapi.Programs) []string {
	seen := make(map[string]struct{})
	for _, prog := range programs {
		for _, unit := range prog.Program.CompileUnits {
			seen[unit.Key] = struct{}{}
		}
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func goCompiledFiles(programs ssaapi.Programs) []string {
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

func goHasSuffix(files []string, suffix string) bool {
	for _, file := range files {
		if strings.HasSuffix(file, suffix) {
			return true
		}
	}
	return false
}

func TestCompileEntryReachabilityGoSingleEntry(t *testing.T) {
	vf := goEntryReachabilityFS()
	programs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.GO),
		ssaapi.WithFileSystemEntry("src/cmd/app/main.go"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, programs)

	keys := goCompiledUnitKeys(programs)
	require.Contains(t, keys, "dir:src/cmd/app")
	require.Contains(t, keys, "dir:src/pkg/util")
	require.NotContains(t, keys, "dir:src/pkg/other")

	files := goCompiledFiles(programs)
	require.True(t, goHasSuffix(files, "src/cmd/app/main.go"))
	require.True(t, goHasSuffix(files, "src/pkg/util/util.go"))
	require.False(t, goHasSuffix(files, "src/pkg/other/other.go"), "unreachable package must not compile: %v", files)
}

func TestCompileEntryReachabilityGoNoEntryCompilesAll(t *testing.T) {
	vf := goEntryReachabilityFS()
	programs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.GO),
	)
	require.NoError(t, err)
	keys := goCompiledUnitKeys(programs)
	require.Contains(t, keys, "dir:src/cmd/app")
	require.Contains(t, keys, "dir:src/pkg/util")
	require.Contains(t, keys, "dir:src/pkg/other")
}
