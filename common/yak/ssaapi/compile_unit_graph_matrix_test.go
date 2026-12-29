package ssaapi

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// entryReachabilitySupportedLanguages is the language support matrix for the
// entry cut. A language is listed here only when its frontend implements
// CompileUnitDependencies over the whole project, which is what makes a static
// forward closure sound. Adding a language to this set without implementing the
// graph silently drops files the entry never reaches, so this test keeps the
// matrix and the code in sync.
var entryReachabilitySupportedLanguages = map[ssaconfig.Language]string{
	ssaconfig.GO:     "go2ssa: package + import graph",
	ssaconfig.JAVA:   "java2ssa: package + import + literal Class.forName + Spring component scan",
	ssaconfig.PYTHON: "python2ssa: module + import graph",
	ssaconfig.PHP:    "php2ssa: include/require graph with a dynamic-all edge",
	ssaconfig.C:      "c2ssa: #include graph",
	ssaconfig.OBJC:   "objc2ssa: #import/#include + @import module graph",
	ssaconfig.CSHARP: "csharp2ssa: namespace + using graph",
	ssaconfig.TS:     "ts2ssa: module + import/export graph (also serves JavaScript)",
}

// entryReachabilityUnsupportedReason documents why the remaining frontends must
// keep the full compile. Every entry has a matching frontend method and TODO.
var entryReachabilityUnsupportedReason = map[ssaconfig.Language]string{
	ssaconfig.Yak:     "include takes a runtime string",
	ssaconfig.CPP:     "no compile unit dependency extractor yet",
	ssaconfig.KOTLIN:  "no package/import graph; classpath is external",
	ssaconfig.SCALA:   "no package/import graph; classpath is external",
	ssaconfig.LUA:     "require resolves through package.path at run time",
	ssaconfig.RUST:    "module tree comes from mod/Cargo roots, not extracted",
	ssaconfig.BASH:    "source operands are shell-expanded",
	ssaconfig.SWIFT:   "no module/import graph; Swift files compile as one project scope",
	ssaconfig.PERL:    "no package/import graph; Perl modules resolve at run time",
	ssaconfig.ERLANG:  "no module dependency graph; Erlang calls resolve across modules",
	ssaconfig.RUBY:    "no require/load graph; Ruby constants resolve at run time",
	ssaconfig.R:       "no package dependency graph; R scripts load libraries at run time",
	ssaconfig.FORTRAN: "no module/import graph; Fortran USE modules resolve across files",
}

// TestEntryReachabilityLanguageMatrix pins the support matrix to the code. A
// frontend that flips CompileUnitDependencyGraphComplete without updating the
// table fails here, and so does a table entry with no supporting frontend.
func TestEntryReachabilityLanguageMatrix(t *testing.T) {
	for _, language := range sortedLanguages(LanguageBuilderCreater) {
		create := LanguageBuilderCreater[language]
		if create == nil {
			continue
		}
		builder := create()
		partitioner, ok := builder.(ssa.UnitPartitioner)
		require.Truef(t, ok, "%v builder must implement ssa.UnitPartitioner", language)
		complete := partitioner.CompileUnitDependencyGraphComplete()
		_, listed := entryReachabilitySupportedLanguages[language]
		_, documented := entryReachabilityUnsupportedReason[language]

		if complete {
			require.Truef(t, listed, "%v prunes by entry but is missing from the supported matrix", language)
			require.Falsef(t, documented, "%v is both supported and listed as unsupported", language)
			continue
		}
		require.Falsef(t, listed, "%v is listed as supported but its frontend reports an incomplete graph", language)
		require.Truef(t, documented, "%v falls back to a full compile without a documented reason", language)
	}

	// The matrix must not claim a language the build does not ship. With the
	// regular build this also catches a typo in a language constant.
	for language := range entryReachabilitySupportedLanguages {
		_, ok := LanguageBuilderCreater[language]
		require.Truef(t, ok, "supported matrix lists %v but no builder is registered", language)
	}
}

func sortedLanguages(m map[ssaconfig.Language]ssa.CreateBuilder) []ssaconfig.Language {
	languages := make([]ssaconfig.Language, 0, len(m))
	for language := range m {
		languages = append(languages, language)
	}
	sort.Slice(languages, func(i, j int) bool { return languages[i] < languages[j] })
	return languages
}
