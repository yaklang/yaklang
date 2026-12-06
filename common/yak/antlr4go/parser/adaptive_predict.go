package gol

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const (
	predictSimpleStmt uint8 = iota + 1
	predictTypeName
	predictSignature
	predictPrimary
	predictPrimarySuffix
	predictOperand
	predictArguments
	predictLabeledStmt
	predictStatement
	predictStatementWS
)

var predictionDispatch []uint8

func init() {
	GoParserInit()
	atn := GoParserParserStaticData.atn
	predictionDispatch = make([]uint8, len(atn.DecisionToState))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictSimpleStmt, GoParserRULE_simpleStmt, antlr.ATNStateBlockStart, 3, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictTypeName, GoParserRULE_typeName, antlr.ATNStateBlockStart, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictSignature, GoParserRULE_signature, antlr.ATNStateBlockStart, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictPrimary, GoParserRULE_primaryExpr, antlr.ATNStateBlockStart, 3, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictPrimarySuffix, GoParserRULE_primaryExpr, antlr.ATNStateStarLoopEntry, 2, 1, antlr4util.PredictionStartsWith(GoParserDOT))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictOperand, GoParserRULE_operand, antlr.ATNStateBlockStart, 3, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictArguments, GoParserRULE_arguments, antlr.ATNStateBlockStart, 2, 1, func(set *antlr.IntervalSet) bool {
		return antlr4util.PredictionHasToken(set, GoParserIDENTIFIER) && !antlr4util.PredictionHasToken(set, GoParserR_PAREN)
	})
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictLabeledStmt, GoParserRULE_labeledStmt, antlr.ATNStateBlockStart, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictStatement, GoParserRULE_statement, antlr.ATNStateBlockStart, 15, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictStatementWS, GoParserRULE_statementList, antlr.ATNStateStarLoopEntry, 2, 1, nil)
}

