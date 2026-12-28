package ruby2ssa

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	rubyparser "github.com/yaklang/yaklang/common/yak/ruby/ruby2ssa/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func parseRubyANTLR(src string, caches []*ssa.AntlrCache) (*antlr4ast.AST, error) {
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	var lexerSetup func(*rubyparser.RubyLexer)
	var parserSetup func(*rubyparser.RubyParser)
	if cache != nil {
		lexerSetup = func(lexer *rubyparser.RubyLexer) { ssa.LexerSetAntlrCache(lexer, cache) }
		parserSetup = func(parser *rubyparser.RubyParser) { cache.BindParser(parser) }
	}
	ctx, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		rubyparser.NewRubyLexer,
		rubyparser.NewRubyParser,
		nil,
		lexerSetup,
		parserSetup,
		func(parser *rubyparser.RubyParser) rubyparser.IProgramContext { return parser.Program() },
	)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		return nil, fmt.Errorf("empty Ruby parse tree")
	}
	return &antlr4ast.AST{Context: ctx, Source: []byte(src)}, nil
}

func parseRubyFallbackANTLR(src string) (*antlr4ast.AST, error) {
	ctx, err := antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		rubyparser.NewRubyLexer,
		rubyparser.NewRubyParser,
		nil,
		nil,
		nil,
		func(parser *rubyparser.RubyParser) rubyparser.IFallback_fileContext { return parser.Fallback_file() },
	)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		return nil, fmt.Errorf("empty Ruby fallback parse tree")
	}
	return &antlr4ast.AST{Context: ctx, Source: []byte(src)}, nil
}

// Frontend parses Ruby with the generated ANTLR4 Ruby grammar after
// normalizing block parameter continuations and legacy syntax.
func Frontend(src string, caches ...*ssa.AntlrCache) (*antlr4ast.AST, error) {
	raw := preprocessRuby(src)
	if ast, err := parseRubyANTLR(raw, caches); err == nil {
		return ast, nil
	}
	for add := 1; add <= 2; add++ {
		candidate := raw + strings.Repeat("end\n", add)
		if ast, err := parseRubyANTLR(candidate, caches); err == nil {
			return ast, nil
		}
	}
	// A legacy file that still fails the structured grammar still gets a
	// complete ANTLR token parse tree instead of dropping the file.
	ast, err := parseRubyFallbackANTLR(raw)
	if err != nil {
		return nil, err
	}
	return ast, nil
}
