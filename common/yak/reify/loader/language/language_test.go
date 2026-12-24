package language

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/objc"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/swift"
)

// metadataArtifact builds a minimal native artifact around one named section.
func metadataArtifact(t *testing.T, section string, data []byte) *core.Artifact {
	t.Helper()
	r, err := core.NewByteReader("metadata", bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return &core.Artifact{Kind: core.KindNative, Format: core.FormatELF, Reader: r,
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image:  &core.Image{Sections: []core.Section{{Name: section, FileSize: uint64(len(data)), MemorySize: uint64(len(data))}}},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Size: 0x100}}}}
}

func TestCDefaultAndMalformedMetadata(t *testing.T) {
	for _, tc := range []struct {
		name, section string
		data          []byte
	}{
		{"plain C", ".text", []byte{0x90, 0xc3}},
		{"name is not proof", ".gopclntab", []byte("not a Go table")},
		{"truncated", ".gopclntab", []byte{0xf1, 0xff, 0xff, 0xff, 0, 0, 1, 8}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := metadataArtifact(t, tc.section, tc.data)
			report := Inspect(a)
			if report.Language != core.LanguageC || report.Confidence != core.ConfidenceNone {
				t.Fatalf("default language = %+v", report)
			}
			if report.ABI != nil {
				t.Fatalf("C default must not add an ABI: %+v", report.ABI)
			}
			if report.Strings == nil || report.Strings.Layout != core.StringLayoutNulTerminated || report.Strings.Encoding != core.StringEncodingBytes {
				t.Fatalf("C string model = %+v", report.Strings)
			}
			if len(a.Image.Symbols) != 0 {
				t.Fatalf("default layer gained symbols: %+v", a.Image.Symbols)
			}
			if tc.section == ".gopclntab" && len(report.Notes) == 0 {
				t.Fatalf("rejected Go metadata lost its failure note: %+v", report)
			}
			if Inspect(a) != report {
				t.Fatal("language inspection is not idempotent")
			}
		})
	}
}

func TestRustNamesKeepIdentityAndRebuildIndex(t *testing.T) {
	a := metadataArtifact(t, ".text", []byte{0x90, 0xc3})
	raw := []string{"_ZN3foo3bar17h0123456789abcdefE", "_ZN3foo3bar17h1123456789abcdefE"}
	a.Image.Symbols = []symbol.Symbol{
		{Name: raw[0], Address: 0x1000, Kind: symbol.SymbolFunction},
		{Name: raw[1], Address: 0x1010, Kind: symbol.SymbolFunction},
	}
	_ = a.Image.SymbolsAt(0x1000)
	r := Inspect(a)
	if r.Language != core.LanguageRust || r.Confidence != core.ConfidenceCertain {
		t.Fatalf("report = %+v", r)
	}
	for i, address := range []uint64{0x1000, 0x1010} {
		s := a.Image.SymbolsAt(address)[0]
		if s.Mangled != raw[i] || s.Source != symbol.SourceRustDemangle {
			t.Fatalf("symbol = %+v", s)
		}
		if s.Name != "foo::bar@0x1000" && s.Name != "foo::bar@0x1010" {
			t.Fatalf("colliding name was not disambiguated: %+v", s)
		}
		if found, ok := a.Image.SymbolByName(raw[i]); !ok || found.Name != s.Name {
			t.Fatalf("encoded alias lookup = %+v, %v", found, ok)
		}
	}
	if a.Image.Symbols[0].Name == a.Image.Symbols[1].Name {
		t.Fatal("distinct Rust functions collapsed into one name")
	}
	if Inspect(a) != r {
		t.Fatal("language inspection is not idempotent")
	}
}

// TestRustCommentAloneDoesNotClaimRust is the regression for /usr/bin/git:
// a package that links one Rust object records rustc in .comment, but the host
// image is still C. A comment can add a note, never the primary language.
func TestRustCommentAloneDoesNotClaimRust(t *testing.T) {
	a := metadataArtifact(t, ".comment", []byte("GCC version\x00rustc version 1.97.1\x00"))
	r := Inspect(a)
	if r.Language != core.LanguageC || r.Confidence != core.ConfidenceNone || len(a.Image.Symbols) != 0 {
		t.Fatalf("comment alone must not select Rust: %+v", r)
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "rustc version 1.97.1") {
		t.Fatalf("linked Rust metadata was dropped: %+v", r.Notes)
	}
}

// TestCppSymbolsSelectCppLayer covers a C++ image without a compiler section:
// a defined Itanium name is the only evidence.
func TestCppSymbolsSelectCppLayer(t *testing.T) {
	a := metadataArtifact(t, ".text", nil)
	a.Image.Symbols = []symbol.Symbol{{Name: "_ZN3dap6TypeOfINS_14ThreadsRequestEE4typeEv", Address: 0x1000, Size: 48, Kind: symbol.SymbolFunction}}
	r := Inspect(a)
	if r.Language != core.LanguageCpp || r.Confidence != core.ConfidenceCertain {
		t.Fatalf("C++ symbol was not selected: %+v", r)
	}
	if len(r.EvidenceOf("symbol")) != 1 {
		t.Fatalf("C++ evidence = %+v", r.Evidence)
	}
}

