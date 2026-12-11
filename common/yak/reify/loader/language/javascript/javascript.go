// Package javascript identifies an image that embeds a JavaScript runtime.
// The marker is a section name owned by the runtime, not a symbol that a
// package could link in by accident: Bun, Node SEA and Deno each create one.
package javascript

import (
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// JavaScript is the embedded-runtime layer. Its native host functions keep the
// platform convention; the layer names the executable, not every function.
type JavaScript struct{}

func (JavaScript) Kind() core.Language { return core.LanguageJavaScript }

// runtimeSections maps a section to the runtime that created it.
var runtimeSections = map[string]string{
	".bun":          "bun",
	".bun_builtins": "bun",
	".sea":          "node",
	".node_sea":     "node",
	".nodejs":       "node",
	".deno":         "deno",
}

func (JavaScript) Detect(a *core.Artifact) *core.LanguageReport {
	if a == nil || a.Image == nil {
		return nil
	}
	runtime := ""
	var evidence []core.LanguageEvidence
	for _, section := range a.Image.Sections {
		name, ok := runtimeSections[section.Name]
		if !ok {
			continue
		}
		if runtime == "" {
			runtime = name
		}
		evidence = append(evidence, core.LanguageEvidence{Source: "section", Detail: section.Name})
	}
	if runtime == "" {
		return nil
	}
	return &core.LanguageReport{
		Language:   core.LanguageJavaScript,
		Confidence: core.ConfidenceCertain,
		Runtime:    runtime,
		Evidence:   evidence,
		Notes: []string{
			"the embedded JavaScript runtime is the host; native functions are compiled C/C++ or Rust and keep their own conventions",
		},
	}
}

// Recover reports no names: the runtime's JavaScript bytecode carries them, not
// the ELF symbol table.
func (JavaScript) Recover(*core.Artifact) ([]symbol.Symbol, error) { return nil, nil }

// Strings keeps the platform default: the layer does not model JavaScript
// values, only the presence of the runtime.
func (JavaScript) Strings() core.Strings {
	return core.Strings{Layout: core.StringLayoutNulTerminated, Encoding: core.StringEncodingBytes}
}
