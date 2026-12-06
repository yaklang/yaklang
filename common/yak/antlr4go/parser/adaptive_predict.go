package gol

import "github.com/yaklang/antlr/v4"

// SetFastPrediction enables bounded lookahead for SLL passes that cancel on error.
func (p *GoParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *GoParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	state := p.GetATN().DecisionToState[decision]
	switch decision {
	case 71:
		if state.GetRuleIndex() == GoParserRULE_simpleStmt && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 3 {
			if input.LA(1) == GoParserIDENTIFIER {
				switch input.LA(2) {
				case GoParserDECLARE_ASSIGN:
					return 2
				case GoParserASSIGN, GoParserPLUS_PLUS, GoParserMINUS_MINUS:
					return 3
				}
			}
		}
	case 139:
		if state.GetRuleIndex() == GoParserRULE_typeName && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 2 {
			if input.LA(1) == GoParserIDENTIFIER {
				switch input.LA(2) {
				case GoParserDOT:
					if input.LA(3) == GoParserIDENTIFIER && parameterTypeName(ctx) {
						return 1
					}
				case GoParserL_CURLY, GoParserCOMMA, GoParserR_PAREN, GoParserR_BRACKET, GoParserL_BRACKET, GoParserR_CURLY:
					return 2
				}
			}
		}
	case 147:
		if state.GetRuleIndex() == GoParserRULE_signature && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 2 {
			// In a source-file declaration the signature is followed by whitespace,
			// a body, another declaration, or EOF. None starts with an identifier.
			switch ctx.GetParent().(type) {
			case *FunctionDeclContext, *MethodDeclContext:
				if input.LA(1) == GoParserIDENTIFIER {
					return 1
				}
				if input.LA(1) == GoParserL_CURLY {
					return 2
				}
			}
		}
	case 167:
		if state.GetRuleIndex() == GoParserRULE_primaryExpr && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 3 {
			switch input.LA(1) {
			case GoParserNIL_LIT, GoParserDECIMAL_LIT, GoParserBINARY_LIT, GoParserOCTAL_LIT, GoParserHEX_LIT, GoParserFLOAT_LIT, GoParserIMAGINARY_LIT, GoParserRAW_STRING_LIT, GoParserINTERPRETED_STRING_LIT, GoParserRAW_CHAR_LIT:
				return 1
			case GoParserIDENTIFIER:
				if namedLiteralBeforeBlock(ctx, input) {
					return p.predictWithFullContext(base, input, decision, ctx)
				}
				switch input.LA(2) {
				case GoParserCOMMA, GoParserR_PAREN, GoParserR_BRACKET, GoParserSEMI, GoParserASSIGN, GoParserEQUALS,
					GoParserNOT_EQUALS, GoParserPLUS, GoParserMINUS, GoParserSTAR, GoParserDIV, GoParserMOD,
					GoParserLOGICAL_AND, GoParserLOGICAL_OR, GoParserR_CURLY:
					return 1
				}
			}
		}
	case 171:
		if state.GetRuleIndex() == GoParserRULE_primaryExpr && state.GetStateType() == antlr.ATNStateStarLoopEntry && len(state.GetTransitions()) == 2 {
			// Every recursive suffix starts with a dot, bracket or parenthesis.
			// A type-switch guard can reserve the dot for its own suffix.
			switch input.LA(1) {
			case GoParserL_PAREN:
				if callRequired(ctx) && p.Precpred(ctx, 1) {
					return 1
				}
			case GoParserCOMMA, GoParserR_PAREN, GoParserR_BRACKET, GoParserR_CURLY, GoParserEOS, GoParserSEMI, GoParserASSIGN, GoParserL_CURLY:
				return 2
			}
		}
	case 177:
		if state.GetRuleIndex() == GoParserRULE_operand && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 3 &&
			input.LA(1) == GoParserIDENTIFIER && namedLiteralBeforeBlock(ctx, input) {
			return p.predictWithFullContext(base, input, decision, ctx)
		}
	case 212:
		if state.GetRuleIndex() == GoParserRULE_arguments && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 2 {
			switch input.LA(1) {
			case GoParserNIL_LIT, GoParserDECIMAL_LIT, GoParserBINARY_LIT, GoParserOCTAL_LIT, GoParserHEX_LIT,
				GoParserFLOAT_LIT, GoParserIMAGINARY_LIT, GoParserRAW_STRING_LIT, GoParserINTERPRETED_STRING_LIT,
				GoParserRAW_CHAR_LIT, GoParserPLUS, GoParserMINUS, GoParserEXCLAMATION, GoParserCARET, GoParserAMPERSAND:
				return 1
			}
		}
	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

// SLL cannot reliably distinguish a named composite literal from the block
// that follows a control header. Resolve that prefix in the actual enclosing
// context so a single ambiguous brace does not force a second file parse.
func namedLiteralBeforeBlock(ctx antlr.ParserRuleContext, input antlr.TokenStream) bool {
	i := 2
	if input.LA(i) == GoParserDOT && input.LA(i+1) == GoParserIDENTIFIER {
		i += 2
	}
	if input.LA(i) != GoParserL_CURLY {
		return false
	}
	for parent := ctx.GetParent(); parent != nil; parent = parent.GetParent() {
		switch parent.(type) {
		case *PrimaryExprContext, *ExpressionContext, *ExpressionListContext, *ExprSimpleStmtContext,
			*SimpleStmtContext, *RangeClauseContext, *ForClauseContext:
		case *IfStmtContext, *ForStmtContext, *ExprSwitchStmtContext:
			return true
		default:
			return false
		}
	}
	return false
}

func (p *GoParser) predictWithFullContext(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	mode := interpreter.GetPredictionMode()
	interpreter.SetPredictionMode(antlr.PredictionModeLL)
	defer interpreter.SetPredictionMode(mode)
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

// A qualified name used as a parameter type cannot leave its dot for a
// method expression. Allow the pointer wrappers in parameters such as *pkg.T.
func parameterTypeName(ctx antlr.ParserRuleContext) bool {
	for parent := ctx.GetParent(); parent != nil; parent = parent.GetParent() {
		switch parent.(type) {
		case *Type_Context, *TypeLitContext, *PointerTypeContext:
		case *ParameterDeclContext:
			return true
		default:
			return false
		}
	}
	return false
}

// An if condition must reach its block, and an index must reach ']'. An
// opening parenthesis cannot follow the enclosing expression in either rule.
// In a statement list it can instead start the next statement.
func callRequired(ctx antlr.ParserRuleContext) bool {
	for parent := ctx.GetParent(); parent != nil; parent = parent.GetParent() {
		switch parent.(type) {
		case *ExpressionContext:
		case *IfStmtContext, *IndexContext:
			return true
		default:
			return false
		}
	}
	return false
}
