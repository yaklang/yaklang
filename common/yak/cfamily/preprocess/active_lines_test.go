package preprocess

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVisitActiveLines(t *testing.T) {
	const sample = `/*
#if 0
*/
#ifdef __cplusplus
#define JUMP(label) goto \
 label
JUMP(ready);
#undef JUMP
JUMP(disabled);
#elif 1
wrong1
#elif 1
wrong2
#else
wrong3
#endif
#if 0
disabled
#elif 0
disabled
#else
#define HEADER "local.h"
#include HEADER
#endif
const char* message = R"doc(
#if 0
goto example; // " /*
)doc";
const char* label = "goto ignored;"; /* 字符 */ goto done;
`
	src := strings.ReplaceAll(sample, "\n", "\r\n")
	var code []string
	VisitActiveLines(src, map[string]string{"__cplusplus": "201402L"}, func(start, end int, text string, changed bool) {
		input := src[start:end]
		if !changed {
			require.Equal(t, len(input), len(text))
		}
		if strings.HasPrefix(input, "JUMP(ready)") {
			require.True(t, changed)
			require.Equal(t, "JUMP(ready);", input)
		}
		if clean := strings.Join(strings.Fields(text), " "); clean != "" {
			code = append(code, clean)
		}
	})
	require.Equal(t, []string{"goto ready;", "JUMP(disabled);", `#include "local.h"`, "const char* message = R", ";", "const char* label = ; goto done;"}, code)
}

func TestVisitActiveLinesBranchHistory(t *testing.T) {
	for _, tc := range []struct{ a, b, c, want string }{
		{"1", "1", "1", "a"},
		{"0", "1", "1", "b"},
		{"0", "0", "1", "c"},
		{"0", "0", "0", "fallback"},
	} {
		src := "#if " + tc.a + "\na\n#elif " + tc.b + "\nb\n#elif " + tc.c + "\nc\n#else\nfallback\n#endif"
		var got []string
		VisitActiveLines(src, nil, func(_, _ int, text string, _ bool) { got = append(got, text) })
		require.Equal(t, []string{tc.want}, got)
	}
}

func TestMaskInactiveLines(t *testing.T) {
	for _, src := range []string{
		"#ifdef __cplusplus\nbad\n#else\nlive\n#endif",
		"#ifndef __cplusplus\nlive\n#else\nbad\n#endif",
		"#define SELECT 2\n#if SELECT < 2\nbad\n#elif defined(SELECT) && SELECT == 2\nlive\n#else\nbad\n#endif",
		"#define FLAG\n#undef FLAG\n#ifdef FLAG\nbad\n#else\nlive\n#endif",
		"#if 1\n#ifndef OTHER\nlive\n#endif\n#else\nbad\n#endif",
		"#if 1 \\\n&& 0\nbad\n#else\nlive\n#endif",
		"#if 0\n#define FLAG 1\nbad\n#endif\n#ifndef FLAG\nlive\n#endif",
		"/*\n#if 0\n*/\nconst char *s=\"#if 0\";\n#if 0\nbad\n#endif\nlive",
	} {
		got := MaskInactiveLines(src, nil)
		require.Contains(t, got, "live", src)
		require.NotContains(t, got, "bad", src)
	}
	defs := map[string]string{"FLAG": "1"}
	got := MaskInactiveLines("#ifdef FLAG\nlive\n#endif\n#undef FLAG\n#if FLAG\nbad\n#endif", defs)
	require.Contains(t, got, "live")
	require.NotContains(t, got, "bad")
	require.Equal(t, "1", defs["FLAG"])
}

func TestMaskInactiveCoordinates(t *testing.T) {
	src := "#if 0\r\n中文☂\t\\\r\nXX\r\n#endif\r\nint live;"
	got := MaskInactiveLines(src, nil)
	require.Equal(t, "#if 0\r\n     \r\n  \r\n#endif\r\nint live;", got)
	require.Len(t, []rune(got), len([]rune(src)))
}

func TestMaskInactiveUncertain(t *testing.T) {
	for _, expr := range []string{"", "defined()", "defined(MISSING", "2/0", "VERSION(1)", "'A'", "@1", "(0", strings.Repeat("!", maxConditionTokens+1) + "0"} {
		src := "#if " + expr + "\nfirst\n#else\nsecond\n#endif"
		require.Equal(t, src, MaskInactiveLines(src, nil))
	}
	for _, src := range []string{
		"#if 0\nunclosed",
		"#if 0\nx\n#else\ny\n#else\nz\n#endif",
		"#if 0\nx\n#else\ny\n#elif 1\nz\n#endif",
		"#if 0\nx\n#endif\n#endif",
		"#if 0\nx\n#endif extra",
		"#ifdef FOO BAD\nx\n#endif",
		"#if 0\nx\n#elifdef VERSION\ny\n#endif",
	} {
		require.Equal(t, src, MaskInactiveLines(src, nil))
	}
}

func TestMaskInactiveAfterInclude(t *testing.T) {
	src := "#include \"config.h\"\n#ifdef FROM_HEADER\nfirst\n#else\nsecond\n#endif"
	require.Equal(t, src, MaskInactiveLines(src, nil))
	require.NotContains(t, MaskInactiveLines(src, map[string]string{"FROM_HEADER": "1"}), "second")
	lang := strings.Replace(src, "FROM_HEADER", "__cplusplus", 1)
	require.NotContains(t, MaskInactiveLines(lang, nil), "first")
}

func TestStandaloneLineSplices(t *testing.T) {
	for _, test := range []struct{ name, src, want string }{
		{"plain", "int re\\\nsult=1;", "int result=1;"},
		{"crlf", "int a=1+\\\r\n2;", "int a=1+2;"},
		{"literal", "\"a\\\nb\"", "\"ab\""},
		{"escaped", "\"a\\\\n\"", "\"a\\\\n\""},
		{"raw and ordinary", "R\"tag(a\\\nb)tag\"; int va\\\nl;", "R\"tag(a\\\nb)tag\"; int val;"},
		{"joined comment", "/\\\n/ ignored\\\n still ignored\nint ok;", "// ignored still ignored\nint ok;"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, _, err := ExpandStandalone(test.src, nil)
			require.NoError(t, err)
			require.Equal(t, test.want, got)
		})
	}
}
