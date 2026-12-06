package scalaparser

import "github.com/yaklang/antlr/v4"

// SetFastPrediction enables bounded lookahead for SLL passes that cancel on error.
func (p *ScalaParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *ScalaParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	state := p.GetATN().DecisionToState[decision]
	switch decision {
	case 95:
		if state.GetRuleIndex() == ScalaParserRULE_simpleExpr && state.GetStateType() == antlr.ATNStateStarLoopEntry && len(state.GetTransitions()) == 2 {
			// These delimiters cannot start a selector, type application, argument
			// list or colon argument. A brace or colon can belong to the caller.
			switch input.LA(1) {
			case ScalaParserRPAREN, ScalaParserRBRACKET, ScalaParserRBRACE, ScalaParserCOMMA, ScalaParserSEMI, ScalaParserNEWLINE, ScalaParserASSIGN:
				return 2
			}
		}
	case 220:
		if state.GetRuleIndex() == ScalaParserRULE_defSig && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 2 {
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
		}
	case 226:
		if state.GetRuleIndex() == ScalaParserRULE_classDef && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 2 {
			if topLevelTemplate(ctx, input) {
				return 1
			}
		}
	case 231:
		if state.GetRuleIndex() == ScalaParserRULE_objectDef && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 2 {
			if topLevelTemplate(ctx, input) {
				return 1
			}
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
