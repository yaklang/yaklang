// Package language is the compiler-metadata layer above container loaders.
// It recovers symbols without decoding instructions or registering new formats.
package language

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/c"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/dotnet"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/golang"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/javascript"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/objc"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/rust"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/swift"
)

// Language describes one language layer: how to recognize its artifacts, how to
// recover the names and ranges of the functions it owns, and which conventions
// replace the platform defaults for those functions.
//
// Detection and recovery belong to the same owner on purpose. A detector that
// cannot recover would otherwise become a label without behavior, and a
// recoverer without a detector would have no way to prove its input matches.
type Language interface {
	Kind() core.Language
	// Strings is the representation this language registers. Decoding uses the
	// model, never the language name.
	Strings() core.Strings
	// Detect returns nil when the image holds no evidence for this language.
	Detect(*core.Artifact) *core.LanguageReport
	// Recover returns the functions this language can name. It must not decode
	// instructions or read outside Artifact.Reader.
	Recover(*core.Artifact) ([]symbol.Symbol, error)
}

// recoveryEvidence lets a language describe what its own recovery found. A
// language that does not implement it adds no recovery line to the report.
type recoveryEvidence interface {
	RecoveryEvidence(count int) core.LanguageEvidence
}

// detailedRecovery lets a language return structured metadata with its
// recovered symbols in the same parse pass. Languages without compiler-owned
// report data keep using Recover.
type detailedRecovery interface {
	RecoverWithReport(*core.Artifact) ([]symbol.Symbol, *core.ObjectiveCReport, error)
}

// swiftRecovery mirrors detailedRecovery for the Swift layer, whose structured
// report is core.SwiftReport.
type swiftRecovery interface {
	RecoverWithSwiftReport(*core.Artifact) ([]symbol.Symbol, *core.SwiftReport, error)
}

// languages lists every registered layer. The C layer is first and always
// detects with the lowest confidence, so Inspect always has a result.
// javascript runs before rust and cpp: a runtime-owned section identifies the
// executable even when one dependency leaves Rust or C++ names behind. Rust runs
// before cpp because a Rust legacy name also parses as an Itanium encoding.
var languages = []Language{c.C{}, swift.Swift{}, objc.ObjectiveC{}, javascript.JavaScript{}, dotnet.DotNet{}, golang.Golang{}, rust.Rust{}, cppLayer{}}

// languageFor returns the layer for a kind. An unknown kind resolves to the
// default C layer: a native artifact always has a language.
func languageFor(kind core.Language) Language {
	for _, candidate := range languages {
		if candidate.Kind() == kind {
			return candidate
		}
	}
	return c.C{}
}

func confidenceRank(confidence string) int {
	switch confidence {
	case core.ConfidenceCertain:
		return 3
	case core.ConfidenceLikely:
		return 2
	case core.ConfidenceNone:
		return 1
	}
	return 0
}

// BytecodeSupport marks a language layer that can recognize and recover a
// bytecode artifact. Native layers do not run on bytecode inputs, and a
// bytecode artifact has no C fallback.
type BytecodeSupport interface {
	SupportsBytecode() bool
}

