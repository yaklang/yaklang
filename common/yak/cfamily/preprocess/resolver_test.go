package preprocess

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
)

func TestIncludeSearchOrder(t *testing.T) {
	files := map[string]string{
		"src/conf.h": "int local;", "a/conf.h": "int from_a;", "b/conf.h": "int from_b;",
		"conf.h": "int root;", "nested/unique.h": "int unique;",
	}
	for _, cpp := range []bool{false, true} {
		for _, dirs := range [][]string{{"a", "b"}, {"b", "a"}} {
			p := inlineProject(t, PreprocessConfig{IncludeDirs: dirs, SkipSystemIncludes: true, ResolveProjectAngleIncludes: cpp}, files)
			out, err := p.PreprocessTU("src/main.c", "#include \"conf.h\"\n#include <conf.h>\n")
			require.NoError(t, err)
			require.Contains(t, out, "int local;")
			require.Contains(t, out, files[dirs[0]+"/conf.h"])
			require.NotContains(t, out, files[dirs[1]+"/conf.h"])
			require.NotContains(t, out, "int root;")
			_, ok := p.resolver.Resolve("wrong/unique.h", false, "main.c")
			require.False(t, ok)
		}
	}
}

func TestIncludeAliasesNeverOverwritePaths(t *testing.T) {
	for _, order := range [][]string{{"x.h", "include/x.h"}, {"include/x.h", "x.h"}} {
		fs := filesys.NewVirtualFs()
		r := BuildHeaderRegistry(fs)
		for _, name := range order {
			fs.AddFile(name, name)
			r.indexPath(fs, name, map[string]bool{".h": true})
		}
		require.Len(t, r.UniqueEntries(), 2)
		res := NewIncludeResolver(r, PreprocessConfig{IncludeDirs: []string{"include"}})
		for _, tc := range []struct {
			from  string
			angle bool
			want  string
		}{
			{"main.cpp", false, "x.h"},
			{"main.cpp", true, "include/x.h"},
			{"src/sub.cpp", false, "include/x.h"},
			{"src/sub.cpp", true, "include/x.h"},
		} {
			h, ok := res.ResolveHeader("x.h", tc.angle, tc.from)
			require.True(t, ok)
			require.Equal(t, tc.want, h.Path)
			require.Equal(t, tc.want, string(h.Content))
		}
	}
	p := inlineProject(t, PreprocessConfig{}, map[string]string{"a/x.h": "a", "b/x.h": "b"})
	_, ok := p.resolver.Resolve("x.h", false, "main.c")
	require.False(t, ok, "ambiguous fallback must not depend on registration order")
}

func TestIncludeResolvesUniqueProjectPathSuffix(t *testing.T) {
	p := inlineProject(t, PreprocessConfig{SkipSystemIncludes: true}, map[string]string{
		"Headers/GNUstepBase/GNUstep.h": "#define PICK(x) (x)\n",
		"main.m":                        "#import \"GNUstepBase/GNUstep.h\"\nint v = PICK(1);\n",
	})
	out, err := p.PreprocessTU("main.m", "#import \"GNUstepBase/GNUstep.h\"\nint v = PICK(1);\n")
	require.NoError(t, err)
	require.Contains(t, out, "int v = (1);")

	amb := inlineProject(t, PreprocessConfig{SkipSystemIncludes: true}, map[string]string{
		"a/X/Y.h": "#define PICK(x) (x)\n",
		"b/X/Y.h": "#define PICK(x) (x)\n",
		"main.m":  "#import \"X/Y.h\"\nint v = PICK(1);\n",
	})
	out, err = amb.PreprocessTU("main.m", "#import \"X/Y.h\"\nint v = PICK(1);\n")
	require.NoError(t, err)
	require.Contains(t, out, "PICK(1)")
}

func TestInstalledHeaderIncludesSibling(t *testing.T) {
	const main = "#include \"api/public.h\"\nint value = FROM_COMMON;\n"
	const entry = "#include <sdk/common.h>\n"
	cfg := PreprocessConfig{SkipSystemIncludes: true, IncludeDirs: []string{"build/include"}}
	headers := map[string]string{
		"src/api/public.h": entry,
		"src/api/common.h": "#define FROM_COMMON 12\n",
	}
	check := func(want string) {
		t.Helper()
		p := inlineProject(t, cfg, headers)
		out, err := p.PreprocessTU("src/main.c", main)
		require.NoError(t, err)
		require.Contains(t, out, "int value = "+want+";")
	}
	// SDK installers may copy a set of public headers into a named
	// directory. The checked-out tree only has the source siblings.
	check("12")
	p := inlineProject(t, cfg, headers)
	_, ok := p.resolver.Resolve("sdk/common.h", true, "src/api/main.c")
	require.False(t, ok, "a source file is not an installed public header")
	_, ok = p.resolver.Resolve("sdk/common.h", false, "src/api/public.h")
	require.False(t, ok, "do not drop an explicit quoted directory")
	headers["other/common.h"] = "#define FROM_COMMON 13\n"
	check("FROM_COMMON")
	delete(headers, "other/common.h")
	ext := filesys.NewVirtualFs()
	ext.AddFile("sdk/common.h", "#define FROM_COMMON 14\n")
	cfg.ExternalIncludeFS = []fi.FileSystem{ext}
	check("14")
	headers["build/include/sdk/common.h"] = "#define FROM_COMMON 15\n"
	check("15")
}
