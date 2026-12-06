package cppparser

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const (
	predictAssignment uint8 = iota + 1
	predictStatement
	predictTypeSpecifierSeq
	predictDeclSpecifierSeq
)

var predictionDispatch []uint8

func init() {
	CPPParserInit()
	atn := CPPParserParserStaticData.atn
	predictionDispatch = make([]uint8, len(atn.DecisionToState))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictAssignment, CPPParserRULE_assignmentExpression, antlr.ATNStateBlockStart, 3, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictStatement, CPPParserRULE_statement, antlr.ATNStateBlockStart, 3, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictTypeSpecifierSeq, CPPParserRULE_typeSpecifierSeq, antlr.ATNStatePlusLoopBack, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictDeclSpecifierSeq, CPPParserRULE_declSpecifierSeq, antlr.ATNStatePlusLoopBack, 2, 1, nil)
}

// SetFastPrediction enables bounded lookahead for SLL passes that cancel on error.
func (p *CPPParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *CPPParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	switch predictionDispatch[decision] {
	case predictAssignment:
		switch input.LA(1) {
		case CPPParserThrow:
			return 3
		case CPPParserIdentifier, CPPParserIntegerLiteral, CPPParserCharacterLiteral, CPPParserBooleanLiteral, CPPParserFloatingLiteral, CPPParserPointerLiteral:
			switch input.LA(2) {
			case CPPParserSemi, CPPParserComma, CPPParserRightParen, CPPParserRightBracket, CPPParserRightBrace:
				return 1
			}
		}

	case predictStatement:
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
	case predictTypeSpecifierSeq, predictDeclSpecifierSeq:
		switch input.LA(1) {
		case CPPParserRightParen, CPPParserRightBracket, CPPParserRightBrace,
			CPPParserComma, CPPParserSemi, CPPParserAssign, CPPParserGreater,
			CPPParserStar, CPPParserAnd, CPPParserAndAnd, CPPParserEllipsis:
			// None of these tokens starts either kind of specifier. The
			// declaration loop is non-greedy and numbers its exit first.
			if predictionDispatch[decision] == predictDeclSpecifierSeq {
				return 1
			}
			return 2
		}

	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}