// TestRustLegacySymbolStaysRust makes sure the C++ detector does not steal a
// Rust legacy name: both use the _ZN prefix, only Rust carries the 17h hash.
func TestRustLegacySymbolStaysRust(t *testing.T) {
	a := metadataArtifact(t, ".text", nil)
	a.Image.Symbols = []symbol.Symbol{{Name: "_ZN3foo3bar17h0123456789abcdefE", Address: 0x1000, Size: 16, Kind: symbol.SymbolFunction}}
	r := Inspect(a)
	if r.Language != core.LanguageRust || r.Confidence != core.ConfidenceCertain {
		t.Fatalf("Rust legacy symbol was misclassified: %+v", r)
	}
}

// TestEmbeddedJavaScriptRuntimeSelectsLanguage covers Bun, Node SEA and Deno:
// a runtime section identifies the executable, even when its native host code
// carries C++ or Rust evidence.
func TestEmbeddedJavaScriptRuntimeSelectsLanguage(t *testing.T) {
	for _, tc := range []struct{ section, runtime string }{
		{".bun", "bun"},
		{".sea", "node"},
		{".node_sea", "node"},
		{".deno", "deno"},
	} {
		t.Run(tc.section, func(t *testing.T) {
			a := metadataArtifact(t, tc.section, []byte{0x90})
			r := Inspect(a)
			if r.Language != core.LanguageJavaScript || r.Runtime != tc.runtime {
				t.Fatalf("language = %s runtime = %q, want javascript/%s", r.Language, r.Runtime, tc.runtime)
			}
			if len(r.EvidenceOf("section")) == 0 {
				t.Fatalf("runtime section evidence = %+v", r.Evidence)
			}
		})
	}
}

func TestMergeGoSymbolsKeepsExactSizeAndProvenance(t *testing.T) {
	a := metadataArtifact(t, ".text", nil)
	a.Image.Symbols = []symbol.Symbol{{Name: "main.Add", Address: 0x1000, Size: 7, Kind: symbol.SymbolFunction}}
	mergeSymbols(a, []symbol.Symbol{
		{Name: "main.Add", Address: 0x1000, Size: 32, Kind: symbol.SymbolFunction, Source: symbol.SourcePCLNTab},
		{Name: "main.main", Address: 0x1020, Size: 32, Kind: symbol.SymbolFunction, Source: symbol.SourcePCLNTab},
	})
	if len(a.Image.Symbols) != 2 || a.Image.Symbols[0].Size != 7 || a.Image.Symbols[0].Source != symbol.SourcePCLNTab {
		t.Fatalf("symbols = %+v", a.Image.Symbols)
	}
}

func TestMergeKeepsGoIdentity(t *testing.T) {
	a := metadataArtifact(t, ".text", nil)
	a.Image.Symbols = []symbol.Symbol{{Name: "pkg.F[go.shape.int]", Address: 0x1000, Size: 12, Kind: symbol.SymbolFunction}}
	identity := &symbol.Identity{Package: "pkg", Function: "F", Family: "pkg.F[T]", TypeArgs: []string{"int"}, Generic: true}
	mergeSymbols(a, []symbol.Symbol{{
		Name: "pkg.F[int]", Mangled: "pkg.F[go.shape.int]", Address: 0x1000, Size: 32,
		Kind: symbol.SymbolFunction, Source: symbol.SourcePCLNTab, Identity: identity,
	}})
	if len(a.Image.Symbols) != 1 {
		t.Fatalf("symbols = %+v", a.Image.Symbols)
	}
	got := a.Image.Symbols[0]
	if got.Name != "pkg.F[int]" || got.Mangled != "pkg.F[go.shape.int]" || got.Size != 12 || got.Source != symbol.SourcePCLNTab {
		t.Fatalf("merged symbol = %+v", got)
	}
	if got.Identity == nil || got.Identity.Family != "pkg.F[T]" || !got.Identity.Generic {
		t.Fatalf("identity = %+v", got.Identity)
	}
}

func TestMergeKeepsSameNameAtDifferentAddresses(t *testing.T) {
	a := metadataArtifact(t, ".text", nil)
	mergeSymbols(a, []symbol.Symbol{
		{Name: "runtime.duffcopy", Address: 0x1000, Size: 16, Kind: symbol.SymbolFunction, Source: symbol.SourcePCLNTab},
		{Name: "runtime.duffcopy", Address: 0x1100, Size: 32, Kind: symbol.SymbolFunction, Source: symbol.SourcePCLNTab},
	})
	if len(a.Image.Symbols) != 2 {
		t.Fatalf("distinct bodies with one name collapsed: %+v", a.Image.Symbols)
	}
	if a.Image.Symbols[0].Size != 16 || a.Image.Symbols[1].Size != 32 {
		t.Fatalf("sizes = %d, %d", a.Image.Symbols[0].Size, a.Image.Symbols[1].Size)
	}
}

