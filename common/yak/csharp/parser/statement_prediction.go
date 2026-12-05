package csharpparser

import "github.com/yaklang/antlr/v4"

const (
	blockStatementListDecision = 193
	statementListLoopDecision  = 194
)

func (p *CSharpParser) predictBlockStatements() int {
	input := p.GetTokenStream()
	if alt := p.statementListPrefix(input, false); alt != 0 {
		return alt
	}
	return p.GetInterpreter().AdaptivePredict(p.BaseParser, input, blockStatementListDecision, p.GetParserRuleContext())
}

func (p *CSharpParser) predictStatementListContinuation() int {
	input := p.GetTokenStream()
	ctx := p.GetParserRuleContext()
	switch ctx.GetParent().(type) {
	case *BlockContext:
		if alt := p.statementListPrefix(input, false); alt != 0 {
			return alt
		}
	case *Switch_sectionContext:
		if alt := p.statementListPrefix(input, true); alt != 0 {
			return alt
		}
	}
	return p.GetInterpreter().AdaptivePredict(p.BaseParser, input, statementListLoopDecision, ctx)
}

func (p *CSharpParser) statementListPrefix(input antlr.TokenStream, inSwitch bool) int {
	switch p.GetInterpreter().GetPredictionMode() {
	case antlr.PredictionModeSLL, antlr.PredictionModeLL:
	default:
		return 0
	}
	token := input.LA(1)
	if token == CSharpParserTK_RBRACE || (inSwitch &&
		(token == CSharpParserKW_CASE || (token == CSharpParserDEFAULT && input.LA(2) == CSharpParserTK_COLON))) {
		return 2
	}
	// The block and switch-section follow tokens above are disjoint from
	// statement starts (default: is a switch label, default(T) is an
	// expression). Use the loop's generated FIRST set so it stays in sync
	// with contextual keywords. A using declaration has an ambiguous optional
	// statement list and continues to use the full ATN decision.
	atn := p.GetATN()
	for _, interval := range atn.NextTokensNoContext(atn.DecisionToState[statementListLoopDecision]).GetIntervals() {
		if token > 0 && interval.Contains(token) {
			return 1
		}
	}
	return 0
}
