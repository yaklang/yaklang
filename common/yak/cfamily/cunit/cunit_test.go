package cunit

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHasMacroInclude(t *testing.T) {
	require.False(t, HasMacroInclude("#include \"a.h\"\n#include <b.h>\n"))
	require.False(t, HasMacroInclude("#define X 1\nint x;\n"))
	require.True(t, HasMacroInclude("#include HDR\n"))
	require.True(t, HasMacroInclude("#define H \"x.h\"\n#include H\n"))
	require.False(t, HasMacroInclude("#include /* comment */\n"))
}