func TestMergeRenamesEncodedSymbolInPlace(t *testing.T) {
	a := metadataArtifact(t, ".text", nil)
	a.Image.Symbols = []symbol.Symbol{{Name: "_RNvCs15kBYyAo9fc_7mycrate3add", Address: 0x1000, Size: 12, Kind: symbol.SymbolFunction}}
	Inspect(a)
	if len(a.Image.Symbols) != 1 {
		t.Fatalf("rename duplicated the symbol: %+v", a.Image.Symbols)
	}
	if s := a.Image.Symbols[0]; s.Name != "mycrate::add" || s.Mangled != "_RNvCs15kBYyAo9fc_7mycrate3add" {
		t.Fatalf("symbol = %+v", s)
	}
}

func TestEveryLanguageHasOneLayer(t *testing.T) {
	seen := map[core.Language]bool{}
	for _, layer := range languages {
		if seen[layer.Kind()] {
			t.Fatalf("duplicate layer for %s", layer.Kind())
		}
		seen[layer.Kind()] = true
	}
	for _, want := range []core.Language{core.LanguageC, core.LanguageCpp, core.LanguageGo, core.LanguageRust, core.LanguageJavaScript, core.LanguageObjectiveC, core.LanguageSwift, core.LanguageDotNet} {
		if !seen[want] {
			t.Fatalf("no layer for %s", want)
		}
		if languageFor(want) == nil || languageFor(want).Kind() != want {
			t.Fatalf("lookup failed for %s", want)
		}
	}
	if got := languageFor(core.LanguageUnknown); got.Kind() != core.LanguageC {
		t.Fatalf("unknown kind resolved to %s, want the default C layer", got.Kind())
	}
}

func TestSwiftLayerSelectedAndReported(t *testing.T) {
	a := metadataArtifact(t, "__swift5_types", make([]byte, 4))
	a.Format = core.FormatMachO
	a.Target.OS = core.OSDarwin
	a.Target.Architecture = core.ArchARM64
	report := Inspect(a)
	if report == nil || report.Language != core.LanguageSwift || report.Confidence != core.ConfidenceCertain {
		t.Fatalf("Swift report = %+v", report)
	}
	if detail, ok := report.Detail("swift").(*swift.Report); !ok || detail == nil {
		t.Fatalf("Swift metadata is nil: %+v", report.Details)
	}
	if report.Strings == nil || report.Strings.Layout != core.StringLayoutNulTerminated || report.Strings.Encoding != core.StringEncodingUTF8 {
		t.Fatalf("Swift strings = %+v", report.Strings)
	}
	if got := Inspect(a); got != report {
		t.Fatalf("language inspection is not idempotent: %+v != %+v", got, report)
	}
}

func TestObjectiveCLayerSelectedAndReported(t *testing.T) {
	a := metadataArtifact(t, "__objc_imageinfo", make([]byte, 8))
	a.Format = core.FormatMachO
	a.Target.OS = core.OSDarwin
	a.Target.Architecture = core.ArchARM64
	a.Image.Symbols = []symbol.Symbol{{
		Name: "_ZN3foo3barEv", Address: 0x1000, Size: 16, Kind: symbol.SymbolFunction,
	}}
	report := Inspect(a)
	if report == nil || report.Language != core.LanguageObjectiveC || report.Confidence != core.ConfidenceCertain {
		t.Fatalf("Objective-C report = %+v", report)
	}
	detail, ok := report.Detail("objc").(*objc.Report)
	if !ok || detail.ImageInfo == nil || detail.ImageInfo.Flags != 0 {
		t.Fatalf("Objective-C metadata = %+v", report.Details)
	}
	if report.Strings == nil || report.Strings.Layout != core.StringLayoutCFStringOrNul {
		t.Fatalf("Objective-C strings = %+v", report.Strings)
	}
	if got := Inspect(a); got != report {
		t.Fatalf("language inspection is not idempotent: %+v != %+v", got, report)
	}
}

func TestMergeSymbolsReplacesSyntheticSubPlaceholders(t *testing.T) {
	a := metadataArtifact(t, ".text", nil)
	a.Image.Symbols = []symbol.Symbol{
		{Name: "sub_0x1000", Address: 0x1000, Kind: symbol.SymbolFunction},
		{Name: "custom_fn", Address: 0x2000, Size: 24, Kind: symbol.SymbolFunction},
	}
	recovered := []symbol.Symbol{
		{Name: "main.alpha", Address: 0x1000, Size: 32, Kind: symbol.SymbolFunction, Source: symbol.SourcePCLNTab},
		{Name: "main.beta", Address: 0x2000, Size: 16, Kind: symbol.SymbolFunction, Source: symbol.SourcePCLNTab},
	}
	mergeSymbols(a, recovered)
	if len(a.Image.Symbols) != 3 {
		t.Fatalf("expected 3 symbols (placeholder replaced + distinct custom_fn + recovered beta), got %d: %+v", len(a.Image.Symbols), a.Image.Symbols)
	}
	if s := a.Image.Symbols[0]; s.Name != "main.alpha" || s.Mangled != "" || s.Source != symbol.SourcePCLNTab || s.Size != 32 {
		t.Fatalf("placeholder was not replaced cleanly: %+v", s)
	}
}
