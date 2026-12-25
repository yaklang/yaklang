package preprocess

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStatementIfndef(t *testing.T) {
	const code = `void f() {
#ifndef OTHER
  first();
#ifndef INNER
  nested();
#endif
#else
  second();
#endif
  after();
}`
	for _, file := range []string{"main.c", "main.cpp"} {
		t.Run(file, func(t *testing.T) {
			p := inlineProject(t, PreprocessConfig{}, nil)
			out, err := p.PreprocessTU(file, code)
			require.NoError(t, err)
			require.Contains(t, out, "if (!__yak_defined_OTHER) {")
			require.Contains(t, out, "if (!__yak_defined_INNER) {")
			require.Contains(t, out, "} else {")
			require.Contains(t, out, "second();")
		})
	}
	out, mapping, err := ExpandStandalone(code, nil)
	require.NoError(t, err)
	require.Contains(t, out, "if (!__yak_defined_OTHER) {")
	require.Contains(t, out, "second();")
	require.NotEmpty(t, mapping)
}

func TestStatementIfndefRespectsPreprocessing(t *testing.T) {
	const code = `void f() {
#ifndef OTHER
  missing();
#else
  present();
#endif
}`
	p := inlineProject(t, PreprocessConfig{Defines: map[string]string{"OTHER": "0"}}, nil)
	out, err := p.PreprocessTU("main.c", code)
	require.NoError(t, err)
	require.Contains(t, out, "present();")
	require.NotContains(t, out, "missing();")
	for _, tc := range []struct{ src, dropped string }{
		{"#define OTHER 0\n" + code, "missing();"},
		{"#undef OTHER\n" + code, "present();"},
		{"#if 0\n" + code + "\n#endif", "missing();"},
		{"#ifndef GUARD\n#define GUARD\nint n;\n#endif", "if ("},
		{"int data[] = {\n#ifndef MODE\n1,\n#else\n2,\n#endif\n};", "if ("},
		{"void f() {\n#ifndef VALUE\n#define VALUE 3\n#endif\nuse(VALUE);\n}", "if ("},
		{"void f() {\n/*\n#ifndef OTHER\n*/\nuse();\n}", "if ("},
	} {
		out, _, err := ExpandStandalone(tc.src, nil)
		require.NoError(t, err)
		require.NotContains(t, out, tc.dropped, tc.src)
		require.NotContains(t, out, "__yak_defined_", tc.src)
	}
}

func BenchmarkStatementConditions(b *testing.B) {
	// A single conditional in a long function should not allocate a fresh
	// token stream for each unrelated line.
	lines := []string{"int f(int n) {"}
	for i := 0; i < 1000; i++ {
		lines = append(lines, "  n += add(n, 42);")
	}
	lines = append(lines, "#ifndef FEATURE", "  n++;", "#endif", "  return n;", "}")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if planStatementConditions(lines)[1001] == nil {
			b.Fatal("missing conditional")
		}
	}
}

func TestStatementIfndefSourceMapping(t *testing.T) {
	const code = `int f() {
    const char *label = R"abc(line\
#ifndef NOT_A_FLAG
)abc";
#if !defined(OTHER) /* build condition */
    return 42;
#else
    return 3;
#endif
}`
	out, edits, err := ExpandStandalone(code, nil)
	require.NoError(t, err)
	require.Contains(t, out, "#ifndef NOT_A_FLAG")
	require.Contains(t, out, "if (!__yak_defined_OTHER) {")
	require.Contains(t, out, "return 42;")
	require.Contains(t, out, "return 3;")
	require.Len(t, edits, 3)
	for i, n := range []int{5, 7, 9} {
		require.Equal(t, n, edits[i].start.line)
		require.Equal(t, n, edits[i].from.line)
	}
}

func TestStatementIfndefMarkerLifetime(t *testing.T) {
	// MARKER has no external definition. Only the header can supply it.
	const code = `#undef MARKER
#include "config.h"
int f() {
#ifndef MARKER
    first();
#else
    second();
#endif
#undef MARKER
#ifdef MARKER
    stale();
#endif
#define MARKER 0
#ifndef MARKER
    wrong();
#endif
}`
	p := inlineProject(t, PreprocessConfig{}, map[string]string{
		"config.h": "#ifndef OTHER\n#error missing\n#define MARKER\n#endif",
	})
	out, err := p.PreprocessTU("main.cpp", code)
	require.NoError(t, err)
	require.Contains(t, out, "if (__yak_defined_OTHER) {")
	require.Contains(t, out, "first();")
	require.Contains(t, out, "second();")
	require.NotContains(t, out, "stale();")
	require.NotContains(t, out, "wrong();")
	out, err = p.PreprocessTU("defined.cpp", "#define OTHER 0\n"+code)
	require.NoError(t, err)
	require.NotContains(t, out, "__yak_defined_")
	require.Contains(t, out, "first();")
	require.NotContains(t, out, "second();")
}
