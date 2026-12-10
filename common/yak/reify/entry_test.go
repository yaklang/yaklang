package reify_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// entryFixture lays code out at 0x1000 with the symbols the entry chain needs:
// an imported __libc_start_main and a main function.
func entryFixture(t *testing.T, code []byte, symbols []symbol.Symbol) *core.Artifact {
	t.Helper()
	artifact := r11Text(t, 0x1000, code)
	artifact.Image.Entry = ptr(uint64(0x1000))
	artifact.Image.SetSymbols(symbols)
	return artifact
}

func ptr(value uint64) *uint64 { return &value }

func startMainSymbol(address uint64) symbol.Symbol {
	return symbol.Symbol{Name: "__libc_start_main", Address: address, Size: 1, Kind: symbol.SymbolFunction, Imported: true}
}

func mainSymbol(address uint64) symbol.Symbol {
	return symbol.Symbol{Name: "main", Address: address, Size: 1, Kind: symbol.SymbolFunction}
}

func resolveEntry(t *testing.T, artifact *core.Artifact) *reify.EntryChain {
	t.Helper()
	chain, err := reify.ResolveEntryInArtifact(context.Background(), artifact)
	require.NoError(t, err)
	require.NotNil(t, chain)
	return chain
}

// TestResolveEntryFollowsStubTailJump is the regression for opencode: the entry
// stub calls a helper that forwards to __libc_start_main with a tail jump. The
// old disassembly-only scan stopped after the direct call and reported partial.
func TestResolveEntryFollowsStubTailJump(t *testing.T) {
	code := []byte{
		0x48, 0x8d, 0x3d, 0x29, 0x00, 0x00, 0x00, // lea rdi, [rip+0x29] -> 0x1030
		0xe8, 0x04, 0x00, 0x00, 0x00, // call 0x1010
		0xf4,             // hlt
		0x90, 0x90, 0x90, // padding
		0xe9, 0x0b, 0x00, 0x00, 0x00, // stub: jmp 0x1020
		0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, // padding
		0xc3,                                                       // __libc_start_main stub
		0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, // padding
		0xc3, // main
	}
	chain := resolveEntry(t, entryFixture(t, code, []symbol.Symbol{startMainSymbol(0x1020), mainSymbol(0x1030)}))

	require.Equal(t, reify.EntryConfidenceExact, chain.Confidence, "%+v", chain.Diagnostics)
	require.NotNil(t, chain.StartMainCall)
	require.Equal(t, uint64(0x1010), chain.StartMainCall.Address)
	require.Equal(t, uint64(0x1020), chain.StartMainCall.CallTarget)
	require.Equal(t, "__libc_start_main", chain.StartMainCall.CallTargetName)
	require.Equal(t, "jump", chain.StartMainCall.Kind)
	require.Len(t, chain.Stubs, 1)
	require.Equal(t, uint64(0x1010), chain.Stubs[0].Address)
	require.Equal(t, uint64(0x1020), chain.Stubs[0].Transfer.CallTarget)
	require.NotNil(t, chain.Main)
	require.Equal(t, uint64(0x1030), chain.Main.Address)
	require.Equal(t, "main", chain.Main.Name)
	require.True(t, chain.Main.Symbol)
	require.Equal(t, "rdi", chain.Main.Register)
	require.GreaterOrEqual(t, len(chain.Evidence), 2)
	joined := strings.Join(chain.Evidence, " ")
	for _, want := range []string{"0x1000", "0x1010", "__libc_start_main"} {
		require.Contains(t, joined, want)
	}
}

// TestResolveEntryDirectCallAndMissingStartMain pins both ends of the
// confidence scale: a direct call is exact, an entry without the call is partial
// and still explains why.
func TestResolveEntryDirectCallAndMissingStartMain(t *testing.T) {
	direct := []byte{
		0x48, 0x8d, 0x3d, 0x08, 0x00, 0x00, 0x00, // lea rdi, [rip+8] -> 0x100f
		0xe8, 0x04, 0x00, 0x00, 0x00, // call 0x1010
		0xf4,       // hlt
		0x90, 0x90, // padding
		0xc3, // main
		0xc3, // __libc_start_main stub
	}
	chain := resolveEntry(t, entryFixture(t, direct, []symbol.Symbol{mainSymbol(0x100f), startMainSymbol(0x1010)}))
	require.Equal(t, reify.EntryConfidenceExact, chain.Confidence)
	require.NotNil(t, chain.StartMainCall)
	require.Equal(t, uint64(0x1007), chain.StartMainCall.Address)
	require.Equal(t, "call", chain.StartMainCall.Kind)
	require.Empty(t, chain.Stubs)
	require.NotNil(t, chain.Main)
	require.Equal(t, uint64(0x100f), chain.Main.Address)

	missing := resolveEntry(t, entryFixture(t, []byte{0xc3}, nil))
	require.Equal(t, reify.EntryConfidencePartial, missing.Confidence)
	require.Nil(t, missing.StartMainCall)
	require.Nil(t, missing.Main)
	require.NotEmpty(t, missing.Diagnostics)
	require.Contains(t, strings.Join(missing.Evidence, " "), "__libc_start_main")
}

