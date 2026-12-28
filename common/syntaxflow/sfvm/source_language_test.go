package sfvm

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestSourceOnlyLanguageMetadata(t *testing.T) {
	for _, name := range []string{"dockerfile", "kubernetes", "solidity", "terraform"} {
		t.Run(name, func(t *testing.T) {
			vm := NewSyntaxFlowVirtualMachine()
			frame, err := vm.Compile(`desc(language: "` + name + `", mode: "source")`)
			require.NoError(t, err)
			require.Equal(t, ssaconfig.Language(name), frame.GetRule().Language)
			frame, err = vm.Compile(`desc(language: "` + name + `", mode: "ssa")`)
			require.NoError(t, err)
			require.Empty(t, frame.GetRule().Language)
		})
	}
	frame, err := NewSyntaxFlowVirtualMachine().Compile(`desc(mode: "source", language: "unknown-test-language")`)
	require.NoError(t, err)
	require.Empty(t, frame.GetRule().Language)
}

func TestSwiftLanguageMetadata(t *testing.T) {
	for _, mode := range []string{"source", "ssa"} {
		t.Run(mode, func(t *testing.T) {
			vm := NewSyntaxFlowVirtualMachine()
			frame, err := vm.Compile(`desc(language: "swift", mode: "` + mode + `")`)
			require.NoError(t, err)
			require.Equal(t, ssaconfig.SWIFT, frame.GetRule().Language)
		})
	}
}

func TestAddedCompileLanguageMetadata(t *testing.T) {
	for _, language := range []string{"perl", "erlang", "ruby", "r", "fortran"} {
		for _, mode := range []string{"source", "ssa"} {
			t.Run(language+"/"+mode, func(t *testing.T) {
				vm := NewSyntaxFlowVirtualMachine()
				frame, err := vm.Compile(`desc(language: "` + language + `", mode: "` + mode + `")`)
				require.NoError(t, err)
				require.Equal(t, ssaconfig.Language(language), frame.GetRule().Language)
			})
		}
	}
}
