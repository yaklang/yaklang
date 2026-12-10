package parser

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const (
	predictStat uint8 = iota + 1
	predictArguments
	predictVarOrExp
	predictVarSuffix
)

var predictionDispatch []uint8

func init() {
	LuaParserInit()
	atn := LuaParserParserStaticData.atn
	predictionDispatch = make([]uint8, len(atn.DecisionToState))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictStat, LuaParserRULE_stat, antlr.ATNStateBlockStart, 15, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictArguments, LuaParserRULE_explist, antlr.ATNStateStarLoopEntry, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictVarOrExp, LuaParserRULE_varOrExp, antlr.ATNStateBlockStart, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictVarSuffix, LuaParserRULE_var, antlr.ATNStateStarLoopEntry, 2, 1, nil)
}

// SetFastPrediction enables bounded lookahead for SLL passes that cancel on error.
func (p *LuaParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *LuaParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	switch predictionDispatch[decision] {
	case predictStat:
		switch input.LA(1) {
		case LuaParserNAME:
			if input.LA(2) == LuaParserAssignEq || input.LA(2) == LuaParserComma {
				return 2
			}
		case LuaParserIf:
			return 10
		case LuaParserLocal:
			switch input.LA(2) {
			case LuaParserFunction:
				return 14
			case LuaParserNAME:
				return 15
			}
		case LuaParserWhile:
			return 8
		case LuaParserFunction:
			return 13
		}
	case predictArguments:
		if _, ok := ctx.GetParent().(*ArgsContext); ok {
			if alt := argumentListPrefix(input); alt != 0 {
				return alt
			}
		}
	case predictVarOrExp:
		if input.LA(1) == LuaParserNAME {
			return 1
		}
	case predictVarSuffix:
		// Calls can belong to varSuffix or the outer prefixexp/functioncall.
		switch input.LA(1) {
		case LuaParserDot, LuaParserLBracket:
			return 1
		case LuaParserComma, LuaParserAssignEq, LuaParserRParen, LuaParserRBracket, LuaParserRBrace, LuaParserEnd, LuaParserThen, LuaParserSemiColon:
			return 2
		}
	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

// In parenthesized args, explist is followed only by ')'. A comma after a
// simple atom or dotted name therefore belongs to (exp Comma)*. Calls,
// indices, operators and function bodies keep ANTLR's prediction.
func argumentListPrefix(input antlr.TokenStream) int {
	i := 2
	switch input.LA(1) {
	case LuaParserNAME:
		for i < 16 && input.LA(i) == LuaParserDot && input.LA(i+1) == LuaParserNAME {
			i += 2
		}
	case LuaParserNil, LuaParserFalse, LuaParserTrue, LuaParserINT, LuaParserHEX, LuaParserFLOAT, LuaParserHEX_FLOAT, LuaParserNORMALSTRING, LuaParserCHARSTRING, LuaParserLONGSTRING, LuaParserEllipsis:
	default:
		return 0
	}
	switch input.LA(i) {
	case LuaParserComma:
		return 1
	case LuaParserRParen:
		return 2
	}
	return 0
}