// Inspect runs before an artifact is exposed to consumers, including before
// Image.SymbolsAt builds its index. Every native artifact gets a report: the C
// layer is the fallback, with no ABI override and a NUL-terminated string
// model. A bytecode artifact gets a report only from a layer that explicitly
// supports bytecode; otherwise its language remains unknown.
//
// Evidence describes compiler presence, not proof that every function in a
// mixed-language executable has the same language or ABI.
func Inspect(a *core.Artifact) *core.LanguageReport {
	if a == nil || a.Image == nil || (a.Kind != core.KindNative && a.Kind != core.KindBytecode) {
		return nil
	}
	if a.Language != nil {
		return a.Language
	}
	if a.Kind == core.KindBytecode {
		return inspectBytecode(a)
	}
	chosen := Language(c.C{})
	report := chosen.Detect(a)
	for _, candidate := range languages {
		detected := candidate.Detect(a)
		if detected == nil || detected.Language != candidate.Kind() {
			continue
		}
		if confidenceRank(detected.Confidence) > confidenceRank(report.Confidence) {
			report, chosen = detected, candidate
		}
	}
	var (
		recovered   []symbol.Symbol
		objcReport  *core.ObjectiveCReport
		swiftReport *core.SwiftReport
		err         error
	)
	switch detailed := chosen.(type) {
	case detailedRecovery:
		recovered, objcReport, err = detailed.RecoverWithReport(a)
	case swiftRecovery:
		recovered, swiftReport, err = detailed.RecoverWithSwiftReport(a)
	default:
		recovered, err = chosen.Recover(a)
	}
	switch {
	case err != nil:
		report.Notes = append(report.Notes, fmt.Sprintf("symbol recovery failed: %v", err))
		// A section name alone is not evidence of a valid table. Without a
		// compiler version, fall back to the default layer and keep the note.
		if report.Runtime == "" {
			failure := report.Notes
			chosen = c.C{}
			report = chosen.Detect(a)
			report.Notes = append(report.Notes, failure...)
		}
	default:
		if objcReport != nil {
			report.ObjectiveC = objcReport
			for _, warning := range objcReport.Warnings {
				report.Notes = append(report.Notes, "objc metadata: "+warning)
			}
		}
		if swiftReport != nil {
			report.Swift = swiftReport
			for _, warning := range swiftReport.Warnings {
				report.Notes = append(report.Notes, "swift metadata: "+warning)
			}
		}
		if len(recovered) > 0 {
			report.Confidence = core.ConfidenceCertain
			if reporter, ok := chosen.(recoveryEvidence); ok {
				report.Evidence = append(report.Evidence, reporter.RecoveryEvidence(len(recovered)))
			}
			mergeSymbols(a, recovered)
		}
	}
	// The model comes from the layer that won, including the C fallback.
	model := chosen.Strings()
	report.Strings = &model
	// Swift images routinely expose classes and methods through the
	// Objective-C runtime. Recover that metadata as mixed-language evidence
	// without changing the Swift language label or ABI.
	if report.Language == core.LanguageSwift && report.ObjectiveC == nil {
		if (objc.ObjectiveC{}).Detect(a) != nil {
			if foreign, foreignReport, foreignErr := (objc.ObjectiveC{}).RecoverWithReport(a); foreignErr == nil && foreignReport != nil {
				report.ObjectiveC = foreignReport
				for _, warning := range foreignReport.Warnings {
					report.Notes = append(report.Notes, "objc metadata: "+warning)
				}
				if len(foreign) > 0 {
					mergeSymbols(a, foreign)
				}
			}
		}
	}
	// A Go image can link Rust code and a Rust image can export Go code. Naming
	// those functions does not change the detected language or its ABI.
	if report.Language != core.LanguageRust {
		if foreign, err := (rust.Rust{}).Recover(a); err == nil && len(foreign) > 0 {
			mergeSymbols(a, foreign)
		}
	}
	disambiguateRustSymbols(a)
	disambiguateSwiftSymbols(a)
	if report.Language != core.LanguageRust {
		if version, ok := rust.CompilerVersion(a); ok {
			report.Notes = append(report.Notes, fmt.Sprintf("image links Rust code (%s) but has no Rust symbol evidence", version))
		}
	}
	if failed := undecodedRustSymbols(a); failed > 0 {
		report.Notes = append(report.Notes, fmt.Sprintf("%d Rust symbols retained their encoded name because demangling failed", failed))
	}
	if report.Language == core.LanguageGo && report.ABI == nil {
		report.Notes = append(report.Notes, "Go ABIInternal is not modelled for this architecture or compiler version")
	}
	a.Image.SetSymbols(a.Image.Symbols)
	a.Language = report
	return report
}

func detectBytecode(a *core.Artifact) (Language, *core.LanguageReport) {
	var chosen Language
	var report *core.LanguageReport
	for _, candidate := range languages {
		support, ok := candidate.(BytecodeSupport)
		if !ok || !support.SupportsBytecode() {
			continue
		}
		detected := candidate.Detect(a)
		if detected == nil || detected.Language != candidate.Kind() {
			continue
		}
		if report == nil || confidenceRank(detected.Confidence) > confidenceRank(report.Confidence) {
			report, chosen = detected, candidate
		}
	}
	if report == nil || chosen == nil {
		return nil, nil
	}
	model := chosen.Strings()
	report.Strings = &model
	return chosen, report
}

// Detect reports bytecode language facts without recovering symbols or
// decoding method bodies. Native artifacts return nil; callers that load an
// artifact use Inspect instead.
func Detect(a *core.Artifact) *core.LanguageReport {
	if a == nil || a.Image == nil || a.Kind != core.KindBytecode {
		return nil
	}
	_, report := detectBytecode(a)
	return report
}

