package rust

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Keep the language-support boundary visible until the Rust frontend is merged.
func TestRustFrontendNotRegisteredYet(t *testing.T) {
	_, err := ssaconfig.ValidateLanguage("rust")
	require.Error(t, err)
}
