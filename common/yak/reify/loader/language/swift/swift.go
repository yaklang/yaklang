// Package swift is the Swift language layer. It recognizes Mach-O images that
// carry Swift compiler metadata (__swift5_* sections) or Swift-mangled symbols,
// recovers Swift ABI metadata structures, and demangles Swift symbol names.
package swift

import (
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// Swift implements the language layer for Swift Mach-O images.
type Swift struct{}

func (Swift) Kind() core.Language { return core.LanguageSwift }

// Strings uses NUL-terminated UTF-8 bytes: Swift string literals and
// __swift5_reflstr data are UTF-8 C strings in the image.
func (Swift) Strings() core.Strings {
	return core.Strings{Layout: core.StringLayoutNulTerminated, Encoding: core.StringEncodingUTF8}
}

func isSwiftSection(name string) bool {
	base := sectionBaseName(name)
	return strings.HasPrefix(base, "__swift5_") || strings.HasPrefix(base, "__swift_as_")
}

// Detect reports Swift presence from compiler-owned __swift5_* sections or
// Swift-mangled symbol names. Section evidence is certain; symbol evidence
// without metadata sections is likely.
func (Swift) Detect(a *core.Artifact) *core.LanguageReport {
	if a == nil || a.Image == nil {
		return nil
	}
	report := &core.LanguageReport{Language: core.LanguageSwift, Confidence: core.ConfidenceNone}
	seenSections := make(map[string]bool)
	for index := range a.Image.Sections {
		section := &a.Image.Sections[index]
		if !isSwiftSection(section.Name) || seenSections[section.Name] {
			continue
		}
		seenSections[section.Name] = true
		report.Confidence = core.ConfidenceCertain
		report.Evidence = append(report.Evidence, core.LanguageEvidence{Source: "section", Detail: section.Name})
	}
	seenSymbols := 0
	for index := range a.Image.Symbols {
		item := &a.Image.Symbols[index]
		encoded := item.Mangled
		if encoded == "" {
			encoded = item.Name
		}
		if _, ok := swiftPrefix(encoded); !ok {
			continue
		}
		if report.Confidence == core.ConfidenceNone {
			report.Confidence = core.ConfidenceLikely
		}
		if seenSymbols < 3 {
			report.Evidence = append(report.Evidence, core.LanguageEvidence{Source: "symbol", Detail: encoded})
			seenSymbols++
		}
	}
	if len(report.Evidence) == 0 {
		return nil
	}
	return report
}

// RecoveryEvidence reports how many Swift symbols were recovered.
func (Swift) RecoveryEvidence(count int) core.LanguageEvidence {
	return core.LanguageEvidence{
		Source: symbol.SourceSwiftDemangle,
		Detail: fmt.Sprintf("%d symbols", count),
	}
}

// Recover returns the demangled symbols recovered by RecoverWithReport.
func (layer Swift) Recover(a *core.Artifact) ([]symbol.Symbol, error) {
	recovered, _, err := layer.RecoverWithReport(a)
	return recovered, err
}

// RecoverWithDetail implements the generic detailed-recovery contract.
func (layer Swift) RecoverWithDetail(a *core.Artifact) ([]symbol.Symbol, core.ReportDetail, error) {
	recovered, report, err := layer.RecoverWithReport(a)
	if err != nil || report == nil {
		return recovered, nil, err
	}
	return recovered, report, nil
}

// RecoverWithReport parses Swift metadata once and returns both the
// structured report and demangled Swift symbols.
func (layer Swift) RecoverWithReport(a *core.Artifact) ([]symbol.Symbol, *Report, error) {
	if a == nil || a.Image == nil || a.Reader == nil {
		return nil, nil, fmt.Errorf("swift: artifact has no readable image")
	}
	parser := newMetadataParser(a)
	report := parser.parse()
	recovered, failed := recoverSwiftSymbols(a)
	if failed > 0 {
		report.Warnings = append(report.Warnings,
			fmt.Sprintf("%d Swift symbols retained their encoded name because demangling failed", failed))
	}
	return recovered, report, nil
}

func recoverSwiftSymbols(a *core.Artifact) ([]symbol.Symbol, int) {
	seen := make(map[string]bool)
	result := make([]symbol.Symbol, 0)
	failed := 0
	for index := range a.Image.Symbols {
		item := &a.Image.Symbols[index]
		if item.Source == symbol.SourceSwiftDemangle {
			continue
		}
		original := item.Mangled
		if original == "" {
			original = item.Name
		}
		if _, ok := swiftPrefix(original); !ok {
			continue
		}
		decoded, ok := Demangle(original)
		if !ok || decoded.Display == "" || decoded.Display == original {
			failed++
			continue
		}
		key := decoded.Display + "@0x" + fmt.Sprintf("%x", item.Address)
		if seen[key] {
			continue
		}
		seen[key] = true
		identity := &symbol.Identity{
			Package:  decoded.Module,
			Receiver: decoded.Receiver,
			Function: decoded.Function,
		}
		result = append(result, symbol.Symbol{
			Name:       decoded.Display,
			Mangled:    original,
			Address:    item.Address,
			Size:       item.Size,
			Kind:       item.Kind,
			Imported:   item.Imported,
			Dynamic:    item.Dynamic,
			Library:    item.Library,
			Source:     symbol.SourceSwiftDemangle,
			Convention: item.Convention,
			Identity:   identity,
		})
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Address != result[j].Address {
			return result[i].Address < result[j].Address
		}
		return result[i].Name < result[j].Name
	})
	return result, failed
}