// DetectForCheck reports language facts for a checked header without mutating
// the artifact or recovering native symtab symbols. Detailed compiler metadata
// (Objective-C) is still parsed so check JSON carries the same structural
// summary without entering the full inspect pipeline.
func DetectForCheck(a *core.Artifact) *core.LanguageReport {
	if a == nil || a.Image == nil {
		return nil
	}
	if a.Kind == core.KindBytecode {
		return Detect(a)
	}
	if a.Kind != core.KindNative {
		return nil
	}
	var (
		chosen Language
		report *core.LanguageReport
	)
	for _, candidate := range languages {
		if candidate.Kind() == core.LanguageC {
			continue
		}
		detected := candidate.Detect(a)
		if detected == nil || detected.Language != candidate.Kind() {
			continue
		}
		if detected.Confidence == "" || detected.Confidence == core.ConfidenceNone {
			continue
		}
		if report == nil || confidenceRank(detected.Confidence) > confidenceRank(report.Confidence) {
			report, chosen = detected, candidate
		}
	}
	if chosen == nil || report == nil {
		return nil
	}
	switch detailed := chosen.(type) {
	case detailedRecovery:
		_, objcReport, err := detailed.RecoverWithReport(a)
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("metadata recovery failed: %v", err))
		} else if objcReport != nil {
			report.ObjectiveC = objcReport
			for _, warning := range objcReport.Warnings {
				report.Notes = append(report.Notes, "objc metadata: "+warning)
			}
		}
	case swiftRecovery:
		_, swiftReport, err := detailed.RecoverWithSwiftReport(a)
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("metadata recovery failed: %v", err))
		} else if swiftReport != nil {
			report.Swift = swiftReport
			for _, warning := range swiftReport.Warnings {
				report.Notes = append(report.Notes, "swift metadata: "+warning)
			}
		}
	}
	if report.Language == core.LanguageSwift && report.ObjectiveC == nil && (objc.ObjectiveC{}).Detect(a) != nil {
		if _, objcReport, err := (objc.ObjectiveC{}).RecoverWithReport(a); err == nil && objcReport != nil {
			report.ObjectiveC = objcReport
			for _, warning := range objcReport.Warnings {
				report.Notes = append(report.Notes, "objc metadata: "+warning)
			}
		}
	}
	model := chosen.Strings()
	report.Strings = &model
	return report
}

// inspectBytecode runs only layers that declare bytecode support. A bytecode
// image without a matching layer keeps its language unknown instead of being
// mistaken for C.
func inspectBytecode(a *core.Artifact) *core.LanguageReport {
	chosen, report := detectBytecode(a)
	if report == nil || chosen == nil {
		return nil
	}
	recovered, err := chosen.Recover(a)
	switch {
	case err != nil:
		report.Notes = append(report.Notes, fmt.Sprintf("symbol recovery failed: %v", err))
	case len(recovered) > 0:
		report.Confidence = core.ConfidenceCertain
		if reporter, ok := chosen.(recoveryEvidence); ok {
			report.Evidence = append(report.Evidence, reporter.RecoveryEvidence(len(recovered)))
		}
		mergeSymbols(a, recovered)
	}
	a.Image.SetSymbols(a.Image.Symbols)
	a.Language = report
	return report
}

// Of returns the language recorded on an artifact.
func Of(a *core.Artifact) core.Language {
	if a == nil || a.Language == nil {
		return core.LanguageUnknown
	}
	return a.Language.Language
}

// mergeSymbols applies recovered names to the container symbol table. A
// recovered symbol replaces the name and provenance of the symbol with the same
// encoded name or the same display name, and is appended otherwise. The
// container's exact size wins when it has one: a compiler table often records
// the next entry, padding included.
func isSyntheticSubName(name string, address uint64) bool {
	if address == 0 || !strings.HasPrefix(name, "sub_0x") {
		return false
	}
	return name == "sub_0x"+strconv.FormatUint(address, 16)
}

