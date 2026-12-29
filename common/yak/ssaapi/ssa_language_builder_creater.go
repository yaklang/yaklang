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

var LanguageBuilderCreater = map[ssaconfig.Language]ssa.CreateBuilder{
	ssaconfig.Yak:     yak2ssa.CreateBuilder,
	ssaconfig.PHP:     php2ssa.CreateBuilder,
	ssaconfig.JAVA:    java2ssa.CreateBuilder,
	ssaconfig.GO:      go2ssa.CreateBuilder,
	ssaconfig.C:       c2ssa.CreateBuilder,
	ssaconfig.CPP:     cpp2ssa.CreateBuilder,
	ssaconfig.TS:      ts2ssa.CreateBuilder,
	ssaconfig.PYTHON:  python2ssa.CreateBuilder,
	ssaconfig.CSHARP:  csharp2ssa.CreateBuilder,
	ssaconfig.BASH:    bash2ssa.CreateBuilder,
	ssaconfig.LUA:     lua2ssa.CreateBuilder,
	ssaconfig.RUST:    rust2ssa.CreateBuilder,
	ssaconfig.KOTLIN:  kotlin2ssa.CreateBuilder,
	ssaconfig.SCALA:   scala2ssa.CreateBuilder,
	ssaconfig.OBJC:    objc2ssa.CreateBuilder,
	ssaconfig.SWIFT:   swift2ssa.CreateBuilder,
	ssaconfig.PERL:    perl2ssa.CreateBuilder,
	ssaconfig.ERLANG:  erlang2ssa.CreateBuilder,
	ssaconfig.RUBY:    ruby2ssa.CreateBuilder,
	ssaconfig.R:       rlang.CreateBuilder,
	ssaconfig.FORTRAN: fortran2ssa.CreateBuilder,
}

// BuilderCreatorFor returns the frontend factory for a language. Aliases are
// resolved first, so js and ts both select the typescript builder.
func BuilderCreatorFor(language ssaconfig.Language) (ssa.CreateBuilder, bool) {
	create, ok := LanguageBuilderCreater[ssaconfig.CanonicalLanguage(language)]
	return create, ok
}

// ArchiveCodeSourceOpener opens a code source that is itself an archive. The
// coverage collector is optional: when set, the reader records each member it
// reads so the compile can report per-input coverage.
type ArchiveCodeSourceOpener func(local string, recursive bool, coverage *ssaconfig.InputCoverageCollector) (fi.FileSystem, error)

// archiveCodeSourceOpeners lets a language open its own archive. A jar is one
// opaque file to a walk, and only the language that produced it knows how its
// classes become readable source; a language without archives is absent here.
var archiveCodeSourceOpeners = map[ssaconfig.Language]ArchiveCodeSourceOpener{
	ssaconfig.JAVA: java2ssa.OpenArchiveCodeSource,
}
