package java

import (
	"path"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func entryReachabilityJavaFS() *filesys.VirtualFS {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/a/A.java", `
package a;
import b.B;
public class A {
    public static void main(String[] args) {
        B.b();
    }
}
`)
	vf.AddFile("src/b/B.java", `
package b;
public class B {
    public static void b() {
        println("from-b");
    }
}
`)
	vf.AddFile("src/c/C.java", `
package c;
public class C {
    public static void c() {
        println("from-c");
    }
}
`)
	return vf
}

func compiledUnitKeys(t *testing.T, programs ssaapi.Programs) []string {
	t.Helper()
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

func compiledFileList(t *testing.T, programs ssaapi.Programs) []string {
	t.Helper()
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

func hasFileSuffix(files []string, suffix string) bool {
	for _, file := range files {
		if strings.HasSuffix(file, suffix) {
			return true
		}
	}
	return false
}

func TestCompileEntryReachabilityJavaSingleEntry(t *testing.T) {
	vf := entryReachabilityJavaFS()
	programs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.JAVA),
		ssaapi.WithFileSystemEntry("src/a/A.java"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, programs)

	require.Equal(t, []string{"java:a", "java:b"}, compiledUnitKeys(t, programs))
	files := compiledFileList(t, programs)
	require.True(t, hasFileSuffix(files, "src/a/A.java"), "entry file must compile: %v", files)
	require.True(t, hasFileSuffix(files, "src/b/B.java"), "imported package must compile: %v", files)
	require.False(t, hasFileSuffix(files, "src/c/C.java"), "unreachable package must not compile: %v", files)

	// Cross-package symbol stays resolvable: A calls B.b().
	sf, err := programs[0].SyntaxFlowWithError(`B.b() as $call`)
	require.NoError(t, err)
	require.NotEmpty(t, sf.GetValues("call"))
}

func TestCompileEntryReachabilityJavaMultiEntry(t *testing.T) {
	vf := entryReachabilityJavaFS()
	programs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.JAVA),
		ssaapi.WithFileSystemEntry("src/a/A.java,src/c/C.java"),
	)
	require.NoError(t, err)

	require.Equal(t, []string{"java:a", "java:b", "java:c"}, compiledUnitKeys(t, programs))
	files := compiledFileList(t, programs)
	for _, want := range []string{"src/a/A.java", "src/b/B.java", "src/c/C.java"} {
		require.True(t, hasFileSuffix(files, want), "%s must compile: %v", want, files)
	}
}

func TestCompileEntryReachabilityJavaPackageEntry(t *testing.T) {
	vf := entryReachabilityJavaFS()
	programs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.JAVA),
		ssaapi.WithFileSystemEntry("b"),
	)
	require.NoError(t, err)
	require.Equal(t, []string{"java:b"}, compiledUnitKeys(t, programs))
}

func TestCompileEntryReachabilityJavaNoEntryCompilesAll(t *testing.T) {
	vf := entryReachabilityJavaFS()
	programs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.JAVA),
	)
	require.NoError(t, err)
	require.Equal(t, []string{"java:a", "java:b", "java:c"}, compiledUnitKeys(t, programs))
	files := compiledFileList(t, programs)
	for _, want := range []string{"src/a/A.java", "src/b/B.java", "src/c/C.java"} {
		require.True(t, hasFileSuffix(files, want), "%s must compile without an entry: %v", want, files)
	}
}

func TestCompileEntryReachabilityJavaUnknownEntry(t *testing.T) {
	vf := entryReachabilityJavaFS()
	_, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.JAVA),
		ssaapi.WithFileSystemEntry("src/absent/Missing.java"),
	)
	require.ErrorIs(t, err, ssaapi.ErrNoFoundCompiledFile)
}

func TestCompileEntryReachabilityJavaProgramPath(t *testing.T) {
	vf := entryReachabilityJavaFS()
	programs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.JAVA),
		ssaapi.WithProgramPath("src"),
		ssaapi.WithFileSystemEntry(path.Join("a", "A.java")),
	)
	require.NoError(t, err)
	require.Equal(t, []string{"java:a", "java:b"}, compiledUnitKeys(t, programs))
}

// A Spring Boot launcher imports nothing from its own project: the reachable
// set comes from component scanning. The Java graph encodes that convention,
// so the application's own package tree must survive the cut.
func TestCompileEntryReachabilityJavaSpringBootScan(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/app/Application.java", `
package app;
@SpringBootApplication
public class Application {
    public static void main(String[] args) {}
}
`)
	vf.AddFile("src/app/web/Controller.java", `
package app.web;
public class Controller {
    public void handle() {}
}
`)
	vf.AddFile("src/other/Other.java", `
package other;
public class Other {}
`)
	programs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.JAVA),
		ssaapi.WithFileSystemEntry("src/app/Application.java"),
	)
	require.NoError(t, err)
	require.Equal(t, []string{"java:app", "java:app.web"}, compiledUnitKeys(t, programs))
}

func TestCompileEntryReachabilityJavaDirectoryEntry(t *testing.T) {
	vf := entryReachabilityJavaFS()
	programs, err := ssaapi.ParseProjectWithFS(vf,
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.JAVA),
		ssaapi.WithFileSystemEntry("src/a"),
	)
	require.NoError(t, err)
	require.Equal(t, []string{"java:a", "java:b"}, compiledUnitKeys(t, programs))
}

func TestCompileEntryReachabilityJavaMultilinePackageAndImport(t *testing.T) {
	const helperBody = `public class Helper { public static String value() { return "ok"; } }`
	const mainBody = `public class Main { public static void main(String[] args) { Helper.value(); } }`
	cases := []struct {
		name   string
		helper string
		main   string
	}{
		{
			name:   "single-line-control",
			helper: "package lib;\n" + helperBody + "\n",
			main:   "package app;\nimport lib.Helper;\n" + mainBody + "\n",
		},
		{
			name:   "lf-multiline",
			helper: "package\nlib;\n" + helperBody + "\n",
			main:   "package app;\nimport\nlib.Helper\n;\n" + mainBody + "\n",
		},
		{
			name:   "crlf-multiline",
			helper: "package\r\nlib;\r\n" + helperBody + "\r\n",
			main:   "package app;\r\nimport\r\nlib.Helper\r\n;\r\n" + mainBody + "\r\n",
		},
		{
			name:   "form-feed",
			helper: "package\flib;\f" + helperBody + "\n",
			main:   "package\fapp;\fimport\flib.Helper\f;\f" + mainBody + "\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vf := filesys.NewVirtualFs()
			vf.AddFile("lib/Helper.java", tc.helper)
			vf.AddFile("app/Main.java", tc.main)
			runs := []struct {
				name string
				opts []ssaconfig.Option
			}{
				{name: "full"},
				{name: "entry", opts: []ssaconfig.Option{ssaapi.WithFileSystemEntry("app/Main.java")}},
			}
			for _, run := range runs {
				t.Run(run.name, func(t *testing.T) {
					opts := []ssaconfig.Option{
						ssaapi.WithMemory(),
						ssaapi.WithLanguage(ssaconfig.JAVA),
					}
					opts = append(opts, run.opts...)
					programs, err := ssaapi.ParseProjectWithFS(vf, opts...)
					require.NoError(t, err)
					require.NotEmpty(t, programs)
					require.Equal(t, []string{"java:app", "java:lib"}, compiledUnitKeys(t, programs))
					files := compiledFileList(t, programs)
					require.True(t, hasFileSuffix(files, "app/Main.java"), "entry file must compile: %v", files)
					require.True(t, hasFileSuffix(files, "lib/Helper.java"), "imported package must compile: %v", files)
					sf, err := programs[0].SyntaxFlowWithError(`Helper.value() as $call`)
					require.NoError(t, err)
					require.NotEmpty(t, sf.GetValues("call"))
				})
			}
		})
	}
}
