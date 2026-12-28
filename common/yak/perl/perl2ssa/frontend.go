package perl2ssa

import (
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	perlparser "github.com/yaklang/yaklang/common/yak/perl/perl2ssa/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Frontend parses Perl source with the generated ANTLR4 Perl grammar after
// normalizing heredocs, POD blocks, and legacy syntax.
func Frontend(src string, caches ...*ssa.AntlrCache) (perlparser.ISource_fileContext, error) {
	raw := preprocessPerl([]byte(src))
	var lexerSetup func(*perlparser.PerlLexer)
	var parserSetup func(*perlparser.PerlParser)
	if len(caches) > 0 && caches[0] != nil {
		cache := caches[0]
		lexerSetup = func(lexer *perlparser.PerlLexer) { ssa.LexerSetAntlrCache(lexer, cache) }
		parserSetup = func(parser *perlparser.PerlParser) { cache.BindParser(parser) }
	}
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		string(raw), perlparser.NewPerlLexer, perlparser.NewPerlParser, nil, lexerSetup, parserSetup,
		func(p *perlparser.PerlParser) perlparser.ISource_fileContext { return p.Source_file() },
	)
}
