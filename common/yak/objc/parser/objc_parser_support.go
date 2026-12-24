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
// isDeclarationLookahead prefers a declaration for block-level statements that
// start with a type-like identifier followed by a declarator. This resolves the
// C typedef ambiguity against expression statements (for example `Foo *x = y;`
// vs `foo * (x = y);`) without breaking ordinary calls or assignments.
func (p *ObjCParser) isDeclarationLookahead() bool {
	input := p.GetTokenStream()
	if input == nil {
		return false
	}
	switch input.LA(1) {
	case ObjCParserTypedef, ObjCParserExtern, ObjCParserStatic, ObjCParserThreadLocal,
		ObjCParserRegister, ObjCParserAuto, ObjCParserConst, ObjCParserVolatile,
		ObjCParserRestrict, ObjCParserAtomic, ObjCParserInline, ObjCParserInline__,
		ObjCParserVoid, ObjCParserChar, ObjCParserShort, ObjCParserInt, ObjCParserLong,
		ObjCParserFloat, ObjCParserDouble, ObjCParserSigned, ObjCParserUnsigned,
		ObjCParserBool, ObjCParserStruct, ObjCParserUnion, ObjCParserEnum,
		ObjCParserTypeof, ObjCParserTypename, ObjCParserDecltype, ObjCParserBitInt:
		return true
	}
	if input.LA(1) != ObjCParserIdentifier {
		return false
	}
	if text := input.LT(1).GetText(); text == "delete" || text == "new" {
		// C++ delete/new start statements, not `delete name;` declarations.
		return false
	}
	i := 2
	// Skip qualified or template-instantiated type names: A<T>::B.
	for {
		if input.LA(i) == ObjCParserDColon {
			i++
			if input.LA(i) != ObjCParserIdentifier {
				return false
			}
			i++
			continue
		}
		if input.LA(i) == ObjCParserLess {
			depth := 0
			matched := false
			for j := i; j <= i+160; j++ {
				tok := input.LT(j)
				if tok == nil || tok.GetTokenType() == antlr.TokenEOF {
					return false
				}
				switch tok.GetText() {
				case "<":
					depth++
				case ">":
					depth--
				case ">>":
					depth -= 2
				case ";", "{", "}":
					if depth == 0 {
						return false
					}
				}
				if depth <= 0 {
					if depth < 0 {
						return false
					}
					i = j + 1
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
			continue
		}
		break
	}
	for {
		tok := input.LT(i)
		if tok == nil || tok.GetTokenType() == antlr.TokenEOF {
			return false
		}
		if tok.GetTokenType() == ObjCParserEOS {
			if strings.Contains(tok.GetText(), "\n") {
				return false
			}
			i++
			continue
		}
		break
	}
	tok := input.LT(i)
	if tok == nil || tok.GetTokenType() == antlr.TokenEOF {
		return false
	}
	switch tok.GetTokenType() {
	case ObjCParserIdentifier, ObjCParserStar, ObjCParserCaret, ObjCParserAnd, ObjCParserAndAnd:
		return true
	case ObjCParserLeftParen:
		next := input.LT(i + 1)
		if next == nil {
			return false
		}
		if next.GetTokenType() == ObjCParserEOS && !strings.Contains(next.GetText(), "\n") {
			next = input.LT(i + 2)
		}
		if next == nil {
			return false
		}
		return next.GetTokenType() == ObjCParserStar || next.GetTokenType() == ObjCParserCaret
	}
	return false
}

func (p *ObjCParser) isBareMacroStatement() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserIdentifier {
		return false
	}
	for i := 2; i <= 6; i++ {
		tok := input.LT(i)
		if tok == nil {
			return false
		}
		switch tok.GetTokenType() {
		case ObjCParserEOS:
			if strings.Contains(tok.GetText(), "\n") {
				return true
			}
		case ObjCParserSemi, ObjCParserRightBrace, ObjCParserElse, ObjCParserWhile:
			return true
		default:
			return false
		}
	}
	return false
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

// isOneOfIdentifierText reports whether the current token is an identifier
// whose spelling matches one of the supplied contextual keywords.
func (p *ObjCParser) isOneOfIdentifierText(texts ...string) bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserIdentifier {
		return false
	}
	cur := input.LT(1).GetText()
	for _, t := range texts {
		if cur == t {
			return true
		}
	}
	return false
}

// isCppTemplateArgsAhead checks whether the current '<' starts a C++ template
// argument list in expression position. Only a balanced list followed by call,
// scope or braced-initialization syntax is accepted so ordinary comparisons
// remain expression operators.
func (p *ObjCParser) isCppTemplateArgsAhead() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserLess {
		return false
	}
	// `x < (` is a comparison, not a template argument list. Template
	// argument lists in expression position start with a type/value token.
	if next := input.LT(2); next != nil && next.GetText() == "(" {
		return false
	}
	parenDepth, bracketDepth, braceDepth := 0, 0, 0
	for i := 1; i <= 512; i++ {
		tok := input.LT(i)
		if tok == nil || tok.GetTokenType() == antlr.TokenEOF {
			return false
		}
		switch tok.GetText() {
		case "(":
			parenDepth++
		case ")":
			if parenDepth == 0 {
				return false
			}
			parenDepth--
		case "[":
			bracketDepth++
		case "]":
			if bracketDepth == 0 {
				return false
			}
			bracketDepth--
		case "{":
			braceDepth++
		case "}":
			if braceDepth == 0 {
				return false
			}
			braceDepth--
		case ";":
			if parenDepth == 0 && bracketDepth == 0 && braceDepth == 0 {
				return false
			}
		case ">":
			if parenDepth != 0 || bracketDepth != 0 || braceDepth != 0 {
				continue
			}
			next := input.LT(i + 1)
			if next == nil {
				return false
			}
			switch next.GetText() {
			case "(", "{", "::", ".", "->", "]":
				return true
			}
		}
	}
	return false
}

