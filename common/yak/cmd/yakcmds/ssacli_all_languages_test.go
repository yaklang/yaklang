//go:build !irify_exclude

package yakcmds_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/urfavecli"
	"github.com/yaklang/yaklang/common/yak/cmd/yakcmds"
)

func runCodeScan(t *testing.T, args ...string) error {
	t.Helper()
	app := cli.NewApp()
	addCommands(app, yakcmds.SSACompilerCommands...)
	return app.Run(yakcmds.NormalizeAllLanguageFlag(args))
}

func TestCodeScanAllLanguageConflictsWithExplicitLanguage(t *testing.T) {
	for _, flag := range []string{"-l", "--language"} {
		for _, language := range []string{"java", ""} {
			err := runCodeScan(t, "yak", "code-scan", "--all-language", flag, language,
				"--debug", filepath.Join(t.TempDir(), "debug"))
			require.ErrorContains(t, err, "mutually exclusive")
			require.ErrorContains(t, err, "--all-language")
			require.ErrorContains(t, err, "--language/-l")
		}
	}
}

func TestCodeScanAllLanguageRejectsUnknownKind(t *testing.T) {
	err := runCodeScan(t, "yak", "code-scan", "--all-language", "bogus",
		"--debug", filepath.Join(t.TempDir(), "debug"))
	require.ErrorContains(t, err, `unknown --all-language value "bogus"`)
}

func TestCodeScanAllLanguageKindConflictsWithExplicitLanguage(t *testing.T) {
	for _, kind := range []string{"all", "binary"} {
		err := runCodeScan(t, "yak", "code-scan", "--all-language", kind, "-l", "java",
			"--debug", filepath.Join(t.TempDir(), "debug"))
		require.ErrorContains(t, err, "mutually exclusive")
	}
}

// A bare --all-language must parse as its default without swallowing the next
// flag; the missing target error proves flag parsing reached the command.
func TestCodeScanAllLanguageBareFlagParses(t *testing.T) {
	err := runCodeScan(t, "yak", "code-scan", "--all-language",
		"--debug", filepath.Join(t.TempDir(), "debug"))
	require.Error(t, err)
	require.NotContains(t, err.Error(), "flag needs an argument")
}

func TestNormalizeAllLanguageFlag(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{
			name: "bare flag gets the source default",
			in:   []string{"yak", "code-scan", "--all-language"},
			want: []string{"yak", "code-scan", "--all-language=source"},
		},
		{
			name: "bare flag before other flags stays parseable",
			in:   []string{"yak", "code-scan", "--all-language", "-t", "dir"},
			want: []string{"yak", "code-scan", "--all-language=source", "-t", "dir"},
		},
		{
			name: "other invocations are untouched",
			in:   []string{"yak", "script.yak", "--all-language"},
			want: []string{"yak", "script.yak", "--all-language"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, yakcmds.NormalizeAllLanguageFlag(tc.in))
		})
	}
}
