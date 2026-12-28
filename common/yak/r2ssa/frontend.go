package r2ssa

import (
	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/r2ssa/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Frontend parses R source with the generated ANTLR4 R grammar.
func Frontend(src string, caches ...*ssa.AntlrCache) (*antlr4ast.AST, error) {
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
	ctx, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		rparser.NewRLexer,
		rparser.NewRParser,
		nil,
		lexerSetup,
		parserSetup,
		func(parser *rparser.RParser) rparser.IProgramContext { return parser.Program() },
	)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		return nil, nil
	}
	return &antlr4ast.AST{Context: ctx, Source: []byte(src)}, nil
}
