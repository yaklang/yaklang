package ssaapi

import (
	"context"
	"sort"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// LanguageKind is the form of a registered frontend: source parses source
// text, binary lifts or decompiles an artifact. Artifact frontends register
// under their own language ids (binary, jar) with this kind.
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

	Compile func(ctx context.Context, cfg *ssaconfig.Config, target string, extra ...ssaconfig.Option) ([]*Program, []ssaconfig.InputCoverage, error)
	Match   func(ctx context.Context, path string) (bool, error)
}

// LanguageFrontend is one registered frontend together with its language.
type LanguageFrontend struct {
	Language ssaconfig.Language
	LanguageBuilder
}

// RegisterLanguageFrontend adds a frontend for a language. The kind is part of
// the registration, so one language can hold its source and artifact forms.
// Registering the same kind twice replaces the earlier entry.
func RegisterLanguageFrontend(language ssaconfig.Language, frontend LanguageBuilder) {
	language = ssaconfig.CanonicalLanguage(language)
	frontends := LanguageBuilderCreater[language]
	for i := range frontends {
		if frontends[i].Kind == frontend.Kind {
			frontends[i] = frontend
			LanguageBuilderCreater[language] = frontends
			return
		}
	}
	LanguageBuilderCreater[language] = append(frontends, frontend)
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
