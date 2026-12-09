package csharp

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func csEntryReachabilityFS() *filesys.VirtualFS {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/App/Program.cs", `
using Demo.Lib;

namespace Demo.App {
    class Program {
        static void Main() {
            Helper.Hello();
        }
    }
}
`)
	vf.AddFile("src/Lib/Helper.cs", `
namespace Demo.Lib {
    static class Helper {
        public static void Hello() {
            System.Console.WriteLine("hello");
        }
    }
}
`)
	vf.AddFile("src/Other/Other.cs", `
namespace Demo.Other {
    static class Other {
        public static void Run() {
            System.Console.WriteLine("other");
        }
    }
}
`)
	return vf
}

func csCompiledFiles(programs ssaapi.Programs) []string {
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

func csHasFile(files []string, suffix string) bool {
	for _, file := range files {
		if strings.HasSuffix(file, suffix) {
			return true
		}
	}
	return false
}

// TestCompileEntryReachabilityCSharp checks the namespace unit graph: a `using`
// edge keeps the used namespace and drops an unrelated one.
func TestCompileEntryReachabilityCSharp(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(csEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.CSHARP),
		ssaapi.WithFileSystemEntry("src/App/Program.cs"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, programs)

	files := csCompiledFiles(programs)
	require.True(t, csHasFile(files, "src/App/Program.cs"))
	require.True(t, csHasFile(files, "src/Lib/Helper.cs"), "used namespace must compile: %v", files)
	require.False(t, csHasFile(files, "src/Other/Other.cs"), "unused namespace must not compile: %v", files)
}

func TestCompileEntryReachabilityCSharpNoEntryCompilesAll(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(csEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.CSHARP),
	)
	require.NoError(t, err)
	files := csCompiledFiles(programs)
	require.True(t, csHasFile(files, "src/Lib/Helper.cs"))
	require.True(t, csHasFile(files, "src/Other/Other.cs"))
}