// isCppLambdaAhead checks whether '[' opens a C++ lambda expression rather than
// an Objective-C message send.
func (p *ObjCParser) isCppLambdaAhead() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserLeftBracket {
		return false
	}
	depth := 0
	for i := 1; i <= 256; i++ {
		tok := input.LT(i)
		if tok == nil || tok.GetTokenType() == antlr.TokenEOF {
			return false
		}
		switch tok.GetText() {
		case "[":
			depth++
		case "]":
			depth--
			if depth == 0 {
				j := i + 1
				for input.LT(j) != nil && input.LT(j).GetTokenType() == ObjCParserEOS {
					j++
				}
				next := input.LT(j)
				if next == nil {
					return false
				}
				switch next.GetText() {
				case "(", "{", "->", "mutable", "constexpr", "noexcept":
					return true
				}
				return false
			}
		}
	}
	return false
}

// isCppRangeForAhead detects C++ `for (auto x : items)` without confusing
// Objective-C `for (x in items)` or ordinary semicolon for loops.
func (p *ObjCParser) isCppRangeForAhead() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserFor || input.LA(2) != ObjCParserLeftParen {
		return false
	}
	depth := 0
	for i := 2; i <= 512; i++ {
		tok := input.LT(i)
		if tok == nil || tok.GetTokenType() == antlr.TokenEOF {
			return false
		}
		switch tok.GetText() {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return false
			}
		case ";":
			if depth == 1 {
				return false
			}
		case ":":
			if depth == 1 {
				return true
			}
		case "::":
		}
	}
	return false
}

// isCppTemplateFunctionAhead recognizes `Name<args>(...)` / `Name<args>::...`
// expressions at a primary-expression boundary. It is the identifier-prefixed
// counterpart of isCppTemplateArgsAhead.
func (p *ObjCParser) isCppTemplateFunctionAhead() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserIdentifier || input.LA(2) != ObjCParserLess {
		return false
	}
	depth := 0
	for i := 2; i <= 256; i++ {
		tok := input.LT(i)
		if tok == nil || tok.GetTokenType() == antlr.TokenEOF {
			return false
		}
		switch tok.GetText() {
		case "<":
			depth++
		case ">":
			depth--
			if depth == 0 {
				next := input.LT(i + 1)
				if next == nil {
					return false
				}
				switch next.GetText() {
				case "(", "{", "::", ".", "->", "]":
					return true
				}
				return false
			}
		case ";", "{", "}":
			if depth == 1 {
				return false
			}
		}
	}
	return false
}

// isLoneDeclarationLineAhead prevents bare `declarationSpecifier` top-level
// fallback from splitting a real declaration into a prefix line and the rest.
// It accepts a specifier-only line when no declaration punctuation appears on
// that source line.
func (p *ObjCParser) isLoneDeclarationLineAhead() bool {
	input := p.GetTokenStream()
	first := input.LT(1)
	if first == nil || first.GetTokenType() == antlr.TokenEOF {
		return false
	}
	line := first.GetLine()
	for i := 1; i <= 64; i++ {
		tok := input.LT(i)
		if tok == nil || tok.GetTokenType() == antlr.TokenEOF || tok.GetLine() != line {
			return true
		}
		switch tok.GetText() {
		case ";", "{", "}", "(", ")", "=", ",", ":":
			return false
		}
	}
	return true
}

