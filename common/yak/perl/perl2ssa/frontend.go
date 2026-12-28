package perl2ssa

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	perlparser "github.com/yaklang/yaklang/common/yak/perl/perl2ssa/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func parsePerlANTLR(src string, caches []*ssa.AntlrCache) (*antlr4ast.AST, error) {
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	var lexerSetup func(*perlparser.PerlLexer)
	var parserSetup func(*perlparser.PerlParser)
	if cache != nil {
		lexerSetup = func(lexer *perlparser.PerlLexer) { ssa.LexerSetAntlrCache(lexer, cache) }
		parserSetup = func(parser *perlparser.PerlParser) { cache.BindParser(parser) }
	}
	ctx, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		perlparser.NewPerlLexer,
		perlparser.NewPerlParser,
		nil,
		lexerSetup,
		parserSetup,
		func(parser *perlparser.PerlParser) perlparser.ISource_fileContext { return parser.Source_file() },
	)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		return nil, fmt.Errorf("empty Perl parse tree")
	}
	return &antlr4ast.AST{Context: ctx, Source: []byte(src)}, nil
}

func parsePerlFallbackANTLR(src string) (*antlr4ast.AST, error) {
	ctx, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		perlparser.NewPerlLexer,
		perlparser.NewPerlParser,
		nil,
		nil,
		nil,
		func(parser *perlparser.PerlParser) perlparser.IFallback_fileContext { return parser.Fallback_file() },
	)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		return nil, fmt.Errorf("empty Perl fallback parse tree")
	}
	return &antlr4ast.AST{Context: ctx, Source: []byte(src)}, nil
}

// Frontend parses Perl source with the generated ANTLR4 Perl grammar after
// normalizing heredocs, POD blocks, and legacy syntax.
func Frontend(src string, caches ...*ssa.AntlrCache) (*antlr4ast.AST, error) {
	raw := string(preprocessPerl([]byte(src)))
	if ast, err := parsePerlANTLR(raw, caches); err == nil {
		return ast, nil
	}
	for add := 1; add <= 2; add++ {
		candidate := raw + strings.Repeat("}\n", add)
		if ast, err := parsePerlANTLR(candidate, caches); err == nil {
			return ast, nil
		}
	}
	ast, err := parsePerlFallbackANTLR(raw)
	if err != nil {
		return nil, err
	}
	return ast, nil
}
