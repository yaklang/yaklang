package cpp2ssa

import (
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/cfamily/preprocess"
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
	src, positions, err := preprocess.ExpandStandalone(src, map[string]string{"__cplusplus": "201402L"})
	if err != nil {
		return nil, err
	}
	var decorate func(antlr.TokenSource) antlr.TokenSource
	if strings.Contains(src, "__restrict") || strings.Contains(src, "__typeof") || strings.Contains(src, "__attribute") {
		decorate = func(s antlr.TokenSource) antlr.TokenSource { return extensionTokens{s} }
	}
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		cppparser.NewCPPLexer,
		cppparser.NewCPPParser,
		positions.Decorate(decorate),
		func(lexer *cppparser.CPPLexer) { ssa.LexerSetAntlrCache(lexer, cache) },
		func(parser *cppparser.CPPParser) { cache.BindParser(parser) },
		func(parser *cppparser.CPPParser) cppparser.ITranslationUnitContext {
			return parser.TranslationUnit()
		},
	)
}

// Keep the original spelling and offsets for compiler extensions. Only
// whole identifier tokens are eligible, never strings or comments.
type extensionTokens struct{ antlr.TokenSource }

func (s extensionTokens) NextToken() antlr.Token {
	t := s.TokenSource.NextToken()
	if t.GetTokenType() != cppparser.CPPLexerIdentifier {
		return t
	}
	kind, channel := t.GetTokenType(), t.GetChannel()
	switch t.GetText() {
	case "__typeof", "__typeof__":
		kind = cppparser.CPPLexerDecltype
	case "__attribute":
		kind = cppparser.CPPLexerAttributeGnu
	case "__restrict", "__restrict__":
		channel = antlr.TokenHiddenChannel
	default:
		return t
	}
	return s.GetTokenFactory().Create(t.GetSource(), kind, t.GetText(), channel, t.GetStart(), t.GetStop(), t.GetLine(), t.GetColumn())
}
