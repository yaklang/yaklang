package cpp2ssa

import (
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	cppparser "github.com/yaklang/yaklang/common/yak/cpp/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Frontend parses one C++ translation unit and returns its parse tree.
//
// The grammar is the single C++ grammar; C++17/20/23 spellings that its lexer
// and parser accept are handled, and everything else degrades into a parse tree
// with error nodes instead of a hard failure.
func Frontend(src string, caches ...*ssa.AntlrCache) (cppparser.ITranslationUnitContext, error) {
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	var decorate func(antlr.TokenSource) antlr.TokenSource
	if strings.Contains(src, "__restrict") {
		decorate = func(s antlr.TokenSource) antlr.TokenSource { return restrictTokens{s} }
	}
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		cppparser.NewCPPLexer,
		cppparser.NewCPPParser,
		decorate,
		func(lexer *cppparser.CPPLexer) { ssa.LexerSetAntlrCache(lexer, cache) },
		func(parser *cppparser.CPPParser) { cache.BindParser(parser) },
		func(parser *cppparser.CPPParser) cppparser.ITranslationUnitContext {
			return parser.TranslationUnit()
		},
	)
}

// GNU and MS extensions qualify a pointer or reference without introducing
// a new declarator. Preserve the spelling and range on the hidden channel.
type restrictTokens struct{ antlr.TokenSource }

func (s restrictTokens) NextToken() antlr.Token {
	t := s.TokenSource.NextToken()
	if t.GetTokenType() == cppparser.CPPLexerIdentifier {
		switch t.GetText() {
		case "__restrict", "__restrict__":
			return s.GetTokenFactory().Create(t.GetSource(), t.GetTokenType(), t.GetText(), antlr.TokenHiddenChannel, t.GetStart(), t.GetStop(), t.GetLine(), t.GetColumn())
		}
	}
	return t
}
