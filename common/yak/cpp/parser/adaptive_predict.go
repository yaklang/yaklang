package cppparser

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const (
	predictAssignment uint8 = iota + 1
	predictTypeName
	predictPostfix
	predictTemplateArg
	predictStatement
	predictTypeSpecifierSeq
	predictDeclSpecifierSeq
)

var predictionDispatch []uint8

func init() {
	CPPParserInit()
	atn := CPPParserParserStaticData.atn
	predictionDispatch = make([]uint8, len(atn.DecisionToState))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictTypeName, CPPParserRULE_theTypeName, antlr.ATNStateBlockStart, 4, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictPostfix, CPPParserRULE_postfixExpression, antlr.ATNStateBlockStart, 4, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictTemplateArg, CPPParserRULE_templateArgument, antlr.ATNStateBlockStart, 3, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictAssignment, CPPParserRULE_assignmentExpression, antlr.ATNStateBlockStart, 4, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictStatement, CPPParserRULE_statement, antlr.ATNStateBlockStart, 3, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictTypeSpecifierSeq, CPPParserRULE_typeSpecifierSeq, antlr.ATNStatePlusLoopBack, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictDeclSpecifierSeq, CPPParserRULE_declSpecifierSeq, antlr.ATNStatePlusLoopBack, 2, 1, nil)
}

// A full-context pass may use locally unambiguous predictions while
// it can still bail out and retry with the ordinary recovery strategy.
func (p *CPPParser) SupportsFastLL() bool { return !p.disableFastPrediction }

// SetFastPrediction enables bounded lookahead for passes that cancel on error.
func (p *CPPParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *CPPParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}

	switch predictionDispatch[decision] {
	case predictTypeName:
		// className covers both Identifier and simpleTemplateId. The
		// remaining alternatives are identical or strict subsets.
		if input.LA(1) == CPPParserIdentifier {
			return 1
		}
	case predictPostfix:
		// For a bare name followed by parentheses, both the type
		// construction and the call consume the same expressionList.
		// The primary expression wins if the call suffix is available.
		if input.LA(1) == CPPParserIdentifier && input.LA(2) == CPPParserLeftParen && p.Precpred(ctx, 6) {
			return 1
		}
	case predictTemplateArg:
		if input.LA(1) == CPPParserIdentifier && input.LA(2) == CPPParserComma {
			return 1
		}
	}
	if interpreter.GetPredictionMode() != antlr.PredictionModeSLL {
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
