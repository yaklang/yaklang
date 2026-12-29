package ssaapi

import (
	"context"
	"sort"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// BinaryFrontend compiles non-source artifacts (native executables, Java archives)
// directly into SSA programs.
type BinaryFrontend struct {
	Match   func(ctx context.Context, path string) (bool, error)
	Compile func(ctx context.Context, cfg *ssaconfig.Config, target string, extra ...ssaconfig.Option) ([]*Program, []ssaconfig.InputCoverage, error)
}

// BinaryFrontends holds all registered binary/artifact frontends keyed by
// their canonical artifact language id (e.g. binary, jar).
var BinaryFrontends = map[ssaconfig.Language]BinaryFrontend{}

// RegisterBinaryFrontend registers or replaces the binary frontend for a
// language. Map assignment makes repeated registration idempotent.
func RegisterBinaryFrontend(language ssaconfig.Language, frontend BinaryFrontend) {
	BinaryFrontends[ssaconfig.CanonicalLanguage(language)] = frontend
}

// SortedSourceLanguages returns registered source languages in deterministic order.
func SortedSourceLanguages() []ssaconfig.Language {
	return sortedLanguageKeys(LanguageBuilderCreater)
}

// SortedBinaryFrontendLanguages returns registered binary artifact languages in
// deterministic order.
func SortedBinaryFrontendLanguages() []ssaconfig.Language {
	return sortedLanguageKeys(BinaryFrontends)
}

func sortedLanguageKeys[V any](m map[ssaconfig.Language]V) []ssaconfig.Language {
	languages := make([]ssaconfig.Language, 0, len(m))
	for language := range m {
		languages = append(languages, language)
	}
	sort.Slice(languages, func(i, j int) bool { return languages[i] < languages[j] })
	return languages
}
