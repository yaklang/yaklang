package erlang2ssa

import (
	"fmt"

	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	erlangparser "github.com/yaklang/yaklang/common/yak/erlang/erlang2ssa/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Frontend parses Erlang with the generated ANTLR4 Erlang grammar after
// macro, directive and sigil preprocessing.
func Frontend(src string, caches ...*ssa.AntlrCache) (*antlr4ast.AST, error) {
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
	ctx, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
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
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		return nil, fmt.Errorf("empty Erlang parse tree")
	}
	return &antlr4ast.AST{Context: ctx, Source: []byte(raw)}, nil
}
