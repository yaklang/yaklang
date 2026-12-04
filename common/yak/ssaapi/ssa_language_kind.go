package ssaapi

import (
	"context"
	"sort"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// LanguageKind is the form of a registered frontend: a source form parses
// source text, a binary form lifts or decompiles an artifact of the same
// language.
type LanguageKind string

const (
	LanguageKindSource LanguageKind = "source"
	LanguageKindBinary LanguageKind = "binary"
	// LanguageKindAll is a scan request, never a registration kind.
	LanguageKindAll LanguageKind = "all"
)

// LanguageBuilder is one registered frontend of a language. A source entry sets
// Builder; a binary entry sets Compile and Match. ssa_compile supplies the
// binary compiler because it owns reify and the Java decompiler.
type LanguageBuilder struct {
	Kind    LanguageKind
	Builder ssa.CreateBuilder

	Compile func(ctx context.Context, cfg *ssaconfig.Config, target string, extra ...ssaconfig.Option) ([]*Program, []BinaryCoverage, error)
	Match   func(ctx context.Context, path string) (bool, error)
}

// BinaryCoverage reports how much of one binary input produced a program. A
// frontend that cannot enumerate its input leaves it nil. Scanned counts
// members that produced scannable source, including degraded ones. Failed
// counts members that produced none, such as a class file version the
// decompiler rejects and replaces with a comment. Excluded counts intentional
// skips. Partial is true when any member failed or was degraded. An input that
// yields no scannable source still returns a record with Scanned 0, so a batch
// scan can name every input it attempted.
type BinaryCoverage struct {
	Input    string   `json:"input"`
	Language string   `json:"language"`
	Scanned  int      `json:"scanned"`
	Excluded int      `json:"excluded"`
	Failed   int      `json:"failed"`
	Reasons  []string `json:"reasons,omitempty"`
	Partial  bool     `json:"partial"`
}

// LanguageFrontend is one registered frontend together with its language.
type LanguageFrontend struct {
	Language ssaconfig.Language
	LanguageBuilder
}

// RegisterBinaryFrontend adds the binary form of a language next to its source
// form. The language id stays the same: a lifted executable is a C program and
// a decompiled archive is a Java program, not a new language.
func RegisterBinaryFrontend(language ssaconfig.Language, frontend LanguageBuilder) {
	frontend.Kind = LanguageKindBinary
	language = ssaconfig.CanonicalLanguage(language)
	LanguageBuilderCreater[language] = append(LanguageBuilderCreater[language], frontend)
}

// LanguageFrontends lists the frontends of a kind ordered by language.
func LanguageFrontends(kind LanguageKind) []LanguageFrontend {
	languages := make([]ssaconfig.Language, 0, len(LanguageBuilderCreater))
	for language := range LanguageBuilderCreater {
		languages = append(languages, language)
	}
	sort.Slice(languages, func(i, j int) bool { return languages[i] < languages[j] })

	var frontends []LanguageFrontend
	for _, language := range languages {
		for _, frontend := range LanguageBuilderCreater[language] {
			if kind == LanguageKindAll || frontend.Kind == kind {
				frontends = append(frontends, LanguageFrontend{language, frontend})
			}
		}
	}
	return frontends
}
