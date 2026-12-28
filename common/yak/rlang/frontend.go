package rlang

import (
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/rlang/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Frontend parses R source with the generated ANTLR4 R grammar.
func Frontend(src string, caches ...*ssa.AntlrCache) (rparser.IProgramContext, error) {
	src = preprocessRTemplate(src)
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	var lexerSetup func(*rparser.RLexer)
	var parserSetup func(*rparser.RParser)
	if cache != nil {
		lexerSetup = func(lexer *rparser.RLexer) { ssa.LexerSetAntlrCache(lexer, cache) }
		parserSetup = func(parser *rparser.RParser) { cache.BindParser(parser) }
	}
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		rparser.NewRLexer,
		rparser.NewRParser,
		nil,
		lexerSetup,
		parserSetup,
		func(parser *rparser.RParser) rparser.IProgramContext { return parser.Program() },
	)
}
