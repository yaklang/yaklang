// Memory tests: Rust fixture inventory.

package rust

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func rustSamples(t *testing.T, prefix string) []string {
	t.Helper()
	files, err := filepath.Glob("samples/" + prefix + "*.rs")
	require.NoError(t, err)
	return files
}

func TestRustFixturesCoverBothKinds(t *testing.T) {
	normal := rustSamples(t, "normal-")
	errors := rustSamples(t, "error-")
	require.GreaterOrEqual(t, len(normal), 5, "normal Rust fixtures: %v", normal)
	require.GreaterOrEqual(t, len(errors), 2, "error Rust fixtures: %v", errors)

	for _, file := range append(normal, errors...) {
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		require.NotEmpty(t, data, "%s is empty", file)
		require.Contains(t, string(data), "fn main", "%s has no entry point", file)
	}
}

// Keep the language-support boundary visible until the Rust frontend is merged.
func TestRustFrontendNotRegisteredYet(t *testing.T) {
	_, err := ssaconfig.ValidateLanguage("rust")
	require.Error(t, err)
}