// isCppConstructorAhead distinguishes an Objective-C++ constructor (including
// out-of-line `Foo::Foo(...)`) from a declaration beginning with contextual
// specifiers such as `constexpr`.
func (p *ObjCParser) isCppConstructorAhead() bool {
	input := p.GetTokenStream()
	i := 1
	for ; i <= 8; i++ {
		t := input.LT(i)
		if t == nil {
			return false
		}
		switch t.GetText() {
		case "explicit", "virtual", "constexpr", "inline", "mutable":
			continue
		}
		break
	}
	t := input.LT(i)
	if t == nil || t.GetTokenType() != ObjCParserIdentifier || t.GetText() == "decltype" || t.GetText() == "static_assert" {
		return false
	}
	i++
	for step := 0; step < 8; step++ {
		switch input.LA(i) {
		case ObjCParserLeftParen:
			// Constructor followed by parameter list; require a constructor
			// body/initializer/default/declaration boundary after the matching ')'.
			depth := 0
			for j := i; j <= i+4096; j++ {
				tok := input.LT(j)
				if tok == nil || tok.GetTokenType() == antlr.TokenEOF {
					return false
				}
				switch tok.GetText() {
				case "(":
					depth++
				case ")":
					depth--
					if depth == 0 {
						next := input.LT(j + 1)
						if next == nil {
							return false
						}
						switch next.GetText() {
						case "{", "=", ";", ":":
							return true
						case "noexcept", "try":
							return true
						}
						return false
					}
				}
			}
			return false
		case ObjCParserDColon:
			i++
			if input.LA(i) != ObjCParserIdentifier {
				return false
			}
			i++
		case ObjCParserLess:
			depth := 0
			start := i
			for j := start; j < start+64; j++ {
				tok := input.LT(j)
				if tok == nil || tok.GetTokenType() == antlr.TokenEOF {
					return false
				}
				switch tok.GetText() {
				case "<":
					depth++
				case ">":
					depth--
				case ">>":
					depth -= 2
				}
				if depth == 0 {
					i = j + 1
					break
				}
			}
			if depth != 0 {
				return false
			}
		default:
			return false
		}
	}
	return false
}

// isCppDestructorAhead recognizes direct and out-of-line destructors.
func (p *ObjCParser) isCppDestructorAhead() bool {
	input := p.GetTokenStream()
	for i := 1; i <= 12; i++ {
		t := input.LT(i)
		if t == nil || t.GetTokenType() == antlr.TokenEOF {
			return false
		}
		switch t.GetText() {
		case "explicit", "virtual", "constexpr", "inline", "mutable":
			continue
		case "~":
			return true
		case "::":
			continue
		}
		if t.GetTokenType() != ObjCParserIdentifier {
			return false
		}
	}
	return false
}

// isCppQualifiedDeclarationAhead routes block-local qualified declarations such
// as `std::vector<T> items` to declaration parsing. Qualified expression
// statements (`std::move(x);`) still fall through to statement parsing.
func (p *ObjCParser) isCppQualifiedDeclarationAhead() bool {
	input := p.GetTokenStream()
	i := 1
	if input.LA(i) == ObjCParserDColon {
		i++
	}
	if input.LA(i) != ObjCParserIdentifier {
		return false
	}
	sawScope := false
	for step := 0; step < 16; step++ {
		if input.LA(i) != ObjCParserIdentifier {
			return false
		}
		i++
		for input.LA(i) == ObjCParserLess {
			depth := 0
			start := i
			for j := i; j < start+64; j++ {
				t := input.LT(j)
				if t == nil || t.GetTokenType() == antlr.TokenEOF {
					return false
				}
				switch t.GetText() {
				case "<":
					depth++
				case ">":
					depth--
				case ">>":
					depth -= 2
				}
				if depth <= 0 {
					i = j + 1
					break
				}
			}
			if depth != 0 {
				return false
			}
		}
		if input.LA(i) == ObjCParserDColon {
			sawScope = true
			i++
			continue
		}
		break
	}
	if !sawScope {
		return false
	}
	for {
		switch input.LA(i) {
		case ObjCParserConst, ObjCParserVolatile:
			i++
			continue
		}
		break
	}
	switch input.LA(i) {
	case ObjCParserIdentifier, ObjCParserStar, ObjCParserAnd, ObjCParserAndAnd:
		return true
	}
	return false
}

