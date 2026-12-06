package cppparser

import "github.com/yaklang/antlr/v4"

// SetFastPrediction enables bounded lookahead for SLL passes that cancel on error.
func (p *CPPParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *CPPParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	state := p.GetATN().DecisionToState[decision]
	switch decision {
	case 73:
		if state.GetRuleIndex() == CPPParserRULE_assignmentExpression && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 3 {
			switch input.LA(1) {
			case CPPParserThrow:
				return 3
			case CPPParserIdentifier, CPPParserIntegerLiteral, CPPParserCharacterLiteral, CPPParserBooleanLiteral, CPPParserFloatingLiteral, CPPParserPointerLiteral:
				switch input.LA(2) {
				case CPPParserSemi, CPPParserComma, CPPParserRightParen, CPPParserRightBracket, CPPParserRightBrace:
					return 1
				}
			}
		}
	case 77:
		if state.GetRuleIndex() == CPPParserRULE_statement && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 3 {
			switch input.LA(1) {
			case CPPParserCase, CPPParserDefault:
				return 1
			case CPPParserReturn, CPPParserBreak, CPPParserContinue, CPPParserIf, CPPParserSwitch, CPPParserFor, CPPParserWhile, CPPParserDo, CPPParserLeftBrace, CPPParserTry, CPPParserGoto:
				return 3
			case CPPParserIdentifier:
				if input.LA(2) == CPPParserColon {
					return 1
				}
			}
		}
	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}
