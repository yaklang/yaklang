package reify_test

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// ESI carries an unrelated value at the call. A recovered void(void *)
// prototype must discard that argument and keep the caller's explicit return.
func TestPLTGOTPrototype(t *testing.T) {
	const (
		entry    = 0x1020
		explicit = "bf23010000be56040000e811000000b807000000c3"
		slot     = 0x800
	)
	fixture := func(t *testing.T, enc string, rawBody string) *core.Artifact {
		t.Helper()
		code := make([]byte, 0x30)
		body, err := hex.DecodeString(rawBody)
		require.NoError(t, err)
		copy(code, body)
		stub, err := hex.DecodeString(enc)
		require.NoError(t, err)
		next := entry + strings.Index(string(stub), "\xff\x25") + 6
		binary.LittleEndian.PutUint32(stub[next-entry-4:], uint32(slot-next))
		copy(code[0x20:], stub)
		a := r11Text(t, 0x1000, code)
		text := &a.Image.Sections[0]
		text.FileSize, text.MemorySize = uint64(len(body)), uint64(len(body))
		size := uint64(len(stub))
		a.Image.Sections = append(a.Image.Sections, core.Section{Name: ".plt.got", VirtualAddress: entry, FileOffset: text.FileOffset + 0x20, FileSize: size, MemorySize: size, EntSize: size, Alloc: true})
		a.Image.SetSymbols([]symbol.Symbol{
			{Name: "caller", Address: 0x1000, Size: uint64(len(body)), Kind: symbol.SymbolFunction},
			{Name: "free", Address: slot, Kind: symbol.SymbolFunction, Imported: true, Source: symbol.SourceRelocation, Library: "libc.so.6"},
		})
		a.Image.Relocations = []core.Relocation{{Address: slot, Symbol: "free", Type: "R_X86_64_GLOB_DAT"}}
		return a
	}
	render := func(t *testing.T, a *core.Artifact) string {
		t.Helper()
		r, err := reify.Lift(context.Background(), "", reify.WithArtifact(a), reify.WithMode(reify.ModeSource), reify.WithFunction("caller"))
		require.NoError(t, err)
		defer r.Close()
		return r.Source
	}
	for _, stub := range []string{
		"ff25000000006690", "f2ff250000000090",
		"f30f1efaff2500000000660f1f440000", "f30f1efaf2ff25000000000f1f440000",
	} {
		src := render(t, fixture(t, stub, explicit))
		require.Contains(t, src, "void free(void *);")
		require.Contains(t, src, "return 0x7")
		require.Regexp(t, `\n\s*free\([^,;]+\);`, src)
		require.NotContains(t, src, "0x456")
	}
	const plain = "ff25000000006690"
	for _, raw := range []string{
		"bf23010000be56040000e811000000c3",       // call; ret
		"85ff7407e817000000eb05e8100000008919c3", // two calls reach one epilogue
	} {
		src := render(t, fixture(t, plain, raw))
		require.Contains(t, src, "static void reify_caller(")
		require.Regexp(t, `\n\s*free\([^,;]+\);`, src)
		require.NotContains(t, src, "((void)(free(")
	}
	other := fixture(t, plain, "bf23010000be56040000e811000000c3")
	other.Image.Symbols[1].Name = "malloc"
	other.Image.Relocations[0].Symbol = "malloc"
	nonvoid := render(t, other)
	require.Contains(t, nonvoid, "malloc(")
	require.NotContains(t, nonvoid, "static void reify_caller(")
	require.Regexp(t, `return [^;]*malloc\(`, nonvoid)
	mixed := render(t, fixture(t, plain, "85ff7407e817000000eb05b8070000008919c3"))
	require.NotContains(t, mixed, "static void reify_caller(")
	require.Contains(t, mixed, "0x7")
	invalid := render(t, fixture(t, "90ff250000000090", explicit))
	require.Contains(t, invalid, "sub_0x1020(")
	for name, mutate := range map[string]func(*core.Artifact){
		"non-PLT":          func(a *core.Artifact) { a.Image.Sections[1].Name = ".text" },
		"unresolved":       func(a *core.Artifact) { a.Image.Relocations = nil },
		"different symbol": func(a *core.Artifact) { a.Image.Relocations[0].Symbol = "puts" },
		"other relocation": func(a *core.Artifact) { a.Image.Relocations[0].Type = "R_X86_64_RELATIVE" },
		"local symbol":     func(a *core.Artifact) { a.Image.Symbols[1].Imported = false },
		"other library":    func(a *core.Artifact) { a.Image.Symbols[1].Library = "other.so" },
		"unknown signature": func(a *core.Artifact) {
			a.Image.Symbols[1].Name = "foreign_helper"
			a.Image.Relocations[0].Symbol = "foreign_helper"
		},
		"short entry":        func(a *core.Artifact) { a.Image.Sections[1].FileSize = 5 },
		"unknown entry size": func(a *core.Artifact) { a.Image.Sections[1].EntSize = 0 },
		"nonexecutable":      func(a *core.Artifact) { a.Hints.ExecSections[0].Size = 0x20 },
		"wrong address":      func(a *core.Artifact) { a.Image.Relocations[0].Address++ },
		"object symbol":      func(a *core.Artifact) { a.Image.Symbols[1].Kind = symbol.SymbolObject },
	} {
		t.Run(name, func(t *testing.T) {
			a := fixture(t, plain, explicit)
			mutate(a)
			s := render(t, a)
			require.Contains(t, s, "sub_0x1020(")
			require.NotContains(t, s, "void free(")
		})
	}
}
