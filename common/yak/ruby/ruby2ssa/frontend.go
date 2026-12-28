package ruby2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/antlr4util"
	rubyparser "github.com/yaklang/yaklang/common/yak/ruby/ruby2ssa/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Frontend parses Ruby with the generated ANTLR4 grammar. An unsupported
// statement no longer replaces all of the file's parse contexts with tokens.
func Frontend(src string, caches ...*ssa.AntlrCache) (rubyparser.IProgramContext, error) {
	src = preprocessRuby(src)
	if !strings.HasSuffix(src, "\n") {
		src += "\n"
	}
	var lexerSetup func(*rubyparser.RubyLexer)
	var parserSetup func(*rubyparser.RubyParser)
	if len(caches) > 0 && caches[0] != nil {
		cache := caches[0]
		lexerSetup = func(lexer *rubyparser.RubyLexer) { ssa.LexerSetAntlrCache(lexer, cache) }
		parserSetup = func(parser *rubyparser.RubyParser) { cache.BindParser(parser) }
	}
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src, rubyparser.NewRubyLexer, rubyparser.NewRubyParser, nil, lexerSetup, parserSetup,
		func(p *rubyparser.RubyParser) rubyparser.IProgramContext { return p.Program() },
	)
}
