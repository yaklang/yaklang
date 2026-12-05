package rustparser

import "github.com/yaklang/antlr/v4"

// SetFastPrediction enables bounded lookahead for SLL passes that cancel on error.
func (p *RustParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *RustParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	state := p.GetATN().DecisionToState[decision]
	switch decision {
	case 190:
		if state.GetRuleIndex() == RustParserRULE_statements && state.GetStateType() == antlr.ATNStatePlusLoopBack && len(state.GetTransitions()) == 2 {
			if alt := statementsPrefix(ctx, input); alt != 0 {
				return alt
			}
			if input.LA(1) == RustParserRCURLYBRACE {
				return 2
			}
		}
	case 192:
		if state.GetRuleIndex() == RustParserRULE_statements && state.GetStateType() == antlr.ATNStateBlockStart && len(state.GetTransitions()) == 2 {
			if alt := statementsPrefix(ctx, input); alt != 0 {
				return alt
			}
		}
	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

func statementsPrefix(ctx antlr.ParserRuleContext, input antlr.TokenStream) int {
	switch input.LA(1) {
	case RustParserSEMI, RustParserKW_USE, RustParserKW_PUB, RustParserKW_STRUCT, RustParserKW_TRAIT, RustParserKW_ENUM, RustParserKW_IMPL, RustParserKW_MOD, RustParserKW_TYPE:
		return 1
	case RustParserNON_KEYWORD_IDENTIFIER, RustParserINTEGER_LITERAL, RustParserKW_TRUE, RustParserKW_FALSE:
		switch input.LA(2) {
		case RustParserRCURLYBRACE:
			return 2
		case RustParserSEMI:
			return 1
		}
	}
	// In a block the tail expression must reach the closing brace. A
	// semicolon at this level requires another statement, even for 'let'
	// (which also starts an expression in this grammar).
	switch input.LA(1) {
	case RustParserKW_LET, RustParserNON_KEYWORD_IDENTIFIER, RustParserKW_IF:
		if _, ok := ctx.GetParent().(*BlockExpressionContext); ok && hasStatementSemicolon(input) {
			return 1
		}
	}
	return 0
}

// Semicolons inside calls, arrays, blocks and macro token trees do not
// delimit this statement. Inspect a bounded slice of already-buffered tokens;
// an incomplete window, mismatched delimiter or outer '}' uses the ATN.
func hasStatementSemicolon(input antlr.TokenStream) bool {
	stream, ok := input.(*antlr.CommonTokenStream)
	if !ok {
		return false
	}
	start := stream.Index()
	tokens := stream.BorrowTokens()
	channel := tokens[start].GetChannel()
	var closing [24]int
	depth := 0
	for _, token := range tokens[start:min(start+96, len(tokens))] {
		if token.GetChannel() != channel {
			continue
		}
		switch kind := token.GetTokenType(); kind {
		case RustParserSEMI:
			if depth == 0 {
				return true
			}
		case RustParserLPAREN, RustParserLCURLYBRACE, RustParserLSQUAREBRACKET:
			if depth == len(closing) {
				return false
			}
			switch kind {
			case RustParserLPAREN:
				closing[depth] = RustParserRPAREN
			case RustParserLCURLYBRACE:
				closing[depth] = RustParserRCURLYBRACE
			case RustParserLSQUAREBRACKET:
				closing[depth] = RustParserRSQUAREBRACKET
			}
			depth++
		case RustParserRPAREN, RustParserRCURLYBRACE, RustParserRSQUAREBRACKET:
			if depth == 0 || closing[depth-1] != kind {
				return false
			}
			depth--
		}
	}
	return false
}
