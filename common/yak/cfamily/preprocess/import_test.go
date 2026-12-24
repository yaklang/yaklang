package preprocess

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
)

func TestParseIncludePathAcceptsImport(t *testing.T) {
	path, system, ok := ParseIncludePath(`#import "Foo.h"`)
	require.True(t, ok)
	require.False(t, system)
	require.Equal(t, "Foo.h", path)

	path, system, ok = ParseIncludePath(`  #import <Foundation/Foundation.h>`)
	require.True(t, ok)
	require.True(t, system)
	require.Equal(t, "Foundation/Foundation.h", path)

	_, _, ok = ParseIncludePath(`#imported "Foo.h"`)
	require.False(t, ok)
}

func TestPreprocessTUInlinesImport(t *testing.T) {
	fs := filesys.NewVirtualFs()
	fs.AddFile("Foo.h", "#pragma once\n@interface Foo : NSObject\n@end\n")
	fs.AddFile("main.m", "#import \"Foo.h\"\nint main(void) { return 0; }\n")
	project := BuildProject(fs, PreprocessConfig{
		InlineProjectHeaders: true,
		HeaderExtensions:     []string{".h"},
	})
	out, err := project.PreprocessTU("main.m", "#import \"Foo.h\"\nint main(void) { return 0; }\n")
	require.NoError(t, err)
	require.Contains(t, out, "@interface Foo : NSObject")
	require.Contains(t, out, "int main(void)")
	require.NotContains(t, out, "#import")
}

func TestPreprocessTUExpandsMacroCallSplitAcrossNewline(t *testing.T) {
	fs := filesys.NewVirtualFs()
	fs.AddFile("Shader.h", `#define STRINGIZE(x) #x
#define STRINGIZE2(x) STRINGIZE(x)
#define SHADER_STRING(text) @ STRINGIZE2(text)
`)
	fs.AddFile("main.m", "#import \"Shader.h\"\nNSString *s = SHADER_STRING\n(\nint x;\n);\n")
	project := BuildProject(fs, PreprocessConfig{
		InlineProjectHeaders: true,
		HeaderExtensions:     []string{".h"},
	})
	out, err := project.PreprocessTU("main.m", "#import \"Shader.h\"\nNSString *s = SHADER_STRING\n(\nint x;\n);\n")
	require.NoError(t, err)
	require.NotContains(t, out, "SHADER_STRING")
	require.Contains(t, out, `@ "int x;"`)
}
