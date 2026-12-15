package c

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const (
	predictPrimary uint8 = iota + 1
	predictSpecifierPrefix
	predictStatement
	predictBlockItem
	predictExternal
	predictParameter
	predictDirectDeclarator
	predictSpecifier
	predictCoreExpression
	predictExpression
)

var predictionDispatch []uint8

func init() {
	CParserInit()
	atn := CParserParserStaticData.atn
	predictionDispatch = make([]uint8, len(atn.DecisionToState))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictPrimary, CParserRULE_primaryExpression, antlr.ATNStateBlockStart, 10, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictSpecifierPrefix, CParserRULE_declarationSpecifier, antlr.ATNStateStarLoopEntry, 2, 2, antlr4util.PredictionStartsWith(CParserInt))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictStatement, CParserRULE_statement, antlr.ATNStateBlockStart, 12, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictBlockItem, CParserRULE_blockItem, antlr.ATNStateBlockStart, 3, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictExternal, CParserRULE_externalDeclaration, antlr.ATNStateBlockStart, 8, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictParameter, CParserRULE_parameterDeclaration, antlr.ATNStateBlockStart, 2, 1, antlr4util.PredictionStartsWith(CParserIdentifier))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictDirectDeclarator, CParserRULE_directDeclarator, antlr.ATNStateBlockStart, 7, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictSpecifier, CParserRULE_declarationSpecifier, antlr.ATNStateBlockStart, 2, 1, antlr4util.PredictionStartsWith(CParserAuto))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictCoreExpression, CParserRULE_coreExpression, antlr.ATNStateBlockStart, 3, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictExpression, CParserRULE_expression, antlr.ATNStateBlockStart, 7, 1, nil)
}

