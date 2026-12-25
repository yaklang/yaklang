package ctokens

import (
	"strings"

	"github.com/yaklang/antlr/v4"
	cparser "github.com/yaklang/yaklang/common/yak/antlr4c/parser"
)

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
