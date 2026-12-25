package preprocess

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
)

func inlineProject(t *testing.T, cfg PreprocessConfig, headers map[string]string) *CPreprocessProject {
	t.Helper()
	fs := filesys.NewVirtualFs()
	for name, body := range headers {
		fs.AddFile(name, body)
	}
	cfg.InlineProjectHeaders = true
	cfg.ExternalIncludeDirs = []string{}
	p := BuildProject(fs, cfg)
	t.Cleanup(func() { require.NoError(t, p.Close()) })
	return p
}

func TestMissingBuildDefineKeepsSymbol(t *testing.T) {
	const src = `#ifndef SDK_PATH
# error "SDK_PATH is required"
# define SDK_PATH
#endif
#ifndef SDK_PATH
int missing;
#endif
#define EMPTY
#ifndef OTHER
#error "OTHER missing"
#define MARKER
#endif
#if 0
#ifndef OFF
#error "OFF missing"
#define OFF
#endif
#endif
const char *paths[] = { SDK_PATH, EMPTY MARKER "fallback" };
#ifdef OFF
int inactive;
#endif
int fallback(void) {
    int result = 0;
#ifdef MARKER
    result = 1;
#else
    result = 2;
#endif
    return result;
}`
	for _, configured := range []bool{false, true} {
		input := src
		if configured {
			input = "#define SDK_PATH \"configured\"\n" + src
		}
		p := inlineProject(t, PreprocessConfig{}, nil)
		out, err := p.PreprocessTU("main.cpp", input)
		require.NoError(t, err)
		require.NotContains(t, out, "int missing")
		require.NotContains(t, out, "int inactive")
		require.NotContains(t, out, "EMPTY")
		require.NotContains(t, out, "MARKER")
		require.Contains(t, out, "if (!__yak_defined_OTHER) {")
		require.Contains(t, out, "result = 1;")
		require.Contains(t, out, "result = 2;")
		if configured {
			require.Contains(t, out, `{ "configured",`)
			require.NotContains(t, out, "SDK_PATH is required")
		} else {
			require.Contains(t, out, "{ SDK_PATH,")
			require.Contains(t, out, "SDK_PATH is required")
		}
	}
}

func TestIncludeLifetime(t *testing.T) {
	p := inlineProject(t, PreprocessConfig{Defines: map[string]string{"LOCK": "1"}}, map[string]string{
		"once.h": `#if 0
#pragma once
#endif
#ifdef NOW
#pragma once /* effective from here */
#endif
int SLOT;
`,
		"guard.h": `#if !defined(LOCK)
#define LOCK
int guarded;
#endif
`,
		"unlock.h": "#undef LOCK\n",
	})
	for _, name := range []string{"one.c", "two.c"} {
		out, err := p.PreprocessTU(name, `#define SLOT before
#include "once.h"
#undef SLOT
#define SLOT during
#define NOW
#include "./once.h"
#undef SLOT
#define SLOT after
#include "sub/../once.h"
#include "guard.h"
#include "unlock.h"
#include "guard.h"
#include "guard.h"
#undef LOCK
#include "guard.h"
`)
		require.NoError(t, err)
		require.Contains(t, out, "int before;")
		require.Contains(t, out, "int during;")
		require.NotContains(t, out, "int after;")
		require.Equal(t, 2, strings.Count(out, "int guarded;"), name)
	}
	require.Equal(t, "1", p.config.Defines["LOCK"])
}

func TestIncludeGuardRequiresWholeFile(t *testing.T) {
	for _, body := range []string{
		"#ifndef G\n#define G\n#else\nint second;\n#endif",
		"#ifndef G\n#define G\n#elif 1\nint second;\n#endif",
		"#ifndef G\n#define G\n#endif\n/*\n*/ int SLOT;",
		"const char *label = R\"x(\n#pragma once\n)x\";\nint SLOT;",
		"/*\n#pragma once\n*/\nint SLOT;",
		"#pragma on/**/ce\nint SLOT;",
	} {
		p := inlineProject(t, PreprocessConfig{}, map[string]string{"body.h": body})
		out, err := p.PreprocessTU("a.cpp", "#define SLOT first\n#include \"body.h\"\n#undef SLOT\n#define SLOT second\n#include \"body.h\"")
		require.NoError(t, err)
		require.Equal(t, 1, strings.Count(out, "int second;"), body)
	}
}

func TestIncludeBudgetCountsExpandedBodies(t *testing.T) {
	const leaf = "int field;\n"
	headers := map[string]string{
		"leaf.h":  leaf,
		"guard.h": "#ifndef G\n#define G\n#include \"guard.h\"\n#endif\n",
		"once.h":  "#pragma once\n",
	}
	const pair = "#include \"leaf.h\"\n#include \"leaf.h\"\n"
	for _, cfg := range []PreprocessConfig{{MaxIncludeBytes: 2 * len(leaf)}, {MaxIncludeExpansions: 2}} {
		p := inlineProject(t, cfg, headers)
		out, err := p.PreprocessTU("ok.c", pair)
		require.NoError(t, err)
		require.Equal(t, 2, strings.Count(out, "int field;"))
		for _, run := range []func(string, string) (string, error){p.PreprocessTU, p.PreprocessHeaderUnitChecked} {
			out, err = run("bad.h", "int prefix;\n"+pair+pair)
			require.ErrorIs(t, err, ErrIncludeBudget)
			require.Empty(t, out)
		}
	}
	p := inlineProject(t, PreprocessConfig{MaxIncludeExpansions: 2}, headers)
	_, err := p.PreprocessTU("ok.c", strings.Repeat("#include \"guard.h\"\n#include \"once.h\"\n", 4))
	require.NoError(t, err)
}
