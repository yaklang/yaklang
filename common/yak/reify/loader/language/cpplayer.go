package language

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader/language/rust"
)

// cppLayer detects C++ code from its Itanium symbol encoding. A C++ image has
// no compiler-owned section of its own, so the name is the only evidence; the
// layer adds no recovery step and keeps the C string model.
type cppLayer struct{}

func (cppLayer) Kind() core.Language { return core.LanguageCpp }

func (cppLayer) Detect(a *core.Artifact) *core.LanguageReport {
	if a == nil || a.Image == nil {
		return nil
	}
	report := &core.LanguageReport{Language: core.LanguageCpp}
	for _, s := range a.Image.Symbols {
		name := s.Name
		if s.Mangled != "" {
			name = s.Mangled
		}
		if !isCppName(name) {
			continue
		}
		report.Evidence = append(report.Evidence, core.LanguageEvidence{Source: "symbol", Detail: name})
		if !s.Imported {
			report.Confidence = core.ConfidenceCertain
			return report
		}
		report.Confidence = core.ConfidenceLikely
	}
	if report.Confidence == "" {
		return nil
	}
	return report
}

// isCppName reports an Itanium encoding. Rust v0 names start with _R and Rust
// legacy names share _ZN, so the Rust marker excludes the latter.
func isCppName(name string) bool {
	if !strings.HasPrefix(name, "_Z") && !strings.HasPrefix(name, "__Z") {
		return false
	}
	if strings.HasPrefix(name, "_R") || strings.HasPrefix(name, "__R") {
		return false
	}
	return !rust.IsMangled(name)
}

func (cppLayer) Recover(*core.Artifact) ([]symbol.Symbol, error) { return nil, nil }

// Strings keeps the platform default. C++ std::string layouts vary with the
// standard library version, and the layer does not claim to model them.
func (cppLayer) Strings() core.Strings {
	return core.Strings{Layout: core.StringLayoutNulTerminated, Encoding: core.StringEncodingBytes}
}
