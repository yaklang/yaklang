//go:build !irify_exclude

package yakcmds_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/urfavecli"
	"github.com/yaklang/yaklang/common/yak/cmd/yakcmds"
)

// --all-binary builds programs from an input, so a program name alone has
// nothing to compile and must be rejected before the scan starts.
func TestCodeScanAllBinaryRequiresTarget(t *testing.T) {
	app := cli.NewApp()
	addCommands(app, yakcmds.SSACompilerCommands...)

	err := app.Run([]string{"yak", "code-scan", "--all-binary",
		"--debug", filepath.Join(t.TempDir(), "debug")})
	require.ErrorContains(t, err, "--all-binary requires --target or --config")

	err = app.Run([]string{"yak", "code-scan", "--all-binary", "--program", "existing",
		"--debug", filepath.Join(t.TempDir(), "debug")})
	require.ErrorContains(t, err, "--all-binary requires --target or --config")
}

func TestCodeScanAllBinaryRejectsMissingTarget(t *testing.T) {
	app := cli.NewApp()
	addCommands(app, yakcmds.SSACompilerCommands...)

	err := app.Run([]string{"yak", "code-scan", "--all-binary",
		"--target", filepath.Join(t.TempDir(), "does-not-exist"),
		"--debug", filepath.Join(t.TempDir(), "debug")})
	require.ErrorContains(t, err, "--all-binary target not found")
}
