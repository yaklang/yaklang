// Package ctokens provides C lexer adapters for missing header macros.
package ctokens

import (
	"strings"

	"github.com/yaklang/antlr/v4"
	cparser "github.com/yaklang/yaklang/common/yak/antlr4c/parser"
)

// Recovery returns a fresh token adapter for each parse attempt, or nil
// when the failed translation unit has no supported macro spellings.
func Recovery(src string) func(antlr.TokenSource) antlr.TokenSource {
	standard, zend := hasStandardMacros(src), hasZendMacros(src)
	if !standard && !zend {
		return nil
	}
	return func(s antlr.TokenSource) antlr.TokenSource {
		if standard {
			s = standardMacroTokens{s}
		}
		if zend {
			s = &zendMacroTokens{TokenSource: s}
		}
		return s
	}
}

// Use the same spellings to select a retry and to reclassify identifiers.
var standardMacros = [...]struct {
	name string
	kind int
}{
	{"alignas", cparser.CLexerAlignas},
	{"alignof", cparser.CLexerAlignof},
	{"complex", cparser.CLexerComplex},
}

func hasStandardMacros(src string) bool {
	for _, macro := range standardMacros {
		if strings.Contains(src, macro.name) {
			return true
		}
	}
	return false
}

// Missing <stdalign.h> and <complex.h> only affect identifier tokens.
// Preserve the original spelling and source coordinates.
type standardMacroTokens struct{ antlr.TokenSource }

func (s standardMacroTokens) NextToken() antlr.Token {
	t := s.TokenSource.NextToken()
	if t.GetTokenType() == cparser.CLexerIdentifier {
		for _, macro := range standardMacros {
			if t.GetStop()-t.GetStart()+1 == len(macro.name) && t.GetText() == macro.name {
				return s.GetTokenFactory().Create(t.GetSource(), macro.kind, macro.name, t.GetChannel(), t.GetStart(), t.GetStop(), t.GetLine(), t.GetColumn())
			}
		}
	}
	return t
}
