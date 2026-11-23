// Memory tests: C++ fixture inventory.

package cpp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func cppSamples(t *testing.T, prefix string) []string {
	t.Helper()
	files, err := filepath.Glob("samples/" + prefix + "*.cpp")
	require.NoError(t, err)
	return files
}

func TestCppFixturesCoverBothKinds(t *testing.T) {
	normal := cppSamples(t, "normal-")
	errors := cppSamples(t, "error-")
	require.GreaterOrEqual(t, len(normal), 3, "normal C++ fixtures: %v", normal)
	require.GreaterOrEqual(t, len(errors), 3, "error C++ fixtures: %v", errors)

	for _, file := range append(normal, errors...) {
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		require.NotEmpty(t, data, "%s is empty", file)
	}

	joined := ""
	for _, file := range normal {
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		joined += string(data)
	}
	require.Contains(t, joined, "new", "normal fixtures must cover heap construction")
	require.Contains(t, joined, "delete", "normal fixtures must cover heap release")
	require.Contains(t, joined, "unique_ptr", "normal fixtures must cover RAII")

	errorText := ""
	for _, file := range errors {
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		errorText += string(data)
	}
	require.Contains(t, errorText, "delete", "error fixtures must cover delete")
	require.True(t, strings.Contains(errorText, "new"), "error fixtures must cover new")
}

// Keep the language-support boundary visible until the C++ frontend is merged.
func TestCppFrontendNotRegisteredYet(t *testing.T) {
	_, err := ssaconfig.ValidateLanguage("cpp")
	require.Error(t, err)
}
