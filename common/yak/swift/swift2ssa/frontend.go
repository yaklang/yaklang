package swift2ssa

import (
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/ssa"
	swiftparser "github.com/yaklang/yaklang/common/yak/swift/parser"
)

// swiftSplitShiftTokenSource turns `<<` and `>>` into two adjacent operator
// tokens. The grammar accepts the adjacent tokens as shift expressions and
// uses the same split to close nested generic argument lists.
type swiftSplitShiftTokenSource struct {
	antlr.TokenSource
	pending  antlr.Token
	lastKind int
}

func (s *swiftSplitShiftTokenSource) NextToken() antlr.Token {
	if s.pending != nil {
		t := s.pending
		s.pending = nil
		s.lastKind = t.GetTokenType()
		return t
	}
	t := s.TokenSource.NextToken()
	if t == nil {
		return nil
	}
	if t.GetChannel() == 0 && s.lastKind == swiftparser.SwiftLexerFUNC &&
		t.GetTokenType() == swiftparser.SwiftLexerOperator && len(t.GetText()) > 1 && strings.HasSuffix(t.GetText(), "<") {
		tf := s.GetTokenFactory()
		if tf != nil {
			start, stop := t.GetStart(), t.GetStop()
			prefix := t.GetText()[:len(t.GetText())-1]
			first := tf.Create(t.GetSource(), swiftparser.SwiftLexerOperator, prefix, t.GetChannel(), start, stop-1, t.GetLine(), t.GetColumn())
			second := tf.Create(t.GetSource(), swiftparser.SwiftLexerLT, "<", t.GetChannel(), stop, stop, t.GetLine(), t.GetColumn()+len(prefix))
			s.pending = second
			s.lastKind = first.GetTokenType()
			return first
		}
	}
	var firstKind, secondKind int
	var firstText, secondText string
	switch t.GetTokenType() {
	case swiftparser.SwiftLexerLSHIFT:
		firstKind, firstText = swiftparser.SwiftLexerLT, "<"
		secondKind, secondText = swiftparser.SwiftLexerLT, "<"
	case swiftparser.SwiftLexerRSHIFT:
		firstKind, firstText = swiftparser.SwiftLexerGT, ">"
		secondKind, secondText = swiftparser.SwiftLexerGT, ">"
	default:
		if t.GetChannel() == 0 {
			s.lastKind = t.GetTokenType()
		}
		return t
	}
	tf := s.GetTokenFactory()
	if tf == nil {
		return t
	}
	start := t.GetStart()
	first := tf.Create(t.GetSource(), firstKind, firstText, t.GetChannel(), start, start, t.GetLine(), t.GetColumn())
	second := tf.Create(t.GetSource(), secondKind, secondText, t.GetChannel(), start+1, t.GetStop(), t.GetLine(), t.GetColumn()+1)
	s.pending = second
	s.lastKind = first.GetTokenType()
	return first
}

// Frontend parses one Swift source file with the ANTLR4 grammar.
func Frontend(src string, caches ...*ssa.AntlrCache) (swiftparser.ISwiftFileContext, error) {
	src = protectSwiftStringLiterals(src)
	var cache *ssa.AntlrCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	var lexerSetup func(*swiftparser.SwiftLexer)
	var parserSetup func(*swiftparser.SwiftParser)
	if cache != nil {
		lexerSetup = func(lexer *swiftparser.SwiftLexer) { ssa.LexerSetAntlrCache(lexer, cache) }
		parserSetup = func(parser *swiftparser.SwiftParser) { cache.BindParser(parser) }
	}
	return antlr4util.ParseASTWithSLLFirstAndLexerSetup(
		src,
		swiftparser.NewSwiftLexer,
		swiftparser.NewSwiftParser,
		func(source antlr.TokenSource) antlr.TokenSource {
			return &swiftSplitShiftTokenSource{TokenSource: source}
		},
		lexerSetup,
		parserSetup,
		func(parser *swiftparser.SwiftParser) swiftparser.ISwiftFileContext {
			return parser.SwiftFile()
		},
	)
}
