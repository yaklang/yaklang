package c

import "github.com/yaklang/antlr/v4"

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
				if input.LA(2) != CParserLeftParen {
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
	case 364:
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
	case 405:
		if state.GetRuleIndex() == CParserRULE_blockItem && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 3 {
			switch input.LA(1) {
			case CParserIf, CParserSwitch, CParserWhile, CParserFor, CParserDo, CParserBreak, CParserContinue, CParserReturn, CParserGoto, CParserLeftBrace:
				return 2
			case CParserTypedef, CParserStatic, CParserExtern, CParserConst, CParserInt, CParserChar, CParserVoid, CParserStruct, CParserUnsigned, CParserSigned, CParserShort, CParserLong, CParserFloat, CParserDouble, CParserUnion, CParserEnum:
				return 3
			}
		}
	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}