// TestResolveEntryStubHopsAreBounded keeps a forwarding loop from spinning: the
// chain stops at the hop budget and reports where it stopped.
func TestResolveEntryStubHopsAreBounded(t *testing.T) {
	const hops = 8
	const mainAddress, startMainAddress = 0x10a0, 0x10b0
	code := bytes.Repeat([]byte{0x90}, startMainAddress+6)
	copy(code[0x00:], []byte{0x48, 0x8d, 0x3d, 0x99, 0x00, 0x00, 0x00}) // lea rdi, [rip+0x99] -> 0x10a0
	copy(code[0x07:], []byte{0xe8, 0x04, 0x00, 0x00, 0x00})             // call 0x1010
	code[0x0c] = 0xf4                                                   // hlt
	for hop := 0; hop < hops; hop++ {
		at := 0x10 + hop*0x10
		target := 0x10 + (hop+1)*0x10
		if hop == hops-1 {
			target = startMainAddress
		}
		code[at] = 0xe9
		binary.LittleEndian.PutUint32(code[at+1:], uint32(target-(at+5)))
	}
	code[mainAddress] = 0xc3
	code[startMainAddress] = 0xc3
	artifact := entryFixture(t, code, []symbol.Symbol{mainSymbol(mainAddress), startMainSymbol(startMainAddress)})

	chain := resolveEntry(t, artifact)
	require.Equal(t, reify.EntryConfidencePartial, chain.Confidence)
	require.Nil(t, chain.StartMainCall)
	require.Equal(t, reify.EntryStubMaxHops, len(chain.Stubs))
	require.NotEmpty(t, chain.Diagnostics)
	require.Contains(t, chain.Diagnostics[len(chain.Diagnostics)-1].Message, "hop")
}

// TestResolveEntryInstalledFixtures runs the two r4 benchmarks that exposed the
// gap. sunshine reaches __libc_start_main directly, opencode through a stub.
func TestResolveEntryInstalledFixtures(t *testing.T) {
	t.Run("sunshine", func(t *testing.T) {
		chain, err := reify.ResolveEntry(context.Background(), r11Path(t, "REIFY_R11_SUNSHINE"))
		require.NoError(t, err)
		require.Equal(t, reify.EntryConfidenceExact, chain.Confidence)
		require.NotNil(t, chain.StartMainCall)
		require.Equal(t, "__libc_start_main", chain.StartMainCall.CallTargetName)
		require.NotNil(t, chain.Main)
		require.Equal(t, uint64(0xd0b00), chain.Main.Address)
		require.Equal(t, "main", chain.Main.Name)
	})

	t.Run("opencode", func(t *testing.T) {
		chain, err := reify.ResolveEntry(context.Background(), r11Path(t, "REIFY_R11_OPENCODE"))
		require.NoError(t, err)
		require.Equal(t, reify.EntryConfidenceExact, chain.Confidence, "%+v", chain.Diagnostics)
		require.NotNil(t, chain.StartMainCall)
		require.Equal(t, uint64(0x1a40d41), chain.StartMainCall.Address)
		require.Equal(t, uint64(0x6848e50), chain.StartMainCall.CallTarget)
		require.Equal(t, "__libc_start_main", chain.StartMainCall.CallTargetName)
		require.Len(t, chain.Stubs, 1)
		require.Equal(t, uint64(0x1a40d30), chain.Stubs[0].Address)
		require.NotNil(t, chain.Main)
		require.Equal(t, uint64(0x1a4af70), chain.Main.Address)
		require.Equal(t, "sub_0x1a4af70", chain.Main.Name)
		require.False(t, chain.Main.Symbol)
	})
}
