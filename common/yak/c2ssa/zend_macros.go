package c2ssa

import (
	"strings"

	"github.com/yaklang/antlr/v4"
	cparser "github.com/yaklang/yaklang/common/yak/antlr4c/parser"
)

// An extension may be scanned without Zend/zend_API.h. Its arginfo
// declarations supply their own semicolon and its function table entries
// supply their own comma. Recover only the separators on a failed parse.
// Leave macro arguments, nested calls and original token positions intact.
type zendMacroTokens struct {
	antlr.TokenSource
	pending         antlr.Token
	previous, depth int
	table, args     bool
	separator       int
}

func (s *zendMacroTokens) NextToken() antlr.Token {
	if t := s.pending; t != nil {
		s.pending = nil
		s.previous = t.GetTokenType()
		return t
	}
	t := s.TokenSource.NextToken()
	if t.GetChannel() != antlr.TokenDefaultChannel {
		return t
	}
	kind := t.GetTokenType()
	switch kind {
	case cparser.CLexerLeftBrace:
		s.table = s.previous == cparser.CLexerAssign
	case cparser.CLexerRightBrace:
		s.table = false
	case cparser.CLexerIdentifier:
		if s.depth == 0 {
			name := t.GetText()
			if strings.HasPrefix(name, "ZEND_BEGIN_ARG_") {
				s.args = true
			} else if s.args && name == "ZEND_END_ARG_INFO" {
				s.args = false
				s.separator = cparser.CLexerSemi
			} else if s.table && (s.previous == cparser.CLexerLeftBrace || s.previous == cparser.CLexerComma) {
				switch name {
				case "ZEND_FE", "ZEND_ME", "ZEND_FENTRY", "ZEND_RAW_FENTRY", "ZEND_NAMED_FE", "ZEND_NAMED_ME":
					s.separator = cparser.CLexerComma
				}
			}
		}
	case cparser.CLexerLeftParen:
		s.depth++
	case cparser.CLexerRightParen:
		s.depth--
		if s.depth == 0 && s.separator != 0 {
			text := ","
			if s.separator == cparser.CLexerSemi {
				text = ";"
			}
			pos := t.GetStop() + 1
			s.pending = s.GetTokenFactory().Create(t.GetSource(), s.separator, text, t.GetChannel(), pos, pos-1, t.GetLine(), t.GetColumn()+1)
			s.separator = 0
		}
	}
	s.previous = kind
	return t
}
