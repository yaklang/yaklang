package swiftparser

import (
	"strings"

	"github.com/yaklang/antlr/v4"
)

var swiftDeclarationModifierWords = map[string]bool{
	"public": true, "private": true, "fileprivate": true, "internal": true,
	"open": true, "package": true, "final": true, "static": true,
	"override": true, "required": true, "convenience": true,
	"mutating": true, "nonmutating": true, "lazy": true, "weak": true,
	"unowned": true, "optional": true, "dynamic": true, "indirect": true,
	"prefix": true, "postfix": true, "infix": true, "nonisolated": true,
	"isolated": true, "distributed": true, "consuming": true,
	"borrowing": true, "sending": true,
}

var swiftParenModifierWords = map[string]bool{
	"public": true, "private": true, "fileprivate": true, "internal": true,
	"open": true, "package": true, "nonisolated": true, "isolated": true,
}

var swiftAccessorModifierWords = map[string]bool{
	"mutating": true, "nonmutating": true, "nonisolated": true,
	"isolated": true, "consuming": true, "borrowing": true, "sending": true,
}

var swiftAccessorKindWords = map[string]bool{
	"get": true, "set": true, "willSet": true, "didSet": true,
	"_read": true, "_modify": true, "unsafeAddress": true,
	"unsafeMutableAddress": true,
}

var swiftCaptureModifierWords = map[string]bool{
	"weak": true, "unowned": true,
}

var swiftFixityWords = map[string]bool{
	"prefix": true, "postfix": true, "infix": true,
}

var swiftTypeModifierWords = map[string]bool{
	"consuming": true, "borrowing": true, "sending": true,
	"isolated": true, "nonisolated": true,
}

func (p *SwiftParser) lookahead(offset int) antlr.Token {
	if p == nil || p.GetTokenStream() == nil || offset < 1 {
		return nil
	}
	return p.GetTokenStream().LT(offset)
}

func (p *SwiftParser) contextualWordAt(offset int) string {
	tok := p.lookahead(offset)
	if tok == nil || tok.GetTokenType() != SwiftParserIDENTIFIER {
		return ""
	}
	return tok.GetText()
}

func (p *SwiftParser) skipParensAt(offset int) int {
	if tok := p.lookahead(offset); tok == nil || tok.GetTokenType() != SwiftParserLPAREN {
		return offset
	}
	depth := 0
	for i := offset; i < offset+64; i++ {
		tok := p.lookahead(i)
		if tok == nil {
			return i
		}
		switch tok.GetTokenType() {
		case SwiftParserEOF:
			return i
		case SwiftParserLPAREN:
			depth++
		case SwiftParserRPAREN:
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return offset
}

// isDeclarationModifierAhead accepts a contextual modifier only when it
// precedes a declaration keyword. This keeps expressions such as
// `lazy.compactMap` and `final(...)` in expression position.
func (p *SwiftParser) isDeclarationModifierAhead() bool {
	word := p.contextualWordAt(1)
	if !swiftDeclarationModifierWords[word] {
		return false
	}
	i := 2
	if swiftParenModifierWords[word] {
		i = p.skipParensAt(i)
	}
	for {
		next := p.contextualWordAt(i)
		if next == "" || !swiftDeclarationModifierWords[next] {
			break
		}
		i++
		if swiftParenModifierWords[next] {
			i = p.skipParensAt(i)
		}
		if i > 64 {
			return false
		}
	}
	tok := p.lookahead(i)
	if tok == nil {
		return false
	}
	if tok.GetTokenType() == SwiftParserIDENTIFIER && tok.GetText() == "macro" {
		return true
	}
	switch tok.GetTokenType() {
	case SwiftParserCLASS, SwiftParserSTRUCT, SwiftParserENUM,
		SwiftParserPROTOCOL, SwiftParserEXTENSION, SwiftParserACTOR,
		SwiftParserFUNC, SwiftParserINIT, SwiftParserDEINIT,
		SwiftParserSUBSCRIPT, SwiftParserVAR, SwiftParserLET,
		SwiftParserTYPEALIAS, SwiftParserASSOCIATEDTYPE, SwiftParserCASE,
		SwiftParserPRECEDENCEGROUP, SwiftParserIMPORT:
		return true
	}
	return false
}

func (p *SwiftParser) isAccessorModifierWord() bool {
	return swiftAccessorModifierWords[strings.Trim(p.contextualWordAt(1), "`")]
}

func (p *SwiftParser) isAccessorKindWord() bool {
	return swiftAccessorKindWords[p.contextualWordAt(1)]
}

func (p *SwiftParser) isCaptureModifierWord() bool {
	return swiftCaptureModifierWords[p.contextualWordAt(1)]
}

func (p *SwiftParser) isFixityWord() bool {
	return swiftFixityWords[p.contextualWordAt(1)]
}

func (p *SwiftParser) isTypeModifierWord() bool {
	return swiftTypeModifierWords[p.contextualWordAt(1)]
}

func (p *SwiftParser) isAsyncWordAhead() bool {
	return p.contextualWordAt(1) == "async"
}

func (p *SwiftParser) isAwaitWordAhead() bool {
	return p.contextualWordAt(1) == "await"
}

func (p *SwiftParser) isThrowsWordAhead() bool {
	return p.contextualWordAt(1) == "throws"
}

func (p *SwiftParser) isRethrowsWordAhead() bool {
	return p.contextualWordAt(1) == "rethrows"
}

func (p *SwiftParser) isMacroWordAhead() bool {
	return p.contextualWordAt(1) == "macro"
}

func (p *SwiftParser) isAsyncLetAhead() bool {
	if p.contextualWordAt(1) != "async" {
		return false
	}
	next := p.lookahead(2)
	return next != nil && (next.GetTokenType() == SwiftParserLET || next.GetTokenType() == SwiftParserVAR)
}

func (p *SwiftParser) isTypePrefixWord() bool {
	word := p.contextualWordAt(1)
	return word == "any" || word == "some"
}

func (p *SwiftParser) isOwnershipOperatorAhead() bool {
	word := p.contextualWordAt(1)
	if word != "consume" && word != "copy" && word != "unsafe" {
		return false
	}
	next := p.lookahead(2)
	if next == nil {
		return false
	}
	switch next.GetTokenType() {
	case SwiftParserEOF, SwiftParserASSIGN, SwiftParserCOMMA, SwiftParserSEMI,
		SwiftParserRPAREN, SwiftParserRBRACKET, SwiftParserRBRACE,
		SwiftParserCOLON, SwiftParserDOT, SwiftParserQUESTION:
		return false
	}
	return true
}