// A function-like macro can expand to a complete statement. Accept a missing
// semicolon at a statement boundary while leaving ordinary calls to the
// expression-statement alternative.
func (p *CParser) macroStatementBeforeBoundary() bool {
	input := p.GetTokenStream()
	if input.LA(1) != CParserIdentifier || input.LA(2) != CParserLeftParen {
		return false
	}
	depth := 1
	for i := 3; i <= 128; i++ {
		switch input.LA(i) {
		case CParserLeftParen:
			depth++
		case CParserRightParen:
			depth--
			if depth == 0 {
				next := input.LT(i + 1)
				switch next.GetTokenType() {
				case CParserRightBrace, CParserElse, CParserCase, CParserDefault:
					return true
				case CParserIdentifier:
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

// SetFastPrediction enables bounded lookahead for SLL passes that cancel on error.
func (p *CParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *CParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	switch predictionDispatch[decision] {
	case predictPrimary:
		switch input.LA(1) {
		case CParserConstant:
			return 2
		case CParserStringLiteral:
			return 3
		case CParserIdentifier:
			switch input.LA(2) {
			case CParserStringLiteral:
				return 3
			case CParserLeftParen:
				// The identifier can start a macro call.
			default:
				return 1
			}
		}

	case predictSpecifierPrefix:
		// signed, unsigned and _Atomic can be either qualifiers or types.
		switch input.LA(1) {
		case CParserSigned, CParserUnsigned:
			// In a declaration, a second bare int or char cannot start
			// the declarator or end the declaration. The prefix qualifier
			// must be consumed; signed/unsigned long also has a type alternative.
			if _, ok := ctx.GetParent().(*DeclarationContext); ok && (input.LA(2) == CParserChar || input.LA(2) == CParserInt) {
				return 1
			}
		case CParserTypedef, CParserStatic, CParserRegister, CParserExtern, CParserAuto, CParserInline, CParserConst, CParserVolatile, CParserRestrict:
			return 1
		case CParserChar, CParserVoid, CParserInt, CParserShort, CParserLong, CParserStruct, CParserEnum, CParserUnion, CParserFloat, CParserDouble, CParserBool:
			return 2
		}
	case predictSpecifier:
		// Only the unprefixed alternative accepts an identifier as the
		// type name. A following pointer or a parameter name can end it.
		if input.LA(1) == CParserIdentifier &&
			(input.LA(2) == CParserStar || (input.LA(2) == CParserIdentifier && parameterEnd(input.LA(3)))) {
			return 2
		}
	case predictParameter:
		if input.LA(1) == CParserIdentifier && input.LA(2) == CParserIdentifier && parameterEnd(input.LA(3)) {
			return 1
		}
	case predictDirectDeclarator:
		if input.LA(1) == CParserIdentifier {
			switch input.LA(2) {
			case CParserRightParen, CParserComma, CParserAssign, CParserSemi:
				return 1
			}
		}

	case predictStatement:
		switch input.LA(1) {
		case CParserIdentifier:
			if pointerAssignmentAlternative(input) == 2 {
				return 4
			}
		case CParserLeftBrace:
			return 2
		case CParserIf, CParserSwitch:
			return 6
		case CParserFor, CParserWhile, CParserDo:
			return 7
		case CParserReturn, CParserContinue, CParserBreak, CParserGoto:
			return 8
		case CParserAsm:
			return 9
		}

	case predictBlockItem:
		switch input.LA(1) {
		case CParserIf, CParserSwitch, CParserWhile, CParserFor, CParserDo, CParserBreak, CParserContinue, CParserReturn, CParserGoto, CParserLeftBrace, CParserAsm:
			return 2
		case CParserTypedef, CParserStatic, CParserExtern, CParserConst, CParserInt, CParserChar, CParserVoid, CParserStruct, CParserUnsigned, CParserSigned, CParserShort, CParserLong, CParserFloat, CParserDouble, CParserUnion, CParserEnum:
			return 3
		case CParserIdentifier:
			switch input.LA(2) {
			case CParserAssign, CParserPlusPlus, CParserMinusMinus, CParserColon:
				return 2
			case CParserStar:
				if alt := pointerAssignmentAlternative(input); alt != 0 {
					return alt
				}
			}
		}

	case predictCoreExpression:
		if input.LA(1) == CParserIdentifier && pointerAssignmentAlternative(input) == 2 {
			return 3
		}
	case predictExpression:
		// A dotted or indirect member designator followed by an
		// assignment must enter the lvalue alternative. Limit the lookahead
		// and leave subscripts and more involved expressions to the ATN.
		if input.LA(1) == CParserIdentifier {
			i := 2
			for i <= 16 && (input.LA(i) == CParserDot || input.LA(i) == CParserArrow) && input.LA(i+1) == CParserIdentifier {
				i += 2
			}
			if input.LA(i) == CParserAssign {
				return 6
			}
		}
	case predictExternal:
		// A simple typed declarator with punctuation cannot be a standalone
		// specifier or an unexpanded top-level macro.
		switch input.LA(1) {
		case CParserIdentifier:
			if standaloneConstantMacro(input) {
				return 3
			}
		case CParserInt, CParserChar, CParserVoid, CParserFloat, CParserDouble, CParserBool:
			if input.LA(2) == CParserIdentifier {
				switch input.LA(3) {
				case CParserLeftParen, CParserLeftBracket, CParserAssign, CParserSemi:
					return 1
				}
			}
		}

	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

func parameterEnd(token int) bool {
	return token == CParserRightParen || token == CParserComma
}

func pointerAssignmentAlternative(input antlr.TokenStream) int {
	if input.LA(2) != CParserStar {
		return 0
	}
	i := 2
	qualified := false
	for i <= 32 && input.LA(i) == CParserStar {
		i++
		for i <= 32 {
			switch input.LA(i) {
			case CParserConst, CParserVolatile, CParserRestrict:
				qualified = true
				i++
				continue
			}
			break
		}
	}
	if i <= 32 && input.LA(i) == CParserIdentifier && input.LA(i+1) == CParserAssign {
		if qualified || input.LA(i+2) == CParserLeftBrace {
			return 3
		}
		// The grammar admits a * (b = c) and gives statement priority.
		// A qualifier or a braced initializer makes it a declaration.
		return 2
	}
	return 0
}

// A constant-argument macro before a typed function definition cannot be
// its declarator or a K&R declaration. Check the opening body brace before
// choosing a standalone macro so prototypes still go through the ATN.
func standaloneConstantMacro(input antlr.TokenStream) bool {
	i := 1
	for i <= 32 && input.LA(i) == CParserIdentifier && input.LA(i+1) == CParserLeftParen &&
		input.LA(i+2) == CParserConstant && input.LA(i+3) == CParserRightParen {
		i += 4
		for i <= 32 && input.LA(i) == CParserEOS {
			i++
		}
	}
	if i == 1 || i > 32 || input.LA(i) != CParserVoid || input.LA(i+1) != CParserIdentifier || input.LA(i+2) != CParserLeftParen {
		return false
	}
	depth := 1
	for i += 3; i <= 64; i++ {
		switch input.LA(i) {
		case CParserLeftParen:
			depth++
		case CParserRightParen:
			depth--
			if depth == 0 {
				for i++; i <= 64 && input.LA(i) == CParserEOS; i++ {
				}
				return input.LA(i) == CParserLeftBrace
			}
		case CParserSemi, CParserLeftBrace, CParserRightBrace, antlr.TokenEOF:
			return false
		}
	}
	return false
}
