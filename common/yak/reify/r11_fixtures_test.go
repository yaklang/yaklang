package reify_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/amd64"
)

// Keep small r11 code excerpts executable in CI without distributing either
// binary. The nonzero file offset makes VA/file-offset mixups observable.
func r11Text(t *testing.T, address uint64, code []byte) *core.Artifact {
	t.Helper()
	const offset = 64
	file := append(make([]byte, offset), code...)
	reader, err := core.NewByteReader("r11", bytes.NewReader(file), int64(len(file)))
	require.NoError(t, err)
	r := core.Region{Address: address, Offset: offset, Size: uint64(len(code))}
	return &core.Artifact{
		Origin: core.Origin{Name: "r11", Size: int64(len(file))}, Kind: core.KindNative, Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{Entry: &address, Sections: []core.Section{{Name: ".text", FileOffset: r.Offset, VirtualAddress: address, FileSize: r.Size, MemorySize: r.Size, Alloc: true}},
			Symbols: []symbol.Symbol{{Name: "fixture", Address: address, Size: r.Size, Kind: symbol.SymbolFunction}}},
		Hints: &core.BoundaryHints{ExecSections: []core.Region{r}}, Reader: reader, Parser: amd64.Parser{},
	}
}

func r11Path(t *testing.T, env string) string {
	t.Helper()
	path := os.Getenv(env)
	if path == "" {
		t.Skipf("set %s to the r11 binary", env)
	}
	return path
}

func r11Binary(t *testing.T, env string) *core.Artifact {
	t.Helper()
	a, _, err := reify.Inspect(context.Background(), r11Path(t, env))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, a.Close()) })
	return a
}

func r11Bytes(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	return b
}

func TestR11TraceInstructionSpans(t *testing.T) {
	for _, tc := range []struct {
		name        string
		addr        uint64
		call, after string
		elided      bool
	}{
		{"sunshine", 0x1f228c, "e84f38f9ff", "c3", false},
		{"opencode", 0x1a40d28, "67e802000000", "f4cc", false},
		{"indirect", 0x1360ec, "ff15deef5401", "c3", false},
		{"call-pop", 0x1001, "e800000000", "58c3", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := r11Bytes(t, tc.call)
			a := r11Text(t, tc.addr-1, r11Bytes(t, "90"+tc.call+tc.after))
			for i := range call {
				got, err := reify.TraceAddressInArtifact(context.Background(), a, tc.addr+uint64(i))
				require.NoError(t, err, "byte %d", i)
				require.Equal(t, tc.addr, got.Address)
				require.Equal(t, uint32(len(call)), got.Size)
				require.Equal(t, uint64(65), got.FileOffset)
				require.Equal(t, call, got.Bytes)
				require.Contains(t, got.Text, "call")
				require.Len(t, got.Instructions, 1)
				if !tc.elided {
					require.NotZero(t, got.Instructions[0].ID)
				}
			}
			next := tc.addr + uint64(len(call))
			got, err := reify.TraceAddressInArtifact(context.Background(), a, next)
			require.NoError(t, err)
			require.Equal(t, next, got.Address)
			_, err = reify.TraceAddressInArtifact(context.Background(), a, next+uint64(len(tc.after)/2))
			require.ErrorIs(t, err, reify.ErrTraceUnmapped)
		})
	}
}

func TestR11TraceInstalledFixtures(t *testing.T) {
	for _, tc := range []struct {
		env      string
		addr     uint64
		encoding string
	}{
		{"REIFY_R11_SUNSHINE", 0x1f228c, "e84f38f9ff"},
		{"REIFY_R11_OPENCODE", 0x1a40d28, "67e802000000"},
	} {
		t.Run(tc.env, func(t *testing.T) {
			a := r11Binary(t, tc.env)
			want := r11Bytes(t, tc.encoding)
			got, err := reify.TraceAddressInArtifact(context.Background(), a, tc.addr+uint64(len(want)-1))
			require.NoError(t, err)
			require.Equal(t, tc.addr, got.Address)
			require.Equal(t, want, got.Bytes)
			region, err := a.RegionAt(tc.addr, uint64(len(want)))
			require.NoError(t, err)
			require.Equal(t, region.Offset, got.FileOffset)
		})
	}
}
