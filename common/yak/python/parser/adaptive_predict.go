package pythonparser

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const (
	predictRoot uint8 = iota + 1
	predictTuple
	predictStatement
	predictCompound
	predictSmall
	predictAtom
	predictExpression
	predictWalrus
	predictConditional
	predictTrailer
)

var predictionDispatch []uint8

func init() {
	PythonParserInit()
	atn := PythonParserParserStaticData.atn
	predictionDispatch = make([]uint8, len(atn.DecisionToState))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictRoot, PythonParserRULE_root, antlr.ATNStateBlockStart, 4, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictTuple, PythonParserRULE_testlist_star_expr, antlr.ATNStateBlockStart, 2, 2, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictStatement, PythonParserRULE_stmt, antlr.ATNStateBlockStart, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictCompound, PythonParserRULE_compound_stmt, antlr.ATNStateBlockStart, 7, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictSmall, PythonParserRULE_small_stmt, antlr.ATNStateBlockStart, 16, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictAtom, PythonParserRULE_atom, antlr.ATNStateBlockStart, 11, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictExpression, PythonParserRULE_expr, antlr.ATNStateBlockStart, 2, 2, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictWalrus, PythonParserRULE_test, antlr.ATNStateBlockStart, 2, 1, antlr4util.PredictionStartsWith(PythonParserCOLON_ASSIGN))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictConditional, PythonParserRULE_test, antlr.ATNStateBlockStart, 2, 1, func(set *antlr.IntervalSet) bool {
		return antlr4util.PredictionHasToken(set, PythonParserIF) && !antlr4util.PredictionHasToken(set, PythonParserCOLON_ASSIGN)
	})
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictTrailer, PythonParserRULE_expr, antlr.ATNStateStarLoopEntry, 2, 1, antlr4util.PredictionStartsWith(PythonParserDOT))
}

// SetFastPrediction permits differential testing against the original ATN.
// Recovering strategies, LL and exact ambiguity diagnostics retain the ATN.
func (p *PythonParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

// AdaptivePredict avoids exploring complete expressions and suites when their
// first tokens already distinguish the alternatives. Most lookahead is at most
// two visible tokens; root/tuple boundaries use a bounded scanner. Neither path
// seeks/consumes or has a source-dependent cache. Rule, state kind and
// alternative-count guards keep unrelated decisions on the ATN.
func (p *PythonParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	switch predictionDispatch[decision] {
	case predictRoot:
		if alt := rootPrefix(input); alt != 0 {
			return alt
		}
	case predictTuple:
		if alt := tuplePrefix(input); alt != 0 {
			return alt
		}
	case predictStatement:
		if compoundPrefix(input) != 0 {
			return 2
		}
		if smallPrefix(input.LA(1)) != 0 {
			return 1
		}
	case predictCompound:
		if alt := compoundPrefix(input); alt != 0 {
			return alt
		}
	case predictSmall:
		if alt := smallPrefix(input.LA(1)); alt != 0 {
			return alt
		}
	case predictAtom:
		if alt := atomPrefix(input.LA(1)); alt != 0 {
			return alt
		}
	case predictExpression:
		switch input.LA(1) {
		case PythonParserADD, PythonParserNOT_OP:
			return 2
		case PythonParserAWAIT:
			return 1
		default:
			if atomPrefix(input.LA(1)) != 0 {
				return 1
			}
		}
	case predictWalrus:
		if input.LA(1) != PythonParserCOLON_ASSIGN {
			return 2
		}
	case predictConditional:
		// IF also starts a comprehension filter.
		if input.LA(1) != PythonParserIF {
			return 2
		}
	case predictTrailer:
		switch input.LA(1) {
		case PythonParserDOT, PythonParserOPEN_PAREN, PythonParserOPEN_BRACKET:
			return 1
		default:
			return 2
		}
	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

func compoundPrefix(input antlr.TokenStream) int {
	switch input.LA(1) {
	case PythonParserIF:
		return 1
	case PythonParserWHILE:
		return 2
	case PythonParserFOR:
		return 3
	case PythonParserTRY:
		return 4
	case PythonParserWITH:
		return 5
	case PythonParserCLASS, PythonParserDEF, PythonParserAT:
		return 7
	case PythonParserASYNC:
		switch input.LA(2) {
		case PythonParserFOR:
			return 3
		case PythonParserWITH:
			return 5
		case PythonParserDEF:
			return 7
		}
	}
	// NAME includes match; its semantic predicate and ordinary expressions
	// must be considered together by the ATN.
	return 0
}

func smallPrefix(token int) int {
	switch token {
	case PythonParserDEL:
		return 4
	case PythonParserPASS:
		return 5
	case PythonParserBREAK:
		return 6
	case PythonParserCONTINUE:
		return 7
	case PythonParserRETURN:
		return 8
	case PythonParserRAISE:
		return 9
	case PythonParserYIELD:
		return 10
	case PythonParserIMPORT:
		return 11
	case PythonParserFROM:
		return 12
	case PythonParserGLOBAL:
		return 13
	case PythonParserASSERT:
		return 15
	case PythonParserNAME, PythonParserPRINT, PythonParserEXEC, PythonParserNONLOCAL:
		// type aliases and Python 2/3 predicates overlap these prefixes.
		return 0
	case PythonParserLAMBDA, PythonParserNOT, PythonParserAWAIT,
		PythonParserADD, PythonParserMINUS, PythonParserNOT_OP, PythonParserSTAR:
		return 2
	default:
		if atomPrefix(token) != 0 {
			return 2
		}
	}
	return 0
}

func atomPrefix(token int) int {
	switch token {
	case PythonParserOPEN_PAREN:
		return 1
	case PythonParserOPEN_BRACKET:
		return 2
	case PythonParserOPEN_BRACE:
		return 3
	case PythonParserREVERSE_QUOTE:
		return 4
	case PythonParserELLIPSIS:
		return 5
	case PythonParserNAME, PythonParserTRUE, PythonParserFALSE, PythonParserPRINT, PythonParserEXEC:
		// name precedes the overlapping PRINT and EXEC alternatives.
		return 6
	case PythonParserDECIMAL_INTEGER, PythonParserOCT_INTEGER, PythonParserHEX_INTEGER,
		PythonParserBIN_INTEGER, PythonParserIMAG_NUMBER, PythonParserFLOAT_NUMBER:
		return 9
	case PythonParserNONE:
		return 10
	case PythonParserSTRING:
		return 11
	}
	// MINUS number overlaps unary minus in expr; do not resolve it here.
	return 0
}
