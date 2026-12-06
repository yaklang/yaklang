package ssaapi

import (
	"sync"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// ruleLanguagesByProgramLanguage caches the rule-language sets declared by the
// frontends. The producer is deterministic per language, so one builder
// instantiation per language is enough.
var ruleLanguagesByProgramLanguage sync.Map // ssaconfig.Language -> map[ssaconfig.Language]struct{}

// RuleLanguagesFor returns the languages whose SyntaxFlow rules may run on a
// program compiled as language: the program's own language plus every language
// its frontend declares through ssa.Builder.GetRuleLanguages. C++ declares C, so
// RuleLanguagesFor(CPP) is {c, cpp} while RuleLanguagesFor(C) is {c}. General
// rules are not part of this set; every scan adds them on its own.
//
// An unknown or empty language returns nil, which callers treat as "no
// language restriction change". The returned map is shared and must not be
// mutated.
func RuleLanguagesFor(language ssaconfig.Language) map[ssaconfig.Language]struct{} {
	language = ssaconfig.CanonicalLanguage(language)
	if language == "" {
		return nil
	}
	if cached, ok := ruleLanguagesByProgramLanguage.Load(language); ok {
		return cached.(map[ssaconfig.Language]struct{})
	}

	languages := map[ssaconfig.Language]struct{}{language: {}}
	if create, ok := BuilderCreatorFor(language); ok {
		if builder := create(); builder != nil {
			for _, declared := range builder.GetRuleLanguages() {
				if canonical := ssaconfig.CanonicalLanguage(declared); canonical != "" {
					languages[canonical] = struct{}{}
				}
			}
		}
	}

	ruleLanguagesByProgramLanguage.Store(language, languages)
	return languages
}