// isCppConversionOperatorAhead recognizes `operator Type()` and
// `explicit operator Type()` class members.
func (p *ObjCParser) isCppConversionOperatorAhead() bool {
	input := p.GetTokenStream()
	i := 1
	if t := input.LT(i); t != nil && t.GetText() == "explicit" {
		i++
	}
	t := input.LT(i)
	return t != nil && t.GetTokenType() == ObjCParserIdentifier && t.GetText() == "operator" && input.LA(i+1) != ObjCParserLeftParen
}

// isCppConditionDeclarationAhead recognizes C++ if/while declarations such as
// `if (auto x = expr)` or `if (const auto& x = expr)`.
func (p *ObjCParser) isCppConditionDeclarationAhead() bool {
	input := p.GetTokenStream()
	first := input.LT(1)
	if first == nil || (first.GetText() != "if" && first.GetText() != "while") || input.LA(2) != ObjCParserLeftParen {
		return false
	}
	i := 3
	for {
		switch input.LA(i) {
		case ObjCParserConst, ObjCParserVolatile:
			i++
			continue
		}
		break
	}
	if input.LA(i) == ObjCParserAuto {
		return true
	}
	if input.LA(i) == ObjCParserDColon {
		i++
	}
	// Improve coverage for `if (Type *x = ...)` without treating ordinary
	// comparison/assignment expressions as declarations.
	if input.LA(i) == ObjCParserIdentifier {
		j := i + 1
		for input.LA(j) == ObjCParserDColon && input.LA(j+1) == ObjCParserIdentifier {
			j += 2
		}
		for input.LA(j) == ObjCParserStar || input.LA(j) == ObjCParserAnd || input.LA(j) == ObjCParserAndAnd {
			j++
		}
		if input.LA(j) == ObjCParserIdentifier && input.LA(j+1) == ObjCParserAssign {
			return true
		}
	}
	return false
}

// isCppStructWithBaseAhead routes non-template `struct Derived : Base { ... }`
// to the C++ struct rule while leaving ordinary C struct declarations to the
// C structOrUnionSpecifier path.
func (p *ObjCParser) isCppStructWithBaseAhead() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserStruct || input.LA(2) != ObjCParserIdentifier {
		return false
	}
	for i := 3; i <= 32; i++ {
		switch input.LA(i) {
		case ObjCParserColon:
			return true
		case ObjCParserLeftBrace, ObjCParserSemi, antlr.TokenEOF:
			return false
		}
	}
	return false
}

// isTwoIdentifierFunctionAhead avoids consuming `Type name(` as a leading
// declspec-macro prefix plus a type name with no declarator left.
func (p *ObjCParser) isTwoIdentifierFunctionAhead() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserIdentifier || input.LA(2) != ObjCParserIdentifier {
		return false
	}
	switch input.LA(3) {
	case ObjCParserLeftParen, ObjCParserLeftBracket, ObjCParserAssign,
		ObjCParserSemi, ObjCParserComma, ObjCParserRightParen, ObjCParserColon,
		ObjCParserLeftBrace:
		return true
	}
	return false
}

// isCppClassMacroAhead recognizes an export/annotation macro between `class` or
// `struct` and the declared type name, as in `class ABSL_MUST_USE_RESULT Status`.
func (p *ObjCParser) isCppClassMacroAhead() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserIdentifier || input.LA(2) != ObjCParserIdentifier {
		return false
	}
	switch input.LT(2).GetText() {
	case "final", "override":
		return false
	}
	return true
}

// isCppQualifiedOperatorDeclaratorAhead checks for `Type::operator...` style
// qualified function declarators.
func (p *ObjCParser) isCppQualifiedOperatorDeclaratorAhead() bool {
	return p.isCppQualifiedNameBeforeText("operator")
}

// isCppQualifiedDestructorDeclaratorAhead checks for `Type::~Type` style
// qualified destructor declarators.
func (p *ObjCParser) isCppQualifiedDestructorDeclaratorAhead() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserIdentifier {
		return false
	}
	for i := 2; i <= 32; i++ {
		switch input.LT(i).GetText() {
		case "~":
			return true
		case "::", ".":
			continue
		case ";", "{", "}", "(", ")":
			return false
		}
		if input.LA(i) != ObjCParserIdentifier &&
			input.LA(i) != ObjCParserLess && input.LA(i) != ObjCParserGreater &&
			input.LA(i) != ObjCParserConstant {
			return false
		}
	}
	return false
}

