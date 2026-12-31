// Package objc is the Objective-C language layer. It recognizes Mach-O images
// that carry Objective-C compiler metadata, recovers classes, metaclasses,
// methods, properties, ivars, protocols, categories, selectors and msgSend
// stubs from those sections, and exposes method implementations as symbols.
//
// Reading the metadata stays in this layer: the container loader only decodes
// the Mach-O headers, sections and fixups, and hands the artifact over.
package objc

import (
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// ObjectiveC implements the language layer for Objective-C images.
type ObjectiveC struct{}

func (ObjectiveC) Kind() core.Language { return core.LanguageObjectiveC }

// Strings registers the composite CFString-or-NUL representation: an address in
// a __cfstring section is a constant CFString descriptor; every other address
// is NUL-terminated C bytes used for selectors, class names and C literals.
func (ObjectiveC) Strings() core.Strings {
	return core.Strings{Layout: core.StringLayoutCFStringOrNul, Encoding: core.StringEncodingBytes}
}

func sectionBaseName(name string) string {
	if index := strings.LastIndexByte(name, ','); index >= 0 {
		return name[index+1:]
	}
	return name
}

var objcRuntimeImports = map[string]bool{
	"objc_msgSend":                true,
	"objc_msgSendSuper":           true,
	"objc_msgSendSuper2":          true,
	"objc_msgSend_stret":          true,
	"objc_msgSendSuper_stret":     true,
	"objc_msgSendSuper2_stret":    true,
	"objc_msgSend_fpret":          true,
	"objc_alloc":                  true,
	"objc_allocWithZone":          true,
	"objc_release":                true,
	"objc_retain":                 true,
	"objc_autorelease":            true,
	"objc_autoreleaseReturnValue": true,
	"objc_storeStrong":            true,
	"objc_copyWeak":               true,
	"objc_initWeak":               true,
	"objc_destroyWeak":            true,
}

// Detect reports Objective-C presence from compiler-owned __objc_* sections or
// imported Objective-C runtime entry points. Substantive Objective-C metadata
// sections (anything beyond a bare __objc_imageinfo) are certain; an isolated
// __objc_imageinfo section (commonly emitted by Apple's linker in CGO Go and
// C/C++ binaries that link Apple frameworks without containing ObjC classes or
// selectors) or runtime imports without metadata sections are only likely.
func (ObjectiveC) Detect(a *core.Artifact) *core.LanguageReport {
	if a == nil || a.Image == nil {
		return nil
	}
	report := &core.LanguageReport{Language: core.LanguageObjectiveC, Confidence: core.ConfidenceNone}
	seenSections := make(map[string]bool)
	hasSubstantiveSection := false
	hasImageInfo := false
	hasCFString := false
	for index := range a.Image.Sections {
		section := &a.Image.Sections[index]
		base := sectionBaseName(section.Name)
		if base == "__cfstring" {
			hasCFString = true
			continue
		}
		if !strings.HasPrefix(base, "__objc_") || seenSections[section.Name] {
			continue
		}
		seenSections[section.Name] = true
		if base == "__objc_imageinfo" {
			hasImageInfo = true
		} else {
			hasSubstantiveSection = true
		}
		report.Evidence = append(report.Evidence, core.LanguageEvidence{Source: "section", Detail: section.Name})
	}
	seenImports := make(map[string]bool)
	hasObjCImport := false
	for index := range a.Image.Symbols {
		item := &a.Image.Symbols[index]
		if !item.Imported {
			continue
		}
		name := strings.TrimPrefix(item.Name, "_")
		if !objcRuntimeImports[name] || seenImports[name] {
			continue
		}
		seenImports[name] = true
		hasObjCImport = true
		report.Evidence = append(report.Evidence, core.LanguageEvidence{Source: "symbol", Detail: name})
	}
	if len(report.Evidence) == 0 {
		return nil
	}
	if hasSubstantiveSection || (hasImageInfo && (hasCFString || hasObjCImport)) {
		report.Confidence = core.ConfidenceCertain
	} else {
		report.Confidence = core.ConfidenceLikely
	}
	return report
}

// RecoveryEvidence reports how many Objective-C symbols were recovered.
func (ObjectiveC) RecoveryEvidence(count int) core.LanguageEvidence {
	return core.LanguageEvidence{
		Source: symbol.SourceObjCMetadata,
		Detail: fmt.Sprintf("%d functions", count),
	}
}

// Recover returns the symbols recovered by RecoverWithReport.
func (layer ObjectiveC) Recover(a *core.Artifact) ([]symbol.Symbol, error) {
	recovered, _, err := layer.RecoverWithReport(a)
	return recovered, err
}

// RecoverWithDetail implements the generic detailed-recovery contract.
func (layer ObjectiveC) RecoverWithDetail(a *core.Artifact) ([]symbol.Symbol, core.ReportDetail, error) {
	recovered, report, err := layer.RecoverWithReport(a)
	if err != nil || report == nil {
		return recovered, nil, err
	}
	return recovered, report, nil
}

// RecoverWithReport parses the Objective-C metadata once and returns both the
// structured report and the recovered method/stub symbols.
func (layer ObjectiveC) RecoverWithReport(a *core.Artifact) ([]symbol.Symbol, *Report, error) {
	if a == nil || a.Image == nil || a.Reader == nil {
		return nil, nil, fmt.Errorf("objc: artifact has no readable image")
	}
	parser := newMetadataParser(a)
	report := parser.parse()
	return parser.recoveredSymbols(), report, nil
}

func (p *metadataParser) recoveredSymbols() []symbol.Symbol {
	seen := make(map[string]bool)
	result := make([]symbol.Symbol, 0)
	add := func(item symbol.Symbol) {
		if item.Address == 0 || item.Name == "" {
			return
		}
		key := fmt.Sprintf("%s@0x%x", item.Name, item.Address)
		if seen[key] {
			return
		}
		seen[key] = true
		result = append(result, item)
	}
	for index := range p.report.Classes {
		class := &p.report.Classes[index]
		for _, method := range class.Methods {
			if method.Address == 0 || method.Name == "" {
				continue
			}
			add(symbol.Symbol{
				Name:    "-[" + class.Name + " " + method.Name + "]",
				Address: method.Address,
				Kind:    symbol.SymbolFunction,
				Source:  symbol.SourceObjCMetadata,
				Identity: &symbol.Identity{
					Receiver: class.Name,
					Function: method.Name,
				},
			})
		}
		for _, method := range class.ClassMethods {
			if method.Address == 0 || method.Name == "" {
				continue
			}
			add(symbol.Symbol{
				Name:    "+[" + class.Name + " " + method.Name + "]",
				Address: method.Address,
				Kind:    symbol.SymbolFunction,
				Source:  symbol.SourceObjCMetadata,
				Identity: &symbol.Identity{
					Receiver: class.Name,
					Function: method.Name,
				},
			})
		}
	}
	for index := range p.report.Categories {
		category := &p.report.Categories[index]
		receiver := category.Class
		if category.Name != "" {
			receiver = category.Class + "(" + category.Name + ")"
		}
		for _, method := range category.Methods {
			if method.Address == 0 || method.Name == "" {
				continue
			}
			add(symbol.Symbol{
				Name:    "-[" + receiver + " " + method.Name + "]",
				Address: method.Address,
				Kind:    symbol.SymbolFunction,
				Source:  symbol.SourceObjCMetadata,
				Identity: &symbol.Identity{
					Receiver: receiver,
					Function: method.Name,
				},
			})
		}
		for _, method := range category.ClassMethods {
			if method.Address == 0 || method.Name == "" {
				continue
			}
			add(symbol.Symbol{
				Name:    "+[" + receiver + " " + method.Name + "]",
				Address: method.Address,
				Kind:    symbol.SymbolFunction,
				Source:  symbol.SourceObjCMetadata,
				Identity: &symbol.Identity{
					Receiver: receiver,
					Function: method.Name,
				},
			})
		}
	}
	for _, stub := range p.report.MsgSendStubs {
		if stub.Selector == "" {
			continue
		}
		add(symbol.Symbol{
			Name:    "objc_msgSend$" + stub.Selector,
			Address: stub.Address,
			Kind:    symbol.SymbolFunction,
			Source:  symbol.SourceObjCMetadata,
			Identity: &symbol.Identity{
				Receiver:  "objc_msgSend",
				Function:  stub.Selector,
				Synthetic: true,
			},
		})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Address != result[j].Address {
			return result[i].Address < result[j].Address
		}
		return result[i].Name < result[j].Name
	})
	return result
}
