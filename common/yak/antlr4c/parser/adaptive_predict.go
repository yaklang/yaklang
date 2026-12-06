package c

import "github.com/yaklang/antlr/v4"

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
	state := p.GetATN().DecisionToState[decision]
	switch decision {
	case 13:
		if state.GetRuleIndex() == CParserRULE_primaryExpression && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 9 {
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
		}
	case 127:
		if state.GetRuleIndex() == CParserRULE_declarationSpecifier && state.GetStateType() == antlr.ATNStateStarLoopEntry && len(state.GetTransitions()) == 2 {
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
		}
	case 371:
		if state.GetRuleIndex() == CParserRULE_statement && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 12 {
			switch input.LA(1) {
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
		}
	case 418:
		if state.GetRuleIndex() == CParserRULE_blockItem && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 3 {
			switch input.LA(1) {
			case CParserIf, CParserSwitch, CParserWhile, CParserFor, CParserDo, CParserBreak, CParserContinue, CParserReturn, CParserGoto, CParserLeftBrace, CParserAsm:
				return 2
			case CParserTypedef, CParserStatic, CParserExtern, CParserConst, CParserInt, CParserChar, CParserVoid, CParserStruct, CParserUnsigned, CParserSigned, CParserShort, CParserLong, CParserFloat, CParserDouble, CParserUnion, CParserEnum:
				return 3
			case CParserIdentifier:
				switch input.LA(2) {
				case CParserAssign, CParserPlusPlus, CParserMinusMinus, CParserColon:
					return 2
				}
			}
		}
	case 478:
		if state.GetRuleIndex() == CParserRULE_externalDeclaration && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 7 {
			// A simple typed declarator with punctuation cannot be a standalone
			// specifier or an unexpanded top-level macro.
			switch input.LA(1) {
			case CParserInt, CParserChar, CParserVoid, CParserFloat, CParserDouble, CParserBool:
				if input.LA(2) == CParserIdentifier {
					switch input.LA(3) {
					case CParserLeftParen, CParserLeftBracket, CParserAssign, CParserSemi:
						return 1
					}
				}
			}
		}
	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}
