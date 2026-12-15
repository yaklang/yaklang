package csharpparser

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const (
	predictBlock uint8 = iota + 1
	predictStatementList
	predictElse
	predictTry
	predictResource
	predictPrimary
	predictPrimaryContinuation
	predictStatementExpression
	predictFileMembers
)

var predictionDispatch []uint8
var statementStarts *antlr.IntervalSet
var fileMemberStarts *antlr.IntervalSet

func init() {
	CSharpParserInit()
	atn := CSharpParserParserStaticData.atn
	predictionDispatch = make([]uint8, len(atn.DecisionToState))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictBlock, CSharpParserRULE_block, antlr.ATNStateBlockStart, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictStatementList, CSharpParserRULE_statement_list, antlr.ATNStatePlusLoopBack, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictElse, CSharpParserRULE_if_statement, antlr.ATNStateBlockStart, 2, 1, antlr4util.PredictionStartsWith(CSharpParserKW_ELSE))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictTry, CSharpParserRULE_try_statement, antlr.ATNStateBlockStart, 2, 1, antlr4util.PredictionStartsWith(CSharpParserKW_TRY))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictResource, CSharpParserRULE_resource_acquisition, antlr.ATNStateBlockStart, 2, 1, nil)
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictPrimary, CSharpParserRULE_primary_expression, antlr.ATNStateBlockStart, 25, 1, nil)
	// The two dependent-access loops and the outer suffix loop share the
	// same safe exits. Each loop's second alternative exits.
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictPrimaryContinuation, CSharpParserRULE_primary_expression, antlr.ATNStateStarLoopEntry, 2, 3, antlr4util.PredictionStartsWith(CSharpParserTK_DOT))
	antlr4util.BindPredictionDecisions(predictionDispatch, atn, predictStatementExpression, CSharpParserRULE_statement_expression, antlr.ATNStateBlockStart, 9, 1, nil)
	// The final repetition in the file-scoped namespace form follows
	// extern aliases and using directives.
	members := antlr4util.BindPredictionDecisionAt(predictionDispatch, atn, predictFileMembers, CSharpParserRULE_namespace_declaration, antlr.ATNStateStarLoopEntry, 2, 3, 2, nil)
	fileMemberStarts = atn.NextTokensNoContext(members)
	for i, code := range predictionDispatch {
		if code == predictStatementList {
			statementStarts = atn.NextTokensNoContext(atn.DecisionToState[i])
		}
	}
}

type statementPredictionTestHook struct {
	blockFastPathHits, stmtListFastPathHits int
}

