package rust

import (
	"bytes"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// Rust is the Rust language layer. Detection and recovery share one owner so a
// report never labels an image whose symbols this package cannot handle.
type Rust struct{}

func (Rust) Kind() core.Language { return core.LanguageRust }

func (Rust) Detect(a *core.Artifact) *core.LanguageReport {
	report := &core.LanguageReport{Language: core.LanguageRust, Confidence: core.ConfidenceLikely,
		Notes: []string{
			"Rust trait-object dispatch, panic/unwind edges and Rust type layouts are not reconstructed",
			"Rust calling conventions are not stable; scalar examples use the platform ABI as an approximation",
			"without retained symbol names this layer cannot recover Rust function names",
		}}
	for _, s := range a.Image.Symbols {
		name := s.Name
		if s.Mangled != "" {
			name = s.Mangled
		}
		if _, ok := Demangle(name); ok && !s.Imported {
			report.Confidence = core.ConfidenceCertain
			report.Evidence = append(report.Evidence, core.LanguageEvidence{Source: "symbol", Detail: name})
			break
		}
	}
	// Stripped Rust binaries remove .symtab, leaving either dynamic Rust runtime
	// imports or Rust stdlib/panic markers in read-only data. Skip this fallback
	// if an embedded JS runtime section is present so Bun/Deno/Node SEA remain C.
	if len(report.Evidence) == 0 && !hasEmbeddedRuntimeSection(a) {
		for _, s := range a.Image.Symbols {
			switch s.Name {
			case "rust_begin_unwind", "rust_eh_personality", "__rust_alloc", "__rust_dealloc", "rust_panic":
				report.Confidence = core.ConfidenceLikely
				report.Evidence = append(report.Evidence, core.LanguageEvidence{Source: "runtime-symbol", Detail: s.Name})
			}
			if len(report.Evidence) > 0 {
				break
			}
		}
	}
	if len(report.Evidence) == 0 && !hasEmbeddedRuntimeSection(a) && rustRodataCandidate(a) {
		if detail, ok := rustRodataEvidence(a); ok {
			report.Confidence = core.ConfidenceLikely
			report.Evidence = append(report.Evidence, core.LanguageEvidence{Source: "rodata", Detail: detail})
		}
	}
	// A .comment line proves that a Rust object was linked, not that the host
	// image is Rust: git and Bun both record rustc for one dependency.
	if len(report.Evidence) == 0 {
		return nil
	}
	report.Runtime, _ = CompilerVersion(a)
	return report
}

func hasEmbeddedRuntimeSection(a *core.Artifact) bool {
	if a == nil || a.Image == nil {
		return false
	}
	for _, sec := range a.Image.Sections {
		switch sec.Name {
		case ".bun", ".bun_builtins", ".sea", ".node_sea", ".nodejs", ".deno":
			return true
		}
	}
	return false
}

// rustRodataCandidate keeps the 4 MiB rodata scan off ordinary C/C++ images
// whose symbol tables contain only unrelated names. Stripped images (no
// symbols) still use the fallback, and any Rust-like symbol keeps it enabled.
func rustRodataCandidate(a *core.Artifact) bool {
	if a == nil || a.Image == nil {
		return false
	}
	if len(a.Image.Symbols) == 0 {
		return true
	}
	for _, entry := range a.Image.Symbols {
		for _, name := range []string{entry.Name, entry.Mangled} {
			if strings.HasPrefix(name, "_R") || strings.HasPrefix(name, "__R") ||
				strings.Contains(name, "rust_") || strings.Contains(name, "::") {
				return true
			}
		}
	}
	return false
}

func rustRodataEvidence(a *core.Artifact) (string, bool) {
	if a == nil || a.Image == nil || a.Reader == nil {
		return "", false
	}
	// Strong markers emitted by rustc / libstd / libcore in stripped binaries.
	markers := [][]byte{
		[]byte("library/std/src/"),
		[]byte("library/core/src/"),
		[]byte("rust_begin_unwind"),
		[]byte("RUST_BACKTRACE"),
		[]byte("called `Option::unwrap()` on a `None` value"),
		[]byte("called `Result::unwrap()` on an `Err` value"),
	}
	const maxScanPerSection = 4 << 20
	for _, section := range a.Image.Sections {
		if section.FileSize == 0 {
			continue
		}
		switch section.Name {
		case ".rodata", ".rdata", "__TEXT,__cstring", "__TEXT,__const":
		default:
			continue
		}
		size := section.FileSize
		if size > maxScanPerSection {
			size = maxScanPerSection
		}
		const chunkSize = 256 << 10
		const overlap = 64
		buf := make([]byte, chunkSize+overlap)
		for start := uint64(0); start < size; {
			need := size - start
			if need > chunkSize+overlap {
				need = chunkSize + overlap
			}
			n, err := a.Reader.ReadAt(buf[:need], int64(section.FileOffset+start))
			if n <= 0 || (err != nil && n < int(need)) {
				break
			}
			data := buf[:n]
			for _, m := range markers {
				if bytes.Contains(data, m) {
					return string(m), true
				}
			}
			if uint64(n) < need {
				break
			}
			if need <= overlap {
				break
			}
			start += uint64(n - overlap)
		}
	}
	return "", false
}

// CompilerVersion reads the rustc version from .comment. It is available even
// when no Rust symbol survives, so the caller can record linked Rust code
// without promoting it to the primary language.
func CompilerVersion(a *core.Artifact) (string, bool) {
	if a == nil || a.Image == nil || a.Reader == nil {
		return "", false
	}
	for _, section := range a.Image.Sections {
		if section.Name != ".comment" || section.FileSize == 0 || section.FileSize > 64<<10 {
			continue
		}
		data, err := a.Reader.Bytes(section.FileOffset, section.FileSize)
		if err != nil {
			continue
		}
		for _, line := range bytes.Split(data, []byte{0}) {
			if bytes.HasPrefix(line, []byte("rustc version ")) {
				return string(line), true
			}
		}
	}
	return "", false
}

// Recover turns the container's encoded Rust names into display names. It adds
// no address and does not guess: a name the decoder rejects keeps its linker
// form and is counted as a limit by the caller.
func (Rust) Recover(a *core.Artifact) ([]symbol.Symbol, error) {
	var recovered []symbol.Symbol
	for _, s := range a.Image.Symbols {
		if s.Imported || s.Address == 0 || s.Source == symbol.SourceRustDemangle {
			continue
		}
		encoded := s.Name
		if s.Mangled != "" {
			encoded = s.Mangled
		}
		readable, ok := Demangle(encoded)
		if !ok {
			continue
		}
		kind := s.Kind
		if kind == symbol.SymbolUnknown {
			kind = symbol.SymbolFunction
		}
		recovered = append(recovered, symbol.Symbol{Name: readable, Mangled: encoded, Address: s.Address,
			Size: s.Size, Kind: kind, Source: symbol.SourceRustDemangle})
	}
	return recovered, nil
}

// Strings reports the &str layout: a pointer and a length. A String adds a
// capacity word to the same pointer and length; both are UTF-8.
func (Rust) Strings() core.Strings {
	return core.Strings{Layout: core.StringLayoutPointerLength, Encoding: core.StringEncodingUTF8, ValidateUTF8: true}
}
