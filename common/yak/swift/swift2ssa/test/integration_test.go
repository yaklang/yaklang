package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestSwiftLanguageRegistration(t *testing.T) {
	require.Equal(t, ssaconfig.SWIFT, ssaapi.Exports["Swift"])
	require.Equal(t, ".swift", ssaconfig.SWIFT.GetFileExt())
	require.Contains(t, ssaconfig.GetAllSupportedLanguages(), "swift")

	for _, alias := range []string{"swift", "Swift", "swiftlang"} {
		lang, err := ssaconfig.ValidateLanguage(alias)
		require.NoError(t, err, alias)
		require.Equal(t, ssaconfig.SWIFT, lang, alias)
	}
	_, ok := ssaapi.LanguageBuilderCreater[ssaconfig.SWIFT]
	require.True(t, ok, "swift builder must be registered")

	prog, err := ssaapi.Parse(swiftWithPrintln(`
let value = 3
println(value)
`), ssaapi.WithLanguage("Swift"), ssaapi.WithMemory())
	require.NoError(t, err)
	require.Equal(t, ssaconfig.SWIFT, prog.GetLanguage())
	require.NotEmpty(t, prog.Ref("println"))
}
