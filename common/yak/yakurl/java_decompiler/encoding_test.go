package java_decompiler

import (
	"os"
	"path/filepath"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
	javaclassparser "github.com/yaklang/javajive/classparser"
)

// TestDecompilerPreservesNonASCIIStringConstants guards the class-file
// modified-UTF-8 decode path and the source writer shared by the YakURL
// routes and `yak java-decompiler`. The fixture is EncodingProbe.java in
// testdata/java_encoding, compiled with `javac --release 8`; see the source
// comment for the rebuild command.
func TestDecompilerPreservesNonASCIIStringConstants(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "java_encoding", "EncodingProbe.class"))
	require.NoError(t, err)

	obj, err := javaclassparser.Parse(raw)
	require.NoError(t, err)
	source, err := obj.Dump()
	require.NoError(t, err)

	require.True(t, utf8.ValidString(source), "decompiled source is not valid UTF-8")
	for _, want := range []string{
		`CHINESE = "中文字符串常量"`,
		`JAPANESE = "日本語の文字列"`,
		`KOREAN = "한국어 문자열"`,
		`ACCENT = "café naïve © ®"`,
		`EMOJI = "emoji\uD83D\uDE00"`,
	} {
		require.Contains(t, source, want)
	}
	require.NotContains(t, source, string(utf8.RuneError))
}
