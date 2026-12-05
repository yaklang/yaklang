package kotlinparser

import "github.com/yaklang/antlr/v4"

// SetFastPrediction enables bounded lookahead at selected grammar decisions.
func (p *KotlinParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *KotlinParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	mode := interpreter.GetPredictionMode()
	if p.disableFastPrediction || (mode != antlr.PredictionModeLL && mode != antlr.PredictionModeSLL) {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	if mode == antlr.PredictionModeSLL {
		strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
		if !ok || !strategy.BailsOnSyntaxError() {
			return interpreter.AdaptivePredict(base, input, decision, ctx)
		}
	}
	state := p.GetATN().DecisionToState[decision]
	switch decision {
	case 32:
		if mode == antlr.PredictionModeSLL && state.GetRuleIndex() == KotlinParserRULE_classDeclaration && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 3 {
			if inDeclarationList(ctx) {
				i := skipNewlines(input, 1)
				if i != 0 && input.LA(i) == KotlinParserLCURL && classMemberPrefix(input, i+1) {
					return 1
				}
			}
		}
	case 106:
		if state.GetRuleIndex() == KotlinParserRULE_functionDeclaration && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 2 {
			if inDeclarationList(ctx) {
				if i := skipNewlines(input, 1); i != 0 {
					switch input.LA(i) {
					case KotlinParserASSIGNMENT, KotlinParserLCURL:
						return 1
					}
				}
			}
		}
	case 131:
		if mode == antlr.PredictionModeSLL && state.GetRuleIndex() == KotlinParserRULE_objectDeclaration && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 2 {
			if inDeclarationList(ctx) {
				if i := skipNewlines(input, 1); i != 0 && input.LA(i) == KotlinParserLCURL {
					return 1
				}
			}
		}
	case 308:
		if state.GetRuleIndex() == KotlinParserRULE_postfixUnaryExpression && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 2 {
			// A one-token primary followed by a closing delimiter or comma
			// cannot have a postfix suffix. Keep the original alternative.
			if input.LA(1) == KotlinParserIdentifier {
				switch input.LA(2) {
				case KotlinParserRPAREN, KotlinParserRCURL, KotlinParserRSQUARE, KotlinParserCOMMA:
					return 1
				}
			}
		}
	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

// The next top-level object or class member must start with a declaration.
// A block cannot be a freestanding statement in either of those lists.
func inDeclarationList(ctx antlr.ParserRuleContext) bool {
	decl, ok := ctx.GetParent().(*DeclarationContext)
	if !ok {
		return false
	}
	switch decl.GetParent().(type) {
	case *TopLevelObjectContext, *ClassMemberDeclarationContext:
		return true
	}
	return false
}

func skipNewlines(input antlr.TokenStream, i int) int {
	for ; i <= 16; i++ {
		if input.LA(i) != KotlinParserNL {
			return i
		}
	}
	return 0
}

// Both classBody and enumClassBody start with a brace. A hard declaration
// keyword cannot be an enum entry's simpleIdentifier. The soft modifier
// "fun" needs an additional token that only a function declaration accepts.
func classMemberPrefix(input antlr.TokenStream, i int) bool {
	i = skipNewlines(input, i)
	if i == 0 {
		return false
	}
	switch input.LA(i) {
	case KotlinParserPRIVATE, KotlinParserPROTECTED, KotlinParserPUBLIC, KotlinParserINTERNAL:
		i = skipNewlines(input, i+1)
		if i == 0 {
			return false
		}
	}
	switch input.LA(i) {
	case KotlinParserVAL, KotlinParserVAR, KotlinParserCLASS, KotlinParserINTERFACE, KotlinParserOBJECT:
		return true
	case KotlinParserFUN:
		return input.LA(i+1) == KotlinParserIdentifier && input.LA(i+2) == KotlinParserLPAREN &&
			((input.LA(i+3) == KotlinParserIdentifier && input.LA(i+4) == KotlinParserCOLON) ||
				(input.LA(i+3) == KotlinParserRPAREN && input.LA(i+4) == KotlinParserASSIGNMENT))
	}
	return false
}
