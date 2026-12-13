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
