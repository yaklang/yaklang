package php2ssa

import (
	"strings"

	"github.com/yaklang/antlr/v4"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
)

type htmlCoalescingTokenSource struct {
	antlr.TokenSource
	pending        antlr.Token
	eof            antlr.Token
	statementStart bool
	nesting        int
	halt           int
}

func newHTMLCoalescingTokenSource(source antlr.TokenSource) antlr.TokenSource {
	return &htmlCoalescingTokenSource{TokenSource: source, statementStart: true}
}

func (s *htmlCoalescingTokenSource) NextToken() antlr.Token {
	first := s.nextRawToken()
	if first == nil || first.GetTokenType() == antlr.TokenEOF {
		return first
	}
	if !isHTMLChunkToken(first) {
		return first
	}

	var text strings.Builder
	text.WriteString(first.GetText())

	for {
		next := s.nextRawToken()
		if next == nil {
			break
		}
		if !isHTMLChunkToken(next) {
			s.pending = next
			break
		}
		text.WriteString(next.GetText())
	}

	first.SetText(text.String())
	return first
}

func (s *htmlCoalescingTokenSource) nextRawToken() antlr.Token {
	if s.pending != nil {
		token := s.pending
		s.pending = nil
		return token
	}
	if s.eof != nil {
		return s.eof
	}
	token := s.TokenSource.NextToken()
	if token != nil {
		s.trackCompilerHalt(token)
	}
	return token
}

func isHTMLChunkToken(token antlr.Token) bool {
	if token == nil {
		return false
	}

	switch token.GetTokenType() {
	case antlr.TokenEOF,
		phpparser.PHPLexerXmlStart,
		phpparser.PHPLexerXmlText,
		phpparser.PHPLexerXmlClose,
		phpparser.PHPLexerPHPStart,
		phpparser.PHPLexerPHPStartInside,
		phpparser.PHPLexerPHPStartInsideQuoteString,
		phpparser.PHPLexerPHPStartDoubleQuoteString,
		phpparser.PHPLexerPHPStartInsideScript,
		phpparser.PHPLexerError,
		phpparser.PHPLexerErrorInside,
		phpparser.PHPLexerErrorHtmlQuote,
		phpparser.PHPLexerErrorHtmlDoubleQuote:
		return false
	}

	return token.GetTokenType() >= phpparser.PHPLexerSeaWhitespace &&
		token.GetTokenType() <= phpparser.PHPLexerStyleBody
}

// The bytes following a complete, top-level __halt_compiler(); statement
// are opaque data. Do not ask the lexer to interpret them as PHP or HTML.
// Use the tokens, since comments and strings may contain the same text.
func (s *htmlCoalescingTokenSource) trackCompilerHalt(t antlr.Token) {
	k := t.GetTokenType()
	if k == phpparser.PHPLexerPHPStart {
		s.statementStart = true
		return
	}
	if t.GetChannel() != antlr.TokenDefaultChannel {
		return
	}
	if s.halt != 0 {
		expected := [...]int{0, phpparser.PHPLexerOpenRoundBracket, phpparser.PHPLexerCloseRoundBracket, phpparser.PHPLexerSemiColon}
		if k != expected[s.halt] {
			s.halt = 0
		} else if s.halt == 3 {
			end := t.GetStop() + 1
			s.eof = antlr.NewCommonToken(t.GetSource(), antlr.TokenEOF, antlr.TokenDefaultChannel, end, end-1)
			s.halt = 0
		} else {
			s.halt++
		}
	} else if s.statementStart && s.nesting == 0 && k == phpparser.PHPLexerLabel && strings.EqualFold(t.GetText(), "__halt_compiler") {
		s.halt = 1
	}
	switch k {
	case phpparser.PHPLexerOpenCurlyBracket, phpparser.PHPLexerCurlyOpen, phpparser.PHPLexerOpenRoundBracket, phpparser.PHPLexerOpenSquareBracket:
		s.nesting++
	case phpparser.PHPLexerCloseCurlyBracket, phpparser.PHPLexerCloseRoundBracket, phpparser.PHPLexerCloseSquareBracket:
		if s.nesting > 0 {
			s.nesting--
		}
	}
	s.statementStart = k == phpparser.PHPLexerSemiColon || k == phpparser.PHPLexerCloseCurlyBracket
}
