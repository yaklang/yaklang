package reify_test

import (
	"context"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// A caller branches around a call, reaching a shared return. The first
// wrapper calls error(0, ...) and then the second wrapper. Only a proven
// terminating call in that second wrapper can remove the caller's edge.
func TestNoreturnWrapperFallthrough(t *testing.T) {
	const bothPaths = "85ff7402ffd0bf02000000e810000000"
	for _, tc := range []struct {
		name, leaf, library, callee string
		terminates                  bool
	}{
		{"both paths exit", bothPaths, "libc.so.6", "error", true},
		{"abort", "e81b000000", "libc.so.6", "abort", true},
		{"zero status", "bf00000000e816000000", "libc.so.6", "error", false},
		{"high bits only", "48bf0000000001000000e811000000", "libc.so.6", "error", false},
		{"clobbered status", "bf01000000ffd0e814000000", "libc.so.6", "error", false},
		{"partial write", "bf0100000040b700e813000000", "libc.so.6", "error", false},
		{"one path returns", "85ff7401c3bf02000000e811000000", "libc.so.6", "error", false},
		{"back edge", "85ff74fcbf02000000e812000000", "libc.so.6", "error", false},
		{"indirect transfer", "ffe0", "libc.so.6", "error", false},
		{"unresolved transfer", "85ff741fbf02000000e812000000", "libc.so.6", "error", false},
		{"recursive", "e8dbffffff", "libc.so.6", "error", false},
		{"unknown library", bothPaths, "other.so", "error", false},
		{"name only", bothPaths, "libc.so.6", "fatal", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := make([]byte, 0x70)
			put := func(offset int, raw string) uint64 {
				data, err := hex.DecodeString(raw)
				require.NoError(t, err)
				return uint64(copy(code[offset:], data))
			}
			caller := put(0, "85ff7405e817000000b807000000c3")
			outer := put(0x20, "31ffe839000000e814000000")
			leaf := put(0x40, tc.leaf)
			a := r11Text(t, 0x1000, code)
			a.Image.SetSymbols([]symbol.Symbol{
				{Name: "subject", Address: 0x1000, Size: caller, Kind: symbol.SymbolFunction},
				{Name: "outer", Address: 0x1020, Size: outer, Kind: symbol.SymbolFunction},
				{Name: "leaf", Address: 0x1040, Size: leaf, Kind: symbol.SymbolFunction},
				{Name: tc.callee, Address: 0x1060, Size: 16, Kind: symbol.SymbolFunction, Source: symbol.SourcePLT, Imported: true, Library: tc.library},
			})
			r, err := reify.Lift(context.Background(), "", reify.WithArtifact(a), reify.WithMode(reify.ModeSource), reify.WithFunction("subject"))
			require.NoError(t, err)
			defer r.Close()
			_, body, ok := strings.Cut(r.Source, "reify_subject(")
			require.True(t, ok, r.Source)
			require.Contains(t, body, "outer();")
			require.Contains(t, body, "return 0x7")
			if tc.terminates {
				require.Regexp(t, `outer\(\);\s*__builtin_unreachable\(\);`, body)
				// Result.IR is the original lift, before SSA-only pruning.
				require.NotNil(t, r.IR)
				for _, block := range r.IR.Functions[0].Blocks {
					for _, inst := range block.Instructions {
						for _, arg := range inst.Operands {
							require.NotEqual(t, "noreturn", arg.Name)
						}
					}
				}
			} else {
				require.NotContains(t, r.Source, "__builtin_unreachable();")
			}
		})
	}
}
