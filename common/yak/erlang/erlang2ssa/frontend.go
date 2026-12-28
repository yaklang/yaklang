package erlang2ssa

import (
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	erlangparser "github.com/yaklang/yaklang/common/yak/erlang/erlang2ssa/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Frontend parses Erlang with the generated ANTLR4 Erlang grammar after
// macro, directive and sigil preprocessing.
func Frontend(src string, caches ...*ssa.AntlrCache) (erlangparser.IFormsContext, error) {
	raw := preprocessErlang(src)
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	var lexerSetup func(*erlangparser.ErlangLexer)
	var parserSetup func(*erlangparser.ErlangParser)
	if cache != nil {
		lexerSetup = func(lexer *erlangparser.ErlangLexer) { ssa.LexerSetAntlrCache(lexer, cache) }
		parserSetup = func(parser *erlangparser.ErlangParser) { cache.BindParser(parser) }
	}
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		raw,
		erlangparser.NewErlangLexer,
		erlangparser.NewErlangParser,
		nil,
		lexerSetup,
		parserSetup,
		func(parser *erlangparser.ErlangParser) erlangparser.IFormsContext {
			return parser.Forms()
		},
	)
}
