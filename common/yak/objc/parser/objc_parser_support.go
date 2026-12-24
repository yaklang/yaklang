package objcparser

import (
	"strings"

	"github.com/yaklang/antlr/v4"
)

// isAtKeyword reports whether the parser is positioned at `@<kw>`.
func (p *ObjCParser) isAtKeyword(kw string) bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserAt || input.LA(2) != ObjCParserIdentifier {
		return false
	}
	return input.LT(2).GetText() == kw
}

// canTakeMethodParameterName keeps the identifier that starts the next keyword
// selector part (`part:(type)arg other:(type)arg`) from being consumed as the
// preceding parameter's name.
func (p *ObjCParser) canTakeMethodParameterName() bool {
	input := p.GetTokenStream()
	return input.LA(1) == ObjCParserIdentifier && input.LA(2) != ObjCParserColon
}

// canTakeTrailingStringMacro accepts an unresolved macro identifier directly
// after a string literal while leaving the next keyword selector part intact.
func (p *ObjCParser) canTakeTrailingStringMacro() bool {
	input := p.GetTokenStream()
	return input.LA(1) == ObjCParserIdentifier && input.LA(2) != ObjCParserColon
}

// isIdentifierText reports whether the current token is an identifier with the
// given spelling. Objective-C uses contextual keywords such as `in` without
// reserving them in C-family identifier positions.
func (p *ObjCParser) isIdentifierText(text string) bool {
	input := p.GetTokenStream()
	return input.LA(1) == ObjCParserIdentifier && input.LT(1).GetText() == text
}

// isObjcForInAhead recognizes `for (Type *name in collection)` and
// `for (name in collection)` before the general C for-condition alternative is
// predicted. A top-level semicolon before `in` keeps the ordinary for loop.
func (p *ObjCParser) isObjcForInAhead() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserFor || input.LA(2) != ObjCParserLeftParen {
		return false
	}
	depth := 0
	for i := 2; i <= 512; i++ {
		switch input.LA(i) {
		case ObjCParserLeftParen:
			depth++
		case ObjCParserRightParen:
			depth--
			if depth == 0 {
				return false
			}
		case ObjCParserSemi:
			if depth == 1 {
				return false
			}
		case ObjCParserIdentifier:
			if depth == 1 && input.LT(i).GetText() == "in" {
				return true
			}
		case antlr.TokenEOF:
			return false
		}
	}
	return false
}

// isBareMacroStatement keeps a function-like call such as PASS(...) from
// being split into a bare identifier statement followed by a parenthesized
// expression statement.
func (p *ObjCParser) isBareMacroStatement() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserIdentifier {
		return false
	}
	for i := 2; i <= 6; i++ {
		switch input.LA(i) {
		case ObjCParserEOS:
			if strings.Contains(input.LT(i).GetText(), "\n") {
				return true
			}
		case ObjCParserLeftParen:
			return false
		default:
			return true
		}
	}
	return true
}

// A function-like macro can expand to a complete statement. Accept a missing
// semicolon at a statement boundary while leaving ordinary calls to the
// expression-statement alternative. Kept in sync with the C frontend.
func (p *ObjCParser) macroStatementBeforeBoundary() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserIdentifier || input.LA(2) != ObjCParserLeftParen {
		return false
	}
	// Clang _Pragma("...") is a statement without a trailing semicolon
	// and may appear several times on one line.
	if input.LT(1).GetText() == "_Pragma" {
		return true
	}
	depth := 1
	for i := 3; i <= 128; i++ {
		switch input.LA(i) {
		case ObjCParserLeftParen:
			depth++
		case ObjCParserRightParen:
			depth--
			if depth == 0 {
				next := input.LT(i + 1)
				switch next.GetTokenType() {
				case ObjCParserRightBrace, ObjCParserElse, ObjCParserCase, ObjCParserDefault:
					return true
				case ObjCParserIdentifier:
					// Consecutive statement macros can each supply their own semicolon.
					return next.GetLine() > input.LT(i).GetLine()
				}
				return false
			}
		case antlr.TokenEOF:
			return false
		}
	}
	return false
}
