//go:build !irify_exclude

package ssaapi

import (
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/c2ssa"
	"github.com/yaklang/yaklang/common/yak/python/python2ssa"
	"github.com/yaklang/yaklang/common/yak/typescript/ts2ssa"
	"github.com/yaklang/yaklang/common/yak/yak2ssa"

	//js2ssa "github.com/yaklang/yaklang/common/yak/JS2ssa"
	"github.com/yaklang/yaklang/common/yak/bash/bash2ssa"
	cpp2ssa "github.com/yaklang/yaklang/common/yak/cpp/cpp2ssa"
	"github.com/yaklang/yaklang/common/yak/csharp/csharp2ssa"
	"github.com/yaklang/yaklang/common/yak/erlang/erlang2ssa"
	"github.com/yaklang/yaklang/common/yak/fortran/fortran2ssa"
	"github.com/yaklang/yaklang/common/yak/go2ssa"
	"github.com/yaklang/yaklang/common/yak/java/java2ssa"
	"github.com/yaklang/yaklang/common/yak/kotlin/kotlin2ssa"
	"github.com/yaklang/yaklang/common/yak/lua/lua2ssa"
	"github.com/yaklang/yaklang/common/yak/objc/objc2ssa"
	"github.com/yaklang/yaklang/common/yak/perl/perl2ssa"
	"github.com/yaklang/yaklang/common/yak/php/php2ssa"
	"github.com/yaklang/yaklang/common/yak/rlang"
	"github.com/yaklang/yaklang/common/yak/ruby/ruby2ssa"
	"github.com/yaklang/yaklang/common/yak/rust/rust2ssa"
	"github.com/yaklang/yaklang/common/yak/scala/scala2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/swift/swift2ssa"
)

// LanguageBuilderCreater lists the frontends of every language. Each language
// has one source entry here; ssa_compile appends the binary form of the
// languages it can lift or decompile.
var LanguageBuilderCreater = map[ssaconfig.Language][]LanguageBuilder{
	ssaconfig.Yak:     {{Kind: LanguageKindSource, Builder: yak2ssa.CreateBuilder}},
	ssaconfig.PHP:     {{Kind: LanguageKindSource, Builder: php2ssa.CreateBuilder}},
	ssaconfig.JAVA:    {{Kind: LanguageKindSource, Builder: java2ssa.CreateBuilder}},
	ssaconfig.GO:      {{Kind: LanguageKindSource, Builder: go2ssa.CreateBuilder}},
	ssaconfig.C:       {{Kind: LanguageKindSource, Builder: c2ssa.CreateBuilder}},
	ssaconfig.CPP:     {{Kind: LanguageKindSource, Builder: cpp2ssa.CreateBuilder}},
	ssaconfig.TS:      {{Kind: LanguageKindSource, Builder: ts2ssa.CreateBuilder}},
	ssaconfig.PYTHON:  {{Kind: LanguageKindSource, Builder: python2ssa.CreateBuilder}},
	ssaconfig.CSHARP:  {{Kind: LanguageKindSource, Builder: csharp2ssa.CreateBuilder}},
	ssaconfig.BASH:    {{Kind: LanguageKindSource, Builder: bash2ssa.CreateBuilder}},
	ssaconfig.LUA:     {{Kind: LanguageKindSource, Builder: lua2ssa.CreateBuilder}},
	ssaconfig.RUST:    {{Kind: LanguageKindSource, Builder: rust2ssa.CreateBuilder}},
	ssaconfig.KOTLIN:  {{Kind: LanguageKindSource, Builder: kotlin2ssa.CreateBuilder}},
	ssaconfig.SCALA:   {{Kind: LanguageKindSource, Builder: scala2ssa.CreateBuilder}},
	ssaconfig.OBJC:    {{Kind: LanguageKindSource, Builder: objc2ssa.CreateBuilder}},
	ssaconfig.SWIFT:   {{Kind: LanguageKindSource, Builder: swift2ssa.CreateBuilder}},
	ssaconfig.PERL:    {{Kind: LanguageKindSource, Builder: perl2ssa.CreateBuilder}},
	ssaconfig.ERLANG:  {{Kind: LanguageKindSource, Builder: erlang2ssa.CreateBuilder}},
	ssaconfig.RUBY:    {{Kind: LanguageKindSource, Builder: ruby2ssa.CreateBuilder}},
	ssaconfig.R:       {{Kind: LanguageKindSource, Builder: rlang.CreateBuilder}},
	ssaconfig.FORTRAN: {{Kind: LanguageKindSource, Builder: fortran2ssa.CreateBuilder}},
}

// BuilderCreatorFor returns the source frontend factory for a language. Aliases
// are resolved first, so js and ts both select the typescript builder.
func BuilderCreatorFor(language ssaconfig.Language) (ssa.CreateBuilder, bool) {
	for _, frontend := range LanguageBuilderCreater[ssaconfig.CanonicalLanguage(language)] {
		if frontend.Kind == LanguageKindSource && frontend.Builder != nil {
			return frontend.Builder, true
		}
	}
	return nil, false
}

// ArchiveCodeSourceOpener opens a code source that is itself an archive.
type ArchiveCodeSourceOpener func(local string, recursive bool) (fi.FileSystem, error)

// archiveCodeSourceOpeners lets a language open its own archive. A jar is one
// opaque file to a walk, and only the language that produced it knows how its
// classes become readable source; a language without archives is absent here.
var archiveCodeSourceOpeners = map[ssaconfig.Language]ArchiveCodeSourceOpener{
	ssaconfig.JAVA: java2ssa.OpenArchiveCodeSource,
}
