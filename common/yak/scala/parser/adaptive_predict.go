package scalaparser

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const (
	predictSimpleExpr uint8 = iota + 1
	predictDefSig
	predictClassDef
	predictObjectDef
	predictInfixExpr
	predictExpr1
)

var predictionDispatch []uint8

func init() {
	ScalaParserInit()
	atn := ScalaParserParserStaticData.atn
	predictionDispatch = make([]uint8, len(atn.DecisionToState))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictSimpleExpr, ScalaParserRULE_simpleExpr, antlr.ATNStateStarLoopEntry, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictDefSig, ScalaParserRULE_defSig, antlr.ATNStateBlockStart, 2, 1, antlr4util.PredictionStartsWith(ScalaParserLBRACKET))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictClassDef, ScalaParserRULE_classDef, antlr.ATNStateBlockStart, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictObjectDef, ScalaParserRULE_objectDef, antlr.ATNStateBlockStart, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictInfixExpr, ScalaParserRULE_infixExpr, antlr.ATNStateStarLoopEntry, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictExpr1, ScalaParserRULE_expr1, antlr.ATNStateBlockStart, 11, 1, nil)
}

// SetFastPrediction enables bounded lookahead for SLL passes that cancel on error.
func (p *ScalaParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *ScalaParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	switch predictionDispatch[decision] {
	case predictSimpleExpr, predictInfixExpr:
		// These delimiters cannot start a selector, type application, argument
		// list or colon argument. A brace or colon can belong to the caller.
		switch input.LA(1) {
		case ScalaParserRPAREN, ScalaParserRBRACKET, ScalaParserRBRACE, ScalaParserCOMMA, ScalaParserSEMI, ScalaParserNEWLINE, ScalaParserASSIGN:
			return 2
		}
	case predictExpr1:
		switch input.LA(1) {
		case ScalaParserTHROW:
			return 7
		case ScalaParserRETURN:
			return 8
		case ScalaParserFOR:
			return 9
		case ScalaParserId, ScalaParserVarid, ScalaParserBacktickId, ScalaParserNEW,
			ScalaParserTHIS, ScalaParserSUPER, ScalaParserLPAREN, ScalaParserLBRACE,
			ScalaParserBooleanLiteral, ScalaParserNullLiteral, ScalaParserIntegerLiteral,
			ScalaParserFloatingPointLiteral, ScalaParserCharacterLiteral, ScalaParserStringLiteral:
			return 11
		}

	case predictDefSig:
		switch input.LA(1) {
		case ScalaParserLPAREN:
			// An implicit parameter clause can instead belong to defSig directly.
			if input.LA(2) != ScalaParserIMPLICIT && memberSignature(ctx) {
				return 1
			}
		case ScalaParserLBRACKET:
			if memberSignature(ctx) {
				return 1
			}
		case ScalaParserCOLON, ScalaParserASSIGN:
			return 2
		}

	case predictClassDef:
		if topLevelTemplate(ctx, input) {
			return 1
		}

	case predictObjectDef:
		if topLevelTemplate(ctx, input) {
			return 1
		}

	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

// At top level, a definition must be followed by a statement separator
// or the end of its enclosing list. An immediate template opener belongs
// to this definition. In expression/block contexts it may have another owner.
func topLevelTemplate(ctx antlr.ParserRuleContext, input antlr.TokenStream) bool {
	tmpl, ok := ctx.GetParent().(*TmplDefContext)
	if !ok {
		return false
	}
	def, ok := tmpl.GetParent().(*Def_Context)
	if !ok {
		return false
	}
	if _, ok := def.GetParent().(*TopStatContext); !ok {
		return false
	}
	switch input.LA(1) {
	case ScalaParserLBRACE, ScalaParserEXTENDS, ScalaParserDERIVES, ScalaParserINDENT:
		return true
	}
	return false
}

// A refinement declaration requires ':' after its signature. At top level and
// in a template, starting a new statement requires a separator. In a block
// an immediately following parenthesis can instead start a new expression.
func memberSignature(ctx antlr.ParserRuleContext) bool {
	switch owner := ctx.GetParent().(type) {
	case *DefDclContext:
		return true
	case *DefDefContext:
		def, ok := owner.GetParent().(*Def_Context)
		if !ok {
			return false
		}
		switch def.GetParent().(type) {
		case *TopStatContext, *TemplateStatContext:
			return true
		}
	}
	return false
}
