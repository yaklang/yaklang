package ssa

import (
	"strings"
	"unicode/utf8"
)

// CompileDiagnostic records a bounded example, not an AST or source buffer.
type CompileDiagnostic struct {
	Kind    string `json:"kind"`
	File    string `json:"file"`
	Message string `json:"message"`
}

// CompileInputs describes the prepared project tree. An excluded directory
// is counted once without walking it. File filters run before language
// selection, so files under such directories are never in ExcludedFiles.
// SourceFiles counts language matches before entry-point restriction.
// PlannedFiles counts selected sources, not successful translations.
type CompileInputs struct {
	ExcludedDirs  int `json:"excluded_dirs"`
	ExcludedFiles int `json:"excluded_files"`
	EmptyFiles    int `json:"empty_files"`
	SourceFiles   int `json:"source_files"`
	PlannedFiles  int `json:"planned_files"`
}

// Filtered is independent of Incomplete. An explicit exclusion narrows the
// input without making a successful translation of the selected code fail.
func (in CompileInputs) Filtered() bool {
	return in.ExcludedDirs > 0 || in.ExcludedFiles > 0 || in.EmptyFiles > 0 || in.PlannedFiles < in.SourceFiles
}

type CompileDiagnostics struct {
	Inputs              CompileInputs       `json:"inputs"`
	MemberLimits        int                 `json:"member_limits,omitempty"`
	UnsupportedFeatures int                 `json:"unsupported_features,omitempty"`
	InternalErrors      int                 `json:"internal_errors"`
	ASTErrors           int                 `json:"ast_errors"`
	FileErrors          int                 `json:"file_errors"`
	PreHandlerErrors    int                 `json:"prehandler_errors"`
	ConfigErrors        int                 `json:"config_errors"`
	TemplatesSkipped    int                 `json:"templates_skipped"`
	Examples            []CompileDiagnostic `json:"examples,omitempty"`
}

func (d CompileDiagnostics) Incomplete() bool {
	return d.UnsupportedFeatures+d.MemberLimits+d.InternalErrors+d.ASTErrors+d.FileErrors+d.PreHandlerErrors+d.ConfigErrors+d.TemplatesSkipped > 0
}

// Copy the bounded prefix, otherwise a diagnostic can keep an entire
// source buffer alive. Normalize broken byte sequences before a JSON round trip.
func diagnosticText(text string) string {
	const maxBytes = 512
	if len(text) > maxBytes {
		end := maxBytes
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end]
	}
	return strings.Clone(strings.ToValidUTF8(text, "?"))
}

func (p *Program) RecordCompileDiagnostic(kind, file, message string) {
	if p == nil {
		return
	}
	if app := p.GetApplication(); app != nil {
		p = app
	}
	p.compileDiagnosticsMu.Lock()
	defer p.compileDiagnosticsMu.Unlock()
	d := &p.compileDiagnostics
	switch kind {
	case "unsupported":
		d.UnsupportedFeatures++
	case "member_limit":
		d.MemberLimits++
	case "internal":
		d.InternalErrors++
	case "ast":
		d.ASTErrors++
	case "file":
		d.FileErrors++
	case "config":
		d.ConfigErrors++
	case "template":
		d.TemplatesSkipped++
	default:
		d.PreHandlerErrors++
	}
	if len(d.Examples) < 20 {
		d.Examples = append(d.Examples, CompileDiagnostic{
			Kind: diagnosticText(kind), File: diagnosticText(file), Message: diagnosticText(message),
		})
	}
}

// SetCompileInputs records the scan alongside persisted diagnostics.
func (p *Program) SetCompileInputs(inputs CompileInputs) {
	if p == nil {
		return
	}
	if app := p.GetApplication(); app != nil {
		p = app
	}
	p.compileDiagnosticsMu.Lock()
	p.compileDiagnostics.Inputs = inputs
	p.compileDiagnosticsMu.Unlock()
}

func (p *Program) CompileDiagnostics() CompileDiagnostics { return p.compileSnapshot(true) }

func (p *Program) compileSnapshot(withExamples bool) CompileDiagnostics {
	if p == nil {
		return CompileDiagnostics{}
	}
	if app := p.GetApplication(); app != nil {
		p = app
	}
	p.compileDiagnosticsMu.Lock()
	defer p.compileDiagnosticsMu.Unlock()
	d := p.compileDiagnostics
	if withExamples {
		d.Examples = append([]CompileDiagnostic(nil), d.Examples...)
	} else {
		d.Examples = nil
	}
	return d
}

// CompileIncomplete checks all application and dependency diagnostics
// without copying example strings on the query path.
func (p *Program) CompileIncomplete() bool { return p.compileSnapshot(false).Incomplete() }

// HasMemberLimits reports an interrupted member projection.
func (p *Program) HasMemberLimits() bool { return p.compileSnapshot(false).MemberLimits != 0 }