// SetFastPrediction enables bounded lookahead for SLL passes that cancel on error.
func (p *GoParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *GoParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	switch predictionDispatch[decision] {
	case predictStatement:
		if input.LA(1) == GoParserIDENTIFIER {
			if input.LA(2) == GoParserCOLON {
				return 2
			}
			return 3
		}
	case predictStatementWS:
		switch input.LA(1) {
		case GoParserEOS, GoParserCOMMENT, GoParserLINE_COMMENT:
		default:
			return 2
		}
	case predictLabeledStmt:
		// This decision follows IDENTIFIER, COLON and ws*.
		if input.LA(1) == GoParserFOR {
			return 1
		}
		return 2
	case predictSimpleStmt:
		if input.LA(1) == GoParserIDENTIFIER {
			switch input.LA(2) {
			case GoParserDECLARE_ASSIGN:
				return 2
			case GoParserASSIGN, GoParserPLUS_PLUS, GoParserMINUS_MINUS:
				return 3
			case GoParserL_PAREN, GoParserDOT:
				if endsWithPlainCall(input) {
					return 3
				}
			}
		}

	case predictTypeName:
		if input.LA(1) == GoParserIDENTIFIER {
			switch input.LA(2) {
			case GoParserDOT:
				if input.LA(3) == GoParserIDENTIFIER {
					if _, literal := ctx.GetParent().(*LiteralTypeContext); literal || parameterTypeName(ctx) {
						return 1
					}
				}
			case GoParserL_CURLY, GoParserCOMMA, GoParserR_PAREN, GoParserR_BRACKET, GoParserL_BRACKET, GoParserR_CURLY:
				return 2
			}
		}

	case predictSignature:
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

	case predictPrimary:
		switch input.LA(1) {
		case GoParserNIL_LIT, GoParserDECIMAL_LIT, GoParserBINARY_LIT, GoParserOCTAL_LIT, GoParserHEX_LIT, GoParserFLOAT_LIT, GoParserIMAGINARY_LIT, GoParserRAW_STRING_LIT, GoParserINTERPRETED_STRING_LIT, GoParserRAW_CHAR_LIT:
			return 1
		case GoParserIDENTIFIER:
			if brace, _ := namedLiteralBeforeBlock(ctx, input); brace != 0 {
				return 1
			}
			switch input.LA(2) {
			case GoParserCOMMA, GoParserR_PAREN, GoParserR_BRACKET, GoParserSEMI, GoParserASSIGN, GoParserEQUALS,
				GoParserNOT_EQUALS, GoParserPLUS, GoParserMINUS, GoParserSTAR, GoParserDIV, GoParserMOD,
				GoParserLOGICAL_AND, GoParserLOGICAL_OR, GoParserR_CURLY:
				return 1
			}
		}

	case predictPrimarySuffix:
		// Every recursive suffix starts with a dot, bracket or parenthesis.
		// A type-switch guard can reserve the dot for its own suffix.
		switch input.LA(1) {
		case GoParserL_PAREN:
			if callRequired(ctx) && p.Precpred(ctx, 1) {
				return 1
			}
		case GoParserDOT, GoParserL_BRACKET:
		default:
			return 2
		}

	case predictOperand:
		if input.LA(1) == GoParserIDENTIFIER {
			if brace, header := namedLiteralBeforeBlock(ctx, input); brace != 0 {
				if header == controlInitializer {
					// If and switch initializers must reach a separator
					// before their body can begin.
					return 1
				}
				if alt := namedOperandAlternative(input, brace, header); alt != 0 {
					return alt
				}
				// The frontend retries an undecided file in LL.
				panic(antlr.NewParseCancellationException())
			}
		}

	case predictArguments:
		switch input.LA(1) {
		case GoParserNIL_LIT, GoParserDECIMAL_LIT, GoParserBINARY_LIT, GoParserOCTAL_LIT, GoParserHEX_LIT,
			GoParserFLOAT_LIT, GoParserIMAGINARY_LIT, GoParserRAW_STRING_LIT, GoParserINTERPRETED_STRING_LIT,
			GoParserRAW_CHAR_LIT, GoParserPLUS, GoParserMINUS, GoParserEXCLAMATION, GoParserCARET, GoParserAMPERSAND:
			return 1
		}

	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

func endsWithPlainCall(input antlr.TokenStream) bool {
	i := 2
	if input.LA(i) == GoParserDOT && input.LA(3) == GoParserIDENTIFIER {
		i = 4
	}
	stream, ok := input.(*antlr.CommonTokenStream)
	if !ok || input.LA(i) != GoParserL_PAREN {
		return false
	}
	cursor := antlr4util.NewPredictionCursor(stream, input.LT(i))
	cursor.Next()
	if !cursor.SkipGroup(GoParserL_PAREN, GoParserR_PAREN, 512) {
		return false
	}
	switch cursor.Next() {
	case GoParserEOS, GoParserSEMI, GoParserR_CURLY:
		return true
	}
	return false
}

type controlHeader uint8

const (
	controlExpression controlHeader = iota
	controlInitializer
	controlForClause
)

// Locate the ambiguous brace only at the outer level of a control header.
func namedLiteralBeforeBlock(ctx antlr.ParserRuleContext, input antlr.TokenStream) (int, controlHeader) {
	i := 2
	if input.LA(i) == GoParserDOT && input.LA(i+1) == GoParserIDENTIFIER {
		i += 2
	}
	if input.LA(i) != GoParserL_CURLY {
		return 0, controlExpression
	}
	header := controlExpression
	for parent := ctx.GetParent(); parent != nil; parent = parent.GetParent() {
		switch parent.(type) {
		case *PrimaryExprContext, *ExpressionContext, *ExpressionListContext, *ExprSimpleStmtContext,
			*RangeClauseContext, *ShortVarDeclContext, *SendStmtContext:
		case *SimpleStmtContext:
			header = controlInitializer
		case *ForClauseContext:
			header = controlForClause
		case *IfStmtContext, *ExprSwitchStmtContext, *ForStmtContext:
			return i, header
		default:
			return 0, controlExpression
		}
	}
	return 0, controlExpression
}

func namedOperandAlternative(input antlr.TokenStream, brace int, header controlHeader) int {
	stream, ok := input.(*antlr.CommonTokenStream)
	if !ok {
		return 0
	}
	cursor := antlr4util.NewPredictionCursor(stream, input.LT(brace))
	cursor.Next()
	const limit = 4096
	braces, parens, brackets := 1, 0, 0
	for i := 0; i < limit; i++ {
		token := cursor.Next()
		if braces == 1 && parens == 0 && brackets == 0 {
			switch token {
			case GoParserRETURN, GoParserBREAK, GoParserCONTINUE, GoParserGOTO, GoParserFALLTHROUGH,
				GoParserDEFER, GoParserGO, GoParserIF, GoParserFOR, GoParserSWITCH, GoParserSELECT,
				GoParserCASE, GoParserDEFAULT, GoParserVAR, GoParserCONST, GoParserTYPE,
				GoParserDECLARE_ASSIGN, GoParserASSIGN:
				// A top-level statement token cannot be a literal element.
				return 2
			}
		}
		switch token {
		case GoParserL_CURLY:
			braces++
		case GoParserR_CURLY:
			braces--
			if braces == 0 {
				return namedOperandAfterBrace(&cursor, limit-i, header)
			}
		case GoParserL_PAREN:
			parens++
		case GoParserR_PAREN:
			parens--
		case GoParserL_BRACKET:
			brackets++
		case GoParserR_BRACKET:
			brackets--
		case antlr.TokenEOF:
			return 0
		}
	}
	return 0
}

func namedOperandAfterBrace(cursor *antlr4util.PredictionCursor, limit int, header controlHeader) int {
	token := cursor.Next()
	switch token {
	case GoParserDOT, GoParserL_BRACKET, GoParserL_PAREN, GoParserL_CURLY,
		GoParserEQUALS, GoParserNOT_EQUALS, GoParserLESS, GoParserLESS_OR_EQUALS, GoParserGREATER, GoParserGREATER_OR_EQUALS,
		GoParserLOGICAL_AND, GoParserLOGICAL_OR, GoParserPLUS, GoParserMINUS, GoParserSTAR, GoParserDIV, GoParserMOD,
		GoParserOR, GoParserCARET, GoParserLSHIFT, GoParserRSHIFT, GoParserAMPERSAND, GoParserBIT_CLEAR,
		GoParserCOMMA, GoParserDECLARE_ASSIGN, GoParserASSIGN, GoParserRECEIVE, GoParserPLUS_PLUS, GoParserMINUS_MINUS:
		return 1
	case GoParserSEMI, GoParserEOS:
		for i := 0; i < limit; i++ {
			switch cursor.Next() {
			case GoParserEOS, GoParserSEMI:
				continue
			case GoParserL_CURLY:
				return 0
			case GoParserR_CURLY, GoParserELSE, GoParserIF, GoParserFOR, GoParserSWITCH,
				GoParserRETURN, GoParserCASE, GoParserDEFAULT, GoParserVAR, GoParserCONST, GoParserTYPE,
				GoParserGO, GoParserDEFER, GoParserBREAK, GoParserCONTINUE, GoParserGOTO, GoParserSELECT,
				antlr.TokenEOF:
				return 2
			default:
				if header == controlForClause {
					return 0
				}
				return 2
			}
		}
		return 0
	}
	if header == controlForClause && token != GoParserR_CURLY && token != antlr.TokenEOF {
		return 0
	}
	return 2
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
