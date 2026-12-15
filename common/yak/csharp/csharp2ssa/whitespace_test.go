package csharp2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCSharpEmbeddedBOM(t *testing.T) {
	for _, prefix := range []string{"using System;\n", "// heading\r\n", "class First {} "} {
		tree, err := Frontend(prefix + "\ufeffclass Second {string Text()=>\"\ufeff\";}")
		require.NoError(t, err)
		require.Contains(t, tree.GetText(), "classSecond")
		require.Contains(t, tree.GetText(), "\"\ufeff\"")
	}
	for _, src := range []string{"class\ufeff C {}", "class \ufeff { broken ; }"} {
		_, err := Frontend(src)
		require.Error(t, err)
	}
}