func mergeSymbols(a *core.Artifact, recovered []symbol.Symbol) {
	type key struct {
		name    string
		address uint64
	}
	known := make(map[key]int, len(a.Image.Symbols))
	var placeholderByAddr map[uint64]int
	for i, s := range a.Image.Symbols {
		known[key{s.Name, s.Address}] = i
		if s.Mangled != "" {
			known[key{s.Mangled, s.Address}] = i
		}
		if s.Source == "" && s.Mangled == "" && s.Kind == symbol.SymbolFunction && isSyntheticSubName(s.Name, s.Address) {
			if placeholderByAddr == nil {
				placeholderByAddr = make(map[uint64]int)
			}
			if _, exists := placeholderByAddr[s.Address]; !exists {
				placeholderByAddr[s.Address] = i
			}
		}
	}
	for _, s := range recovered {
		index, ok := known[key{s.Mangled, s.Address}]
		if !ok || s.Mangled == "" {
			index, ok = known[key{s.Name, s.Address}]
		}
		if ok {
			existing := &a.Image.Symbols[index]
			if s.Name != "" && s.Name != existing.Name {
				if existing.Mangled == "" {
					existing.Mangled = existing.Name
				}
				existing.Name = s.Name
			} else if existing.Mangled == "" && s.Mangled != "" {
				existing.Mangled = s.Mangled
			}
			existing.Source = s.Source
			existing.Convention = s.Convention
			if s.Identity != nil {
				existing.Identity = s.Identity
			}
			if existing.Size == 0 {
				existing.Size = s.Size
			}
			if existing.Kind == symbol.SymbolUnknown {
				existing.Kind = s.Kind
			}
			continue
		}
		if placeholderByAddr != nil {
			if idx, hasPlaceholder := placeholderByAddr[s.Address]; hasPlaceholder {
				existing := &a.Image.Symbols[idx]
				keptSize := existing.Size
				keptKind := existing.Kind
				*existing = s
				if keptSize != 0 {
					existing.Size = keptSize
				}
				if existing.Kind == symbol.SymbolUnknown {
					existing.Kind = keptKind
				}
				delete(placeholderByAddr, s.Address)
				known[key{s.Name, s.Address}] = idx
				if s.Mangled != "" {
					known[key{s.Mangled, s.Address}] = idx
				}
				continue
			}
		}
		known[key{s.Name, s.Address}] = len(a.Image.Symbols)
		if s.Mangled != "" {
			known[key{s.Mangled, s.Address}] = len(a.Image.Symbols)
		}
		a.Image.Symbols = append(a.Image.Symbols, s)
	}
	sort.SliceStable(a.Image.Symbols, func(i, j int) bool { return a.Image.Symbols[i].Address < a.Image.Symbols[j].Address })
}

// disambiguateRustSymbols separates decoded names that collide. The decoder
// omits crate hashes, so two monomorphizations can share a display name; merging
// them would create one SSA function with two bodies.
func disambiguateRustSymbols(a *core.Artifact) {
	addresses := make(map[string]uint64)
	ambiguous := make(map[string]bool)
	for i := range a.Image.Symbols {
		s := &a.Image.Symbols[i]
		if s.Source != symbol.SourceRustDemangle {
			continue
		}
		if address, exists := addresses[s.Name]; exists && address != s.Address {
			ambiguous[s.Name] = true
		}
		addresses[s.Name] = s.Address
	}
	for i := range a.Image.Symbols {
		s := &a.Image.Symbols[i]
		if s.Source == symbol.SourceRustDemangle && ambiguous[s.Name] {
			s.Name = fmt.Sprintf("%s@0x%x", s.Name, s.Address)
		}
	}
}

// disambiguateSwiftSymbols separates Swift symbols whose readable spellings
// collide (generic specializations, thunks, or overloads). The encoded alias is
// already retained in Mangled; the display name gets the address suffix.
func disambiguateSwiftSymbols(a *core.Artifact) {
	addresses := make(map[string]uint64)
	ambiguous := make(map[string]bool)
	for i := range a.Image.Symbols {
		s := &a.Image.Symbols[i]
		if s.Source != symbol.SourceSwiftDemangle || s.Imported || s.Address == 0 {
			continue
		}
		if address, exists := addresses[s.Name]; exists && address != s.Address {
			ambiguous[s.Name] = true
		}
		addresses[s.Name] = s.Address
	}
	for i := range a.Image.Symbols {
		s := &a.Image.Symbols[i]
		if s.Source == symbol.SourceSwiftDemangle && !s.Imported && s.Address != 0 && ambiguous[s.Name] {
			s.Name = fmt.Sprintf("%s@0x%x", s.Name, s.Address)
		}
	}
}

// undecodedRustSymbols counts encoded Rust names the decoder did not handle.
// They keep their linker name so a caller still sees the address and size.
func undecodedRustSymbols(a *core.Artifact) int {
	count := 0
	for i := range a.Image.Symbols {
		s := &a.Image.Symbols[i]
		if s.Source == symbol.SourceRustDemangle || s.Mangled != "" {
			continue
		}
		if rust.IsMangled(s.Name) {
			count++
		}
	}
	return count
}