func (p *CSharpParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *CSharpParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	// A top-level file-scoped namespace owns the remaining type
	// declarations. The enclosing compilation unit also accepts members.
	// Letting LL try both loops at every declaration can repeatedly parse
	// the entire suffix. Never shortcut a nested namespace or recovery on
	// an unexpected token.
	if !p.disableFastPrediction && predictionDispatch[decision] == predictFileMembers {
		if member, ok := ctx.GetParent().(*Namespace_member_declarationContext); ok {
			if _, top := member.GetParent().(*Compilation_unitContext); top {
				token := input.LA(1)
				if token == antlr.TokenEOF {
					return 2
				}
				if token > 0 && token != CSharpParserKW_NAMESPACE && antlr4util.PredictionHasToken(fileMemberStarts, token) {
					return 1
				}
			}
		}
	}
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	switch predictionDispatch[decision] {
	case predictBlock:
		if alt := statementListPrefix(input, false); alt != 0 {
			if hook := p.statementPredictionTest; hook != nil {
				hook.blockFastPathHits++
			}
			return alt
		}
	case predictStatementList:
		var alt int
		switch ctx.GetParent().(type) {
		case *BlockContext:
			alt = statementListPrefix(input, false)
		case *Switch_sectionContext:
			alt = statementListPrefix(input, true)
		}
		if alt != 0 {
			if hook := p.statementPredictionTest; hook != nil {
				hook.stmtListFastPathHits++
			}
			return alt
		}
	case predictElse:
		if input.LA(1) == CSharpParserKW_ELSE {
			return 1
		}
		return 2
	case predictTry:
		if alt := tryAlternative(input); alt != 0 {
			return alt
		}
	case predictResource:
		if alt := resourceAlternative(input); alt != 0 {
			return alt
		}
	case predictPrimary:
		switch input.LA(1) {
		case CSharpParserTK_LPAREN:
			if unambiguousParentheses(input) {
				return 5 // parenthesized_expression
			}
		case CSharpParserInteger_Literal, CSharpParserReal_Literal, CSharpParserCharacter_Literal,
			CSharpParserString_Literal, CSharpParserTRUE, CSharpParserFALSE, CSharpParserNULL:
			return 1
		case CSharpParserInterpolated_Regular_String_Start, CSharpParserInterpolated_Verbatim_String_Start:
			return 2
		case CSharpParserSimple_Identifier:
			switch input.LA(2) {
			case CSharpParserTK_COLON_COLON, CSharpParserTK_LT:
				// An alias qualifier or type argument list needs the ATN.
			default:
				return 3
			}
		}
	case predictPrimaryContinuation:
		// Leave all suffix starts to the ATN, including pointer access
		// and the null-forgiving operator.
		switch input.LA(1) {
		case CSharpParserTK_DOT, CSharpParserTK_LPAREN, CSharpParserTK_LBRACK, CSharpParserTK_QMARK,
			CSharpParserTK_PLUS_PLUS, CSharpParserTK_MINUS_MINUS, CSharpParserTK_NOT, CSharpParserTK_MINUS_GT:
		default:
			return 2
		}
	case predictStatementExpression:
		if input.LA(1) == CSharpParserSimple_Identifier {
			switch input.LA(2) {
			case CSharpParserTK_EQ, CSharpParserTK_PLUS_EQ, CSharpParserTK_MINUS_EQ,
				CSharpParserTK_MUL_EQ, CSharpParserTK_DIV_EQ, CSharpParserTK_PCT_EQ,
				CSharpParserTK_AND_EQ, CSharpParserTK_OR_EQ, CSharpParserTK_XOR_EQ,
				CSharpParserTK_LT_LT_EQ, CSharpParserTK_QMARK_QMARK_EQ:
				return 4
			}
		}
	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

// With '(' as the first token a primary is either a tuple or a grouped
// expression. A tuple requires a comma outside nested parentheses. A comma
// may also belong to a generic type, so leave every ambiguous case to the
// ATN. Limit lookahead to already buffered tokens and bound the work on
// deeply nested expressions.
func unambiguousParentheses(input antlr.TokenStream) bool {
	start := input.Index()
	if start < 0 {
		return false
	}
	depth := 1
	end := min(input.Size(), start+8192)
	for i := start + 1; i < end; i++ {
		token := input.Get(i)
		if token.GetChannel() != antlr.TokenDefaultChannel {
			continue
		}
		switch token.GetTokenType() {
		case CSharpParserTK_LPAREN:
			depth++
		case CSharpParserTK_RPAREN:
			depth--
			if depth == 0 {
				return true
			}
		case CSharpParserTK_COMMA:
			if depth == 1 {
				return false
			}
		}
	}
	return false
}

func statementListPrefix(input antlr.TokenStream, inSwitch bool) int {
	token := input.LA(1)
	if token == CSharpParserTK_RBRACE || (inSwitch &&
		(token == CSharpParserKW_CASE || (token == CSharpParserDEFAULT && input.LA(2) == CSharpParserTK_COLON))) {
		return 2
	}
	// A using declaration has its own optional statement list.
	if token > 0 && antlr4util.PredictionHasToken(statementStarts, token) {
		return 1
	}
	return 0
}

func resourceAlternative(input antlr.TokenStream) int {
	switch input.LA(1) {
	case CSharpParserSimple_Identifier:
		if input.LA(2) == CSharpParserTK_RPAREN {
			return 2
		}
		fallthrough
	case CSharpParserKW_VAR, CSharpParserKW_BOOL, CSharpParserKW_BYTE, CSharpParserKW_SBYTE,
		CSharpParserKW_CHAR, CSharpParserKW_DECIMAL, CSharpParserKW_DOUBLE, CSharpParserKW_FLOAT,
		CSharpParserKW_INT, CSharpParserKW_UINT, CSharpParserKW_LONG, CSharpParserKW_ULONG,
		CSharpParserKW_SHORT, CSharpParserKW_USHORT, CSharpParserKW_OBJECT, CSharpParserKW_STRING:
		if input.LA(2) == CSharpParserSimple_Identifier && input.LA(3) == CSharpParserTK_EQ {
			return 1
		}
	}
	return 0
}

func tryAlternative(input antlr.TokenStream) int {
	stream, ok := input.(*antlr.CommonTokenStream)
	if !ok || input.LA(2) != CSharpParserTK_LBRACE {
		return 0
	}
	cursor := antlr4util.NewPredictionCursor(stream, input.LT(2))
	cursor.Next()
	remaining := 8192
	if !skipTryGroup(&cursor, CSharpParserTK_LBRACE, CSharpParserTK_RBRACE, &remaining) {
		return 0
	}
	token := cursor.Next()
	hadCatch := false
	for token == CSharpParserKW_CATCH {
		hadCatch = true
		token = cursor.Next()
		if token == CSharpParserTK_LPAREN {
			if !skipTryGroup(&cursor, CSharpParserTK_LPAREN, CSharpParserTK_RPAREN, &remaining) {
				return 0
			}
			token = cursor.Next()
		}
		if token == CSharpParserKW_WHEN {
			if cursor.Next() != CSharpParserTK_LPAREN || !skipTryGroup(&cursor, CSharpParserTK_LPAREN, CSharpParserTK_RPAREN, &remaining) {
				return 0
			}
			token = cursor.Next()
		}
		if token != CSharpParserTK_LBRACE || !skipTryGroup(&cursor, CSharpParserTK_LBRACE, CSharpParserTK_RBRACE, &remaining) {
			return 0
		}
		token = cursor.Next()
	}
	if token == CSharpParserKW_FINALLY {
		return 2
	}
	if hadCatch {
		return 1
	}
	return 0
}

// skipTryGroup is called immediately after reading the group's opening token.
func skipTryGroup(cursor *antlr4util.PredictionCursor, open, close int, remaining *int) bool {
	for depth := 1; *remaining > 0; {
		*remaining--
		switch cursor.Next() {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return true
			}
		case antlr.TokenEOF:
			return false
		}
	}
	return false
}