func (p *ObjCParser) isCppQualifiedNameBeforeText(target string) bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserIdentifier {
		return false
	}
	for i := 2; i <= 32; i++ {
		t := input.LT(i)
		if t == nil || t.GetTokenType() == antlr.TokenEOF {
			return false
		}
		if t.GetText() == target {
			return true
		}
		switch t.GetText() {
		case "::", ".":
			continue
		case ";", "{", "}", "(", ")":
			return false
		}
		if t.GetTokenType() != ObjCParserIdentifier &&
			t.GetTokenType() != ObjCParserLess && t.GetTokenType() != ObjCParserGreater &&
			t.GetTokenType() != ObjCParserConstant && t.GetTokenType() != ObjCParserComma {
			return false
		}
	}
	return false
}

// isCppAssignablePostfixAhead limits the C++ prvalue assignment target to a
// call expression immediately followed by an assignment operator. Keeping the
// predicate at the alternative start avoids ambiguity with ordinary `i++`.
func (p *ObjCParser) isCppAssignablePostfixAhead() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserIdentifier || input.LA(2) != ObjCParserLeftParen {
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
				return isAssignmentOperatorTokenType(input.LA(i + 1))
			}
		case ObjCParserSemi, ObjCParserRightBrace, antlr.TokenEOF:
			return false
		}
	}
	return false
}

func isAssignmentOperatorTokenType(t int) bool {
	switch t {
	case ObjCParserAssign, ObjCParserStarAssign, ObjCParserDivAssign,
		ObjCParserModAssign, ObjCParserPlusAssign, ObjCParserMinusAssign,
		ObjCParserLeftShiftAssign, ObjCParserRightShiftAssign,
		ObjCParserAndAssign, ObjCParserXorAssign, ObjCParserOrAssign:
		return true
	}
	return false
}

// isBareMacroMemberAhead accepts a standalone macro member without a trailing
// semicolon, such as `PROTOBUF_TSAN_DECLARE_MEMBER` before a class' closing brace.
func (p *ObjCParser) isBareMacroMemberAhead() bool {
	input := p.GetTokenStream()
	if input.LA(1) != ObjCParserIdentifier {
		return false
	}
	for i := 2; i <= 8; i++ {
		t := input.LA(i)
		if t == ObjCParserEOS {
			continue
		}
		return t == ObjCParserRightBrace
	}
	return false
}

// isCppDeclSpecMacroPrefixAhead recognizes declarations such as
// `inline PROTOBUF_ALWAYS_INLINE void f()`, where a macro follows one or more
// leading specifiers before a real type. Requiring a type-like token after the
// macro prevents `static bool f(` and `static MyType f(` from being split with
// the declared type consumed as the macro.
func (p *ObjCParser) isCppDeclSpecMacroPrefixAhead() bool {
	input := p.GetTokenStream()
	atSpec := func(i int) bool {
		switch input.LT(i).GetText() {
		case "static", "extern", "register", "typedef", "mutable",
			"thread_local", "_Thread_local", "__inline__", "__stdcall",
			"inline", "__inline", "virtual", "explicit", "friend",
			"constexpr", "consteval", "constinit", "const", "volatile",
			"restrict", "__restrict", "__restrict__", "_Noreturn":
			return true
		}
		return false
	}
	isTypeWord := func(word string) bool {
		switch word {
		case "void", "char", "short", "int", "long", "float", "double",
			"signed", "unsigned", "_Bool", "_Complex", "bool", "wchar_t",
			"char8_t", "char16_t", "char32_t", "auto", "struct", "union",
			"enum", "class", "typename", "decltype":
			return true
		}
		return false
	}
	j := 1
	for j <= 16 && atSpec(j) {
		j++
	}
	if j == 1 || input.LA(j) != ObjCParserIdentifier {
		return false
	}
	if isTypeWord(input.LT(j).GetText()) {
		return false
	}
	j++
	for j <= 24 && atSpec(j) {
		j++
	}
	word := input.LT(j).GetText()
	if isTypeWord(word) {
		return true
	}
	switch input.LA(j) {
	case ObjCParserDColon, ObjCParserTypeof:
		return true
	case ObjCParserIdentifier:
		next := input.LT(j + 1)
		if next == nil {
			return false
		}
		switch next.GetText() {
		case "::", "<", "*", "&", "&&":
			return true
		}
		if next.GetTokenType() == ObjCParserIdentifier {
			return true
		}
	}
	return false
}

func (p *ObjCParser) isObjcBoxedIdentifier() bool {
	input := p.GetTokenStream()
	return input.LA(1) == ObjCParserIdentifier && !p.isOneOfIdentifierText("synchronized", "try", "throw", "autoreleasepool")
}
