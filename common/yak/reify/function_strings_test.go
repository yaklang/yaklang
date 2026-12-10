package reify_test

import (
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// stringFixtureCode is two functions that load three different strings, one of
// them twice, so a per-function query must not leak the other function's data
// and a distinct query must collapse the repeated target.
func stringFixtureCode() []byte {
	code := make([]byte, 0x70)
	code[0x0f] = 0xc3 // alpha: ret after three loads
	code[0x14] = 0xf4 // hlt
	code[0x27] = 0xc3 // beta: ret after one load
	code[0x2f] = 0xf4
	writeRIPLoad(code[0x00:], 0x1040-0x1007) // lea rdi, [rip+d] -> "alpha one"
	writeRIPLoad(code[0x07:], 0x1050-0x100e) // lea rsi, [rip+d] -> "alpha two"
	writeRIPLoad(code[0x0e:], 0x1040-0x1015) // lea rdx, [rip+d] -> "alpha one"
	writeRIPLoad(code[0x20:], 0x1060-0x1027) // lea rdi, [rip+d] -> "beta only"
	copy(code[0x40:], "alpha one\x00")
	copy(code[0x50:], "alpha two\x00")
	copy(code[0x60:], "beta only\x00")
	return code
}

// writeRIPLoad writes `48 8d 3d disp32`: lea rdi, [rip+disp32].
func writeRIPLoad(buf []byte, displacement uint64) {
	buf[0], buf[1], buf[2] = 0x48, 0x8d, 0x3d
	binary.LittleEndian.PutUint32(buf[3:], uint32(displacement))
}

func stringFixture(t *testing.T) *core.Artifact {
	t.Helper()
	artifact := r11Text(t, 0x1000, stringFixtureCode())
	artifact.Image.Symbols = []symbol.Symbol{
		{Name: "alpha", Address: 0x1000, Size: 0x20, Kind: symbol.SymbolFunction},
		{Name: "beta", Address: 0x1020, Size: 0x10, Kind: symbol.SymbolFunction},
	}
	return artifact
}

func TestFunctionStringsPerFunction(t *testing.T) {
	ctx := context.Background()
	artifact := stringFixture(t)

	alpha, err := reify.FunctionStringsFromArtifact(ctx, artifact, reify.FunctionStringsOptions{Function: "alpha"})
	require.NoError(t, err)
	require.Len(t, alpha, 3)
	require.Equal(t, []uint64{0x1000, 0x1007, 0x100e}, []uint64{alpha[0].Address, alpha[1].Address, alpha[2].Address})
	require.Equal(t, []uint64{0x1040, 0x1050, 0x1040}, []uint64{alpha[0].Target, alpha[1].Target, alpha[2].Target})
	require.Equal(t, []string{"alpha one", "alpha two", "alpha one"}, []string{alpha[0].Value, alpha[1].Value, alpha[2].Value})
	for _, entry := range alpha {
		require.Equal(t, core.XrefRIPAddress, entry.Kind)
		require.Equal(t, ".text", entry.Section)
		require.True(t, strings.HasPrefix(entry.Instruction, "lea"))
	}

	// A name the boundary pass synthesized and a bare address select the same
	// function.
	for _, name := range []string{"sub_0x1000", "0x1000", "@0x1000"} {
		byAddress, err := reify.FunctionStringsFromArtifact(ctx, artifact, reify.FunctionStringsOptions{Function: name})
		require.NoError(t, err, name)
		require.Equal(t, alpha, byAddress, name)
	}

	beta, err := reify.FunctionStringsFromArtifact(ctx, artifact, reify.FunctionStringsOptions{Function: "beta"})
	require.NoError(t, err)
	require.Len(t, beta, 1)
	require.Equal(t, uint64(0x1020), beta[0].Address)
	require.Equal(t, "beta only", beta[0].Value)

	distinct, err := reify.FunctionStringsFromArtifact(ctx, artifact, reify.FunctionStringsOptions{Function: "alpha", Distinct: true})
	require.NoError(t, err)
	require.Len(t, distinct, 2)
	require.Equal(t, []string{"alpha one", "alpha two"}, []string{distinct[0].Value, distinct[1].Value})
	require.Equal(t, uint64(0x1000), distinct[0].Address)

	_, err = reify.FunctionStringsFromArtifact(ctx, artifact, reify.FunctionStringsOptions{Function: "missing"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "not found")
}

// TestFunctionStringsInstalledFixture checks the real 401 handler: every
// instruction the string-annotated disassembly attributes to the function is
// reported, with the same target address and value.
func TestFunctionStringsInstalledFixture(t *testing.T) {
	path := r11Path(t, "REIFY_R11_SUNSHINE")
	refs, err := reify.FunctionStrings(context.Background(), path, reify.FunctionStringsOptions{Function: "sub_0x1ed600"})
	require.NoError(t, err)
	require.Len(t, refs, 26)
	distinct, err := reify.FunctionStrings(context.Background(), path, reify.FunctionStringsOptions{Function: "sub_0x1ed600", Distinct: true})
	require.NoError(t, err)
	require.Len(t, distinct, 24)

	require.Equal(t, uint64(0x1ed6b8), refs[0].Address)
	require.Equal(t, "Web UI: [", refs[0].Value)
	found := false
	for _, entry := range refs {
		if entry.Address == 0x1ed8ac {
			found = true
			require.Equal(t, uint64(0x13b5658), entry.Target)
			require.Equal(t, `Basic realm="Sunshine Gamestream Host", charset="UTF-8"`, entry.Value)
		}
	}
	require.True(t, found, "the WWW-Authenticate value must be reported")
}
