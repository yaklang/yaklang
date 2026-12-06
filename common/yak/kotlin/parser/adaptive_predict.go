package kotlinparser

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const (
	predictClassBody uint8 = iota + 1
	predictFunctionBody
	predictObjectBody
	predictPostfix
	predictPostfixLoop
	predictPrimary
	predictUnescapedAnnotation
	predictAnnotationNL
	predictControlBody
	predictCallSuffix
	predictStatement
	predictPropertyAccessors
	predictPropertyReceiver
	predictPropertyAccessorNL
	predictSetter
	predictModifiersLoop
)

var predictionDispatch [515]uint8
var identifierStarts, accessorStarts, statementStarts, modifierStarts *antlr.IntervalSet

const contextPrediction = -1

func init() {
	KotlinParserInit()
	atn := KotlinParserParserStaticData.atn
	if len(atn.DecisionToState) != len(predictionDispatch) {
		panic("Kotlin prediction dispatch needs regeneration")
	}
	bind := func(code uint8, rule, kind, alts int, match func(*antlr.IntervalSet) bool) {
		antlr4util.BindPredictionDecisions(predictionDispatch[:], atn, code, rule, kind, alts, 1, match)
	}
	bind(predictClassBody, KotlinParserRULE_classDeclaration, antlr.ATNStateBlockStart, 3, nil)
	bind(predictFunctionBody, KotlinParserRULE_functionDeclaration, antlr.ATNStateBlockStart, 2, func(set *antlr.IntervalSet) bool {
		return antlr4util.PredictionHasToken(set, KotlinParserASSIGNMENT) && !antlr4util.PredictionHasToken(set, KotlinParserWHERE)
	})
	bind(predictObjectBody, KotlinParserRULE_objectDeclaration, antlr.ATNStateBlockStart, 2, func(set *antlr.IntervalSet) bool {
		return antlr4util.PredictionHasToken(set, KotlinParserLCURL) && !antlr4util.PredictionHasToken(set, KotlinParserCOLON)
	})
	bind(predictPostfix, KotlinParserRULE_postfixUnaryExpression, antlr.ATNStateBlockStart, 2, nil)
	bind(predictPostfixLoop, KotlinParserRULE_postfixUnaryExpression, antlr.ATNStatePlusLoopBack, 2, nil)
	bind(predictPrimary, KotlinParserRULE_primaryExpression, antlr.ATNStateBlockStart, 14, nil)
	bind(predictUnescapedAnnotation, KotlinParserRULE_unescapedAnnotation, antlr.ATNStateBlockStart, 2, nil)
	bind(predictAnnotationNL, KotlinParserRULE_annotation, antlr.ATNStateStarLoopEntry, 2, nil)
	bind(predictControlBody, KotlinParserRULE_controlStructureBody, antlr.ATNStateBlockStart, 2, nil)
	bindKotlinBlock(atn, predictCallSuffix, KotlinParserRULE_callSuffix, 1, 2, func(set *antlr.IntervalSet) bool {
		return antlr4util.PredictionHasToken(set, KotlinParserLCURL) && antlr4util.PredictionHasToken(set, KotlinParserLANGLE)
	})
	bind(predictStatement, KotlinParserRULE_statement, antlr.ATNStateBlockStart, 4, nil)
	bindKotlinBlock(atn, predictSetter, KotlinParserRULE_setter, 2, 3, antlr4util.PredictionStartsWith(KotlinParserSETTER))
	bind(predictModifiersLoop, KotlinParserRULE_modifiers, antlr.ATNStatePlusLoopBack, 2, nil)
	bindKotlinBlock(atn, predictPropertyReceiver, KotlinParserRULE_propertyDeclaration, 2, 15, nil)
	accessorStarts = bindKotlinBlock(atn, predictPropertyAccessors, KotlinParserRULE_propertyDeclaration, 14, 15, nil)
	bind(predictPropertyAccessorNL, KotlinParserRULE_propertyDeclaration, antlr.ATNStateStarLoopEntry, 2, antlr4util.PredictionStartsWith(antlr.TokenEpsilon))
	for i, code := range predictionDispatch {
		switch code {
		case predictUnescapedAnnotation:
			// Both alternatives start with a userType, whose first
			// token is a simpleIdentifier.
			identifierStarts = atn.NextTokensNoContext(atn.DecisionToState[i])
		case predictStatement:
			statementStarts = atn.NextTokensNoContext(atn.DecisionToState[i])
		case predictModifiersLoop:
			modifierStarts = atn.NextTokensNoContext(atn.DecisionToState[i])
		}
	}
	if identifierStarts == nil {
		panic("Kotlin simpleIdentifier prediction lookahead is missing")
	}
}

// Use the grammar order within the rule when several decisions share a
// state shape and first set.
func bindKotlinBlock(atn *antlr.ATN, code uint8, rule, ordinal, count int, match func(*antlr.IntervalSet) bool) *antlr.IntervalSet {
	state := antlr4util.BindPredictionDecisionAt(predictionDispatch[:], atn, code, rule, antlr.ATNStateBlockStart, 2, count, ordinal, match)
	return atn.NextTokensNoContext(state)
}

// SetFastPrediction enables bounded lookahead at selected grammar decisions.
func (p *KotlinParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *KotlinParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if !p.disableFastPrediction && interpreter.GetPredictionMode() == antlr.PredictionModeSLL && ok && strategy.BailsOnSyntaxError() {
		switch alt := sllAlternative(predictionDispatch[decision], ctx, input); alt {
		case contextPrediction:
			return antlr4util.PredictInContext(base, input, decision, ctx)
		case 0:
		default:
			return alt
		}
	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

func sllAlternative(code uint8, ctx antlr.ParserRuleContext, input antlr.TokenStream) int {
	switch code {
	case predictClassBody:
		return classBodyAlternative(ctx, input)
	case predictFunctionBody, predictObjectBody:
		if !inDeclarationList(ctx) {
			return 0
		}
		if i := skipNewlines(input, 1); i != 0 {
			switch input.LA(i) {
			case KotlinParserASSIGNMENT:
				if code == predictFunctionBody {
					return 1
				}
			case KotlinParserLCURL:
				return 1
			}
		}
	case predictPostfix:
		if jumpWithOperand(input) {
			if _, ok := ctx.GetParent().(*PrefixUnaryExpressionContext); ok {
				return 1
			}
		}
		if i := primaryEnd(input); i != 0 {
			switch postfixContinuation(ctx, input, i) {
			case contextPrediction:
				return contextPrediction
			case 1:
				if input.LA(1) == KotlinParserIF {
					// A suffix can belong to the final branch instead.
					return 0
				}
				return 2
			case 2:
				return 1
			}
		}
	case predictPostfixLoop:
		return postfixContinuation(ctx, input, 1)
	case predictPrimary:
		if end := callableReferenceEnd(input); end != 0 {
			// A reference alone uses the callableReference primary. When
			// another suffix follows, primary and navigation can overlap.
			if parent, ok := ctx.GetParent().(*PostfixUnaryExpressionContext); ok && postfixContinuation(parent, input, end) == 2 {
				return 5
			}
		}
	case predictUnescapedAnnotation:
		if i := userTypeEnd(input); i != 0 {
			if input.LA(i) == KotlinParserLPAREN {
				return 1
			}
			return 2
		}
	case predictAnnotationNL:
		if input.LA(1) != KotlinParserNL {
			return 2
		}
		switch ctx.GetParent().(type) {
		case *ModifiersContext, *StatementContext:
			return 1
		}
	case predictPropertyAccessorNL:
		if input.LA(1) != KotlinParserNL {
			return 2
		}
		if inDeclarationList(ctx) {
			return 1
		}
		if input.LA(2) == KotlinParserNL {
			// The greedy loop can take this newline and leave the
			// next one as a statement separator.
			return 1
		}
		if decl, ok := ctx.GetParent().(*DeclarationContext); ok {
			if stmt, ok := decl.GetParent().(*StatementContext); ok {
				switch stmt.GetParent().(type) {
				case *ScriptContext:
					if i := modifierPrefixEnd(input, 2); i != 0 && !accessorKeyword(input.LA(i)) {
						return 2
					}
				case *StatementsContext:
					token := input.LA(2)
					if token == KotlinParserRCURL {
						return 1
					}
					if antlr4util.PredictionHasToken(statementStarts, token) {
						if i := modifierPrefixEnd(input, 2); i != 0 && !accessorKeyword(input.LA(i)) {
							return 2
						}
					}
				}
			}
		}
	case predictSetter:
		if input.LA(1) == KotlinParserSETTER && input.LA(2) == KotlinParserLPAREN {
			return 2
		}
	case predictModifiersLoop:
		if _, ok := ctx.GetParent().(*FunctionDeclarationContext); ok && input.LA(1) == KotlinParserFUN {
			if i := skipNewlines(input, 2); i != 0 && kotlinIdentifier(input.LA(i)) {
				return 2
			}
		}
	case predictControlBody:
		if input.LA(1) != KotlinParserLCURL {
			return 2
		}
		if i := balancedGroupEnd(input, 1, KotlinParserRCURL, 1024, true); i != 0 && blockEndsHere(input, i) {
			return 1
		} else if i != 0 {
			if _, ok := ctx.GetParent().(*DoWhileStatementContext); ok {
				if next := skipNewlines(input, i); next != 0 && input.LA(next) == KotlinParserWHILE {
					return 1
				}
			}
		}
	case predictCallSuffix:
		return callSuffixAlternative(ctx, input)
	case predictStatement:
		return statementAlternative(input)
	case predictPropertyAccessors:
		if token := input.LA(1); token > 0 && !antlr4util.PredictionHasToken(accessorStarts, token) {
			return 1
		}
	case predictPropertyReceiver:
		if i := skipNewlines(input, 1); i != 0 && kotlinIdentifier(input.LA(i)) {
			if j := skipNewlines(input, i+1); j != 0 {
				switch input.LA(j) {
				case KotlinParserCOLON, KotlinParserASSIGNMENT, KotlinParserBY, KotlinParserSEMICOLON,
					KotlinParserRCURL, antlr.TokenEOF:
					return 2
				}
			}
		}
	}
	return 0
}

func kotlinIdentifier(token int) bool {
	return antlr4util.PredictionHasToken(identifierStarts, token)
}

func declarationKeyword(token int) bool {
	switch token {
	case KotlinParserVAL, KotlinParserVAR, KotlinParserCLASS, KotlinParserINTERFACE, KotlinParserTYPE_ALIAS:
		return true
	}
	return false
}

func statementAlternative(input antlr.TokenStream) int {
	first := input.LA(1)
	if declarationKeyword(first) {
		return 1
	}
	switch first {
	case KotlinParserFOR, KotlinParserWHILE, KotlinParserDO:
		return 3
	case KotlinParserOBJECT:
		if i := skipNewlines(input, 2); i != 0 && kotlinIdentifier(input.LA(i)) {
			return 1
		}
	case KotlinParserFUN:
		if i := skipNewlines(input, 2); i != 0 && kotlinIdentifier(input.LA(i)) {
			if j := skipNewlines(input, i+1); j != 0 && input.LA(j) == KotlinParserLPAREN {
				return 1
			}
		}
		// Receiver types can precede both named and anonymous functions.
		return 0
	case KotlinParserIF:
		if simpleAssignmentBranch(input) {
			return 4
		}
	default:
		if antlr4util.PredictionHasToken(modifierStarts, first) {
			i := modifierPrefixEnd(input, 1)
			if i == 0 {
				return 0
			}
			if declarationKeyword(input.LA(i)) {
				return 1
			}
			if token := input.LA(i); token == KotlinParserFUN || token == KotlinParserOBJECT {
				return 0
			}
		}
	}
	if assignablePrefix(input) {
		return 2
	}
	for i, steps := 1, 0; i <= 2048 && steps < 128; i, steps = i+1, steps+1 {
		switch token := input.LA(i); token {
		case KotlinParserASSIGNMENT, KotlinParserADD_ASSIGNMENT, KotlinParserSUB_ASSIGNMENT,
			KotlinParserMULT_ASSIGNMENT, KotlinParserDIV_ASSIGNMENT, KotlinParserMOD_ASSIGNMENT:
			// A nested control-structure body can own this operator.
			return 0
		case KotlinParserSEMICOLON, KotlinParserRCURL, KotlinParserRPAREN, KotlinParserRSQUARE,
			KotlinParserCOMMA, KotlinParserELSE, antlr.TokenEOF:
			return 4
		case KotlinParserNL:
			j := skipNewlines(input, i)
			if j == 0 {
				return 0
			}
			next := input.LA(j)
			switch next {
			case KotlinParserDOT, KotlinParserQUEST_NO_WS, KotlinParserCOLONCOLON:
			default:
				if !annotatedLambdaStarts(next) {
					return 4
				}
			}
			i = j - 1
		default:
			if close := kotlinGroupClose(token); close != 0 {
				end := balancedGroupEnd(input, i, close, 1024, false)
				if end == 0 {
					return 0
				}
				i = end - 1
			}
		}
	}
	return 0
}

func simpleAssignmentBranch(input antlr.TokenStream) bool {
	condition := skipNewlines(input, 2)
	if condition == 0 || input.LA(condition) != KotlinParserLPAREN {
		return false
	}
	branch := skipGroupAndNewlines(input, condition, KotlinParserRPAREN)
	// A bare name immediately before '=' belongs to the if branch. It
	// cannot produce an assignable suffix on the if expression itself.
	return branch != 0 && kotlinIdentifier(input.LA(branch)) && input.LA(branch+1) == KotlinParserASSIGNMENT
}

// Recognize a simple name or a postfix chain whose last suffix is assignable.
// This also covers a parenthesized expression used as the receiver.
func assignablePrefix(input antlr.TokenStream) bool {
	first := input.LA(1)
	if !kotlinIdentifier(first) && first != KotlinParserTHIS && first != KotlinParserTHIS_AT &&
		first != KotlinParserSUPER && first != KotlinParserSUPER_AT && first != KotlinParserLPAREN {
		return false
	}
	i := primaryEnd(input)
	if i == 0 {
		return false
	}
	assignable := kotlinIdentifier(first) && i == 2
	for i <= 64 {
		j := skipNewlines(input, i)
		if j == 0 {
			break
		}
		switch token := input.LA(j); token {
		case KotlinParserASSIGNMENT, KotlinParserADD_ASSIGNMENT, KotlinParserSUB_ASSIGNMENT,
			KotlinParserMULT_ASSIGNMENT, KotlinParserDIV_ASSIGNMENT, KotlinParserMOD_ASSIGNMENT:
			return i == j && assignable
		case KotlinParserDOT, KotlinParserQUEST_NO_WS:
			if token == KotlinParserQUEST_NO_WS {
				j++
				if input.LA(j) != KotlinParserDOT {
					return false
				}
			}
			name := skipNewlines(input, j+1)
			if name == 0 || !kotlinIdentifier(input.LA(name)) {
				return false
			}
			i, assignable = name+1, true
		case KotlinParserLPAREN, KotlinParserLSQUARE, KotlinParserLANGLE:
			if i != j {
				return false
			}
			close := kotlinGroupClose(token)
			if token == KotlinParserLANGLE {
				close = KotlinParserRANGLE
			}
			i = groupEnd(input, j, close)
			if i == 0 {
				return false
			}
			assignable = token == KotlinParserLSQUARE
		default:
			return false
		}
	}
	return false
}

// groupEnd returns the lookahead offset after a short balanced group.
func groupEnd(input antlr.TokenStream, start, close int) int {
	return balancedGroupEnd(input, start, close, 128, false)
}

func kotlinGroupClose(token int) int {
	switch token {
	case KotlinParserLPAREN:
		return KotlinParserRPAREN
	case KotlinParserLSQUARE:
		return KotlinParserRSQUARE
	case KotlinParserLCURL, KotlinParserLineStrExprStart, KotlinParserMultiLineStrExprStart:
		return KotlinParserRCURL
	case KotlinParserQUOTE_OPEN:
		return KotlinParserQUOTE_CLOSE
	case KotlinParserTRIPLE_QUOTE_OPEN:
		return KotlinParserTRIPLE_QUOTE_CLOSE
	}
	return 0
}

func balancedGroupEnd(input antlr.TokenStream, start, close, limit int, stopAtArrow bool) int {
	var closing [32]int
	closing[0] = close
	depth := 1
	var cursor antlr4util.PredictionCursor
	stream, buffered := input.(*antlr.CommonTokenStream)
	if buffered {
		cursor = antlr4util.NewPredictionCursor(stream, input.LT(start))
		cursor.Next()
	}
	for i := start + 1; i <= start+limit; i++ {
		var token int
		if buffered {
			token = cursor.Next()
		} else {
			token = input.LA(i)
		}
		if token == closing[depth-1] {
			depth--
			if depth == 0 {
				return i + 1
			}
			continue
		}
		switch token {
		case antlr.TokenEOF, KotlinParserRPAREN, KotlinParserRSQUARE, KotlinParserRCURL:
			return 0
		case KotlinParserARROW:
			if stopAtArrow && depth == 1 {
				return 0
			}
		}
		nested := kotlinGroupClose(token)
		if close == KotlinParserRANGLE && token == KotlinParserLANGLE && closing[depth-1] == KotlinParserRANGLE {
			nested = KotlinParserRANGLE
		}
		if nested != 0 {
			if depth == len(closing) {
				return 0
			}
			closing[depth] = nested
			depth++
		}
	}
	return 0
}

func userTypeEnd(input antlr.TokenStream) int {
	return userTypeEndAt(input, 1)
}

func userTypeEndAt(input antlr.TokenStream, start int) int {
	for i := start; i < start+32 && kotlinIdentifier(input.LA(i)); {
		end := i + 1
		j := skipNewlines(input, end)
		if j == 0 {
			return 0
		}
		if input.LA(j) == KotlinParserLANGLE {
			end = groupEnd(input, j, KotlinParserRANGLE)
			if end == 0 {
				return 0
			}
			j = skipNewlines(input, end)
			if j == 0 {
				return 0
			}
		}
		if input.LA(j) != KotlinParserDOT {
			return end
		}
		i = skipNewlines(input, j+1)
		if i == 0 {
			return 0
		}
	}
	return 0
}

func callableReferenceEnd(input antlr.TokenStream) int {
	// The common receiver is a simple or qualified user type. Leave
	// nullable, parenthesized and annotated receiver types to the ATN.
	if !kotlinIdentifier(input.LA(1)) {
		return 0
	}
	next := input.LA(2)
	switch next {
	case KotlinParserNL, KotlinParserDOT, KotlinParserCOLONCOLON, KotlinParserLANGLE:
	default:
		return 0
	}
	i := userTypeEnd(input)
	if i == 0 {
		return 0
	}
	i = skipNewlines(input, i)
	if i == 0 || input.LA(i) != KotlinParserCOLONCOLON {
		return 0
	}
	i = skipNewlines(input, i+1)
	if i != 0 && (kotlinIdentifier(input.LA(i)) || input.LA(i) == KotlinParserCLASS) {
		return i + 1
	}
	return 0
}

func primaryEnd(input antlr.TokenStream) int {
	token := input.LA(1)
	if kotlinIdentifier(token) {
		if end := callableReferenceEnd(input); end != 0 {
			return end
		}
		return 2
	}
	switch token {
	case KotlinParserTHIS, KotlinParserTHIS_AT, KotlinParserSUPER_AT,
		KotlinParserBREAK, KotlinParserBREAK_AT, KotlinParserCONTINUE, KotlinParserCONTINUE_AT,
		KotlinParserRealLiteral, KotlinParserLongLiteral, KotlinParserUnsignedLiteral,
		KotlinParserIntegerLiteral, KotlinParserHexLiteral, KotlinParserBinLiteral,
		KotlinParserBooleanLiteral, KotlinParserNullLiteral, KotlinParserCharacterLiteral:
		return 2
	case KotlinParserRETURN, KotlinParserRETURN_AT:
		switch input.LA(2) {
		case KotlinParserNL, KotlinParserSEMICOLON, KotlinParserELSE, KotlinParserRCURL,
			KotlinParserRPAREN, KotlinParserRSQUARE, KotlinParserCOMMA, antlr.TokenEOF:
			return 2
		case KotlinParserLPAREN:
			if input.LA(3) == KotlinParserRPAREN {
				return 2
			}
		}
	case KotlinParserSUPER:
		i := 2
		if input.LA(i) == KotlinParserLANGLE {
			i = groupEnd(input, i, KotlinParserRANGLE)
			if i == 0 {
				return 0
			}
		}
		if input.LA(i) == KotlinParserAT && kotlinIdentifier(input.LA(i+1)) {
			return i + 2
		}
		return i
	case KotlinParserLPAREN:
		if i := groupEnd(input, 1, KotlinParserRPAREN); i != 0 {
			if j := skipNewlines(input, i); j != 0 && input.LA(j) != KotlinParserCOLONCOLON {
				return i
			}
		}
	case KotlinParserQUOTE_OPEN:
		return groupEnd(input, 1, KotlinParserQUOTE_CLOSE)
	case KotlinParserTRIPLE_QUOTE_OPEN:
		return groupEnd(input, 1, KotlinParserTRIPLE_QUOTE_CLOSE)
	case KotlinParserLSQUARE, KotlinParserLCURL:
		return balancedGroupEnd(input, 1, kotlinGroupClose(token), 512, false)
	case KotlinParserIF, KotlinParserWHEN, KotlinParserTRY:
		return controlPrimaryEnd(input, 1, token)
	case KotlinParserCOLONCOLON:
		if i := skipNewlines(input, 2); i != 0 && (kotlinIdentifier(input.LA(i)) || input.LA(i) == KotlinParserCLASS) {
			return i + 1
		}
	case KotlinParserOBJECT:
		for i := 2; i <= 32; i++ {
			switch input.LA(i) {
			case KotlinParserLCURL:
				return groupEnd(input, i, KotlinParserRCURL)
			case KotlinParserLPAREN:
				i = groupEnd(input, i, KotlinParserRPAREN) - 1
				if i < 0 {
					return 0
				}
			case KotlinParserSEMICOLON, KotlinParserASSIGNMENT, KotlinParserRCURL, KotlinParserRPAREN, antlr.TokenEOF:
				return 0
			}
		}
	}
	return 0
}

func jumpWithOperand(input antlr.TokenStream) bool {
	i := 2
	switch input.LA(1) {
	case KotlinParserTHROW:
		i = skipNewlines(input, i)
	case KotlinParserRETURN, KotlinParserRETURN_AT:
	default:
		return false
	}
	if i == 0 {
		return false
	}
	token := input.LA(i)
	// These starts require the operand of the jump. Tokens such as '(',
	// '{', and '::' can also be postfix suffixes of a bare return.
	if kotlinIdentifier(token) {
		return true
	}
	switch token {
	case KotlinParserTHIS, KotlinParserTHIS_AT, KotlinParserSUPER, KotlinParserSUPER_AT,
		KotlinParserRealLiteral, KotlinParserLongLiteral, KotlinParserUnsignedLiteral,
		KotlinParserIntegerLiteral, KotlinParserHexLiteral, KotlinParserBinLiteral,
		KotlinParserBooleanLiteral, KotlinParserNullLiteral, KotlinParserCharacterLiteral,
		KotlinParserQUOTE_OPEN, KotlinParserTRIPLE_QUOTE_OPEN:
		return true
	}
	return false
}

// A closed when, try, or braced if has a visible endpoint. For an unbraced
// branch, its own statement determines how much of the expression it owns.
func controlPrimaryEnd(input antlr.TokenStream, start, token int) int {
	for i := 0; i < 8; i++ {
		body := skipNewlines(input, start+1)
		if body == 0 {
			return 0
		}
		if (token == KotlinParserIF || token == KotlinParserWHEN) && input.LA(body) == KotlinParserLPAREN {
			body = skipGroupAndNewlines(input, body, KotlinParserRPAREN)
		}
		if body == 0 || input.LA(body) != KotlinParserLCURL {
			return 0
		}
		end := balancedGroupEnd(input, body, KotlinParserRCURL, 1024, false)
		if end == 0 || token == KotlinParserWHEN {
			return end
		}
		next := skipNewlines(input, end)
		if next == 0 {
			return 0
		}
		if token == KotlinParserTRY {
			for input.LA(next) == KotlinParserCATCH {
				parameter := skipNewlines(input, next+1)
				if parameter == 0 || input.LA(parameter) != KotlinParserLPAREN {
					return 0
				}
				body = skipGroupAndNewlines(input, parameter, KotlinParserRPAREN)
				if body == 0 || input.LA(body) != KotlinParserLCURL {
					return 0
				}
				end = balancedGroupEnd(input, body, KotlinParserRCURL, 1024, false)
				if end == 0 || end > 2048 {
					return 0
				}
				next = skipNewlines(input, end)
				if next == 0 {
					return 0
				}
			}
			if input.LA(next) != KotlinParserFINALLY {
				return end
			}
			body = skipNewlines(input, next+1)
		} else {
			if input.LA(end) == KotlinParserSEMICOLON {
				next = skipNewlines(input, end+1)
			}
			if next == 0 || input.LA(next) != KotlinParserELSE {
				return end
			}
			body = skipNewlines(input, next+1)
			if body != 0 && input.LA(body) == KotlinParserIF {
				start = body
				continue
			}
		}
		if body != 0 && input.LA(body) == KotlinParserLCURL {
			return balancedGroupEnd(input, body, KotlinParserRCURL, 1024, false)
		}
		return 0
	}
	return 0
}

func skipGroupAndNewlines(input antlr.TokenStream, start, close int) int {
	if end := groupEnd(input, start, close); end != 0 {
		return skipNewlines(input, end)
	}
	return 0
}

// postfixContinuation returns the continue or exit alternative of the suffix
// loop. The directly-assignable rule owns the final assignable suffix.
func postfixContinuation(ctx antlr.ParserRuleContext, input antlr.TokenStream, i int) int {
	token := input.LA(i)
	j := i
	if token == KotlinParserNL {
		j = skipNewlines(input, i)
		if j == 0 {
			return 0
		}
		token = input.LA(j)
		switch token {
		case KotlinParserDOT, KotlinParserQUEST_NO_WS, KotlinParserCOLONCOLON:
		default:
			if !possibleAnnotatedLambda(input, j) {
				return 2
			}
		}
	}
	_, assignable := ctx.GetParent().(*DirectlyAssignableExpressionContext)
	switch token {
	case KotlinParserLPAREN, KotlinParserINCR, KotlinParserDECR, KotlinParserEXCL_NO_WS:
		return 1
	case KotlinParserLSQUARE:
		if !assignable {
			return 1
		}
		return assignableContinuation(input, groupEnd(input, j, KotlinParserRSQUARE))
	case KotlinParserDOT, KotlinParserQUEST_NO_WS, KotlinParserCOLONCOLON:
		if token == KotlinParserQUEST_NO_WS {
			if input.LA(j+1) != KotlinParserDOT {
				return 2
			}
			j++
		}
		if !assignable {
			return 1
		}
		k := skipNewlines(input, j+1)
		if k != 0 {
			switch {
			case kotlinIdentifier(input.LA(k)), input.LA(k) == KotlinParserCLASS:
				return assignableContinuation(input, k+1)
			case input.LA(k) == KotlinParserLPAREN:
				return assignableContinuation(input, groupEnd(input, k, KotlinParserRPAREN))
			}
		}
	case KotlinParserLANGLE:
		if _, ok := enclosingExpressionParent(ctx).(*JumpExpressionContext); ok {
			return contextPrediction
		}
		if start := skipNewlines(input, j+1); start != 0 {
			switch input.LA(start) {
			case KotlinParserIntegerLiteral, KotlinParserHexLiteral, KotlinParserBinLiteral,
				KotlinParserRealLiteral, KotlinParserLongLiteral, KotlinParserUnsignedLiteral,
				KotlinParserBooleanLiteral, KotlinParserNullLiteral, KotlinParserCharacterLiteral,
				KotlinParserQUOTE_OPEN, KotlinParserTRIPLE_QUOTE_OPEN:
				return 2
			}
		}
		if end := groupEnd(input, j, KotlinParserRANGLE); end != 0 {
			if assignable {
				return assignableContinuation(input, end)
			}
			switch input.LA(end) {
			case KotlinParserLPAREN, KotlinParserDOT, KotlinParserCOLONCOLON, KotlinParserLCURL:
				return 1
			}
		}
	case KotlinParserLCURL:
		if _, ok := enclosingExpressionParent(ctx).(*ExplicitDelegationContext); ok {
			return contextPrediction
		}
		if j == i {
			return 1
		}
	default:
		if !annotatedLambdaStarts(token) {
			return 2
		}
	}
	return 0
}

// Follow just the precedence rules of this expression. A nested expression
// inside an argument, index, or parenthesized primary has its own boundary.
func enclosingExpressionParent(ctx antlr.ParserRuleContext) antlr.Tree {
	for parent := ctx.GetParent(); parent != nil; parent = parent.GetParent() {
		switch parent.(type) {
		case *ExpressionContext:
			return parent.GetParent()
		case *PostfixUnaryExpressionContext, *PrefixUnaryExpressionContext, *AsExpressionContext,
			*MultiplicativeExpressionContext, *AdditiveExpressionContext, *RangeExpressionContext,
			*InfixFunctionCallContext, *ElvisExpressionContext, *InfixOperationContext,
			*ComparisonContext, *EqualityContext, *ConjunctionContext, *DisjunctionContext:
		case *PostfixUnarySuffixContext:
		default:
			return nil
		}
	}
	return nil
}

func assignableContinuation(input antlr.TokenStream, end int) int {
	if end == 0 {
		return 0
	}
	if token := input.LA(end); token == KotlinParserASSIGNMENT || token == antlr.TokenEOF {
		return 2
	}
	return 1
}

func callSuffixAlternative(ctx antlr.ParserRuleContext, input antlr.TokenStream) int {
	i := 1
	if input.LA(i) == KotlinParserLANGLE {
		i = groupEnd(input, i, KotlinParserRANGLE)
		if i == 0 {
			return 0
		}
	}
	hasArgs := input.LA(i) == KotlinParserLPAREN
	if hasArgs {
		i = groupEnd(input, i, KotlinParserRPAREN)
		if i == 0 {
			return 0
		}
	}
	j := skipNewlines(input, i)
	if j == 0 {
		return 0
	}
	switch input.LA(j) {
	case KotlinParserLCURL:
		if _, ok := enclosingExpressionParent(ctx).(*ExplicitDelegationContext); ok {
			return contextPrediction
		}
		if j == i || !hasArgs {
			return 1
		}
	default:
		if hasArgs && !annotatedLambdaStarts(input.LA(j)) {
			return 2
		}
	}
	return 0
}

func annotatedLambdaStarts(token int) bool {
	switch token {
	case KotlinParserLCURL, KotlinParserAT, KotlinParserIdentifierAt, KotlinParserAT_FIELD,
		KotlinParserAT_PROPERTY, KotlinParserAT_GET, KotlinParserAT_SET, KotlinParserAT_RECEIVER,
		KotlinParserAT_PARAM, KotlinParserAT_SETPARAM, KotlinParserAT_DELEGATE:
		return true
	}
	return false
}

func blockEndsHere(input antlr.TokenStream, end int) bool {
	switch input.LA(end) {
	case KotlinParserSEMICOLON, KotlinParserELSE, KotlinParserRCURL, KotlinParserRPAREN,
		KotlinParserRSQUARE, KotlinParserCOMMA, antlr.TokenEOF:
		return true
	case KotlinParserNL:
		if i := skipNewlines(input, end); i != 0 {
			token := input.LA(i)
			switch token {
			case KotlinParserDOT, KotlinParserQUEST_NO_WS, KotlinParserCOLONCOLON:
				return false
			}
			return !possibleAnnotatedLambda(input, i)
		}
	}
	return false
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
	for limit := i + 16; i < limit; i++ {
		if input.LA(i) != KotlinParserNL {
			return i
		}
	}
	return 0
}

func accessorKeyword(token int) bool {
	return token == KotlinParserGETTER || token == KotlinParserSETTER
}

func modifierPrefixEnd(input antlr.TokenStream, start int) int {
	for i, n := start, 0; i != 0 && n < 16; n++ {
		token := input.LA(i)
		if !antlr4util.PredictionHasToken(modifierStarts, token) || token == KotlinParserFUN {
			return i
		}
		if annotatedLambdaStarts(token) {
			i = annotationEnd(input, i)
		} else {
			i = skipNewlines(input, i+1)
		}
	}
	return 0
}

func annotationEnd(input antlr.TokenStream, start int) int {
	i := start + 1
	if input.LA(start) != KotlinParserAT {
		i = skipNewlines(input, i)
		if i == 0 || input.LA(i) != KotlinParserCOLON {
			return 0
		}
		i = skipNewlines(input, i+1)
		if i == 0 {
			return 0
		}
	}
	if input.LA(i) == KotlinParserLSQUARE {
		return skipGroupAndNewlines(input, i, KotlinParserRSQUARE)
	}
	i = userTypeEndAt(input, i)
	if i == 0 {
		return 0
	}
	if input.LA(i) == KotlinParserLPAREN {
		return skipGroupAndNewlines(input, i, KotlinParserRPAREN)
	}
	return skipNewlines(input, i)
}

func possibleAnnotatedLambda(input antlr.TokenStream, start int) bool {
	for i, n := start, 0; i != 0 && n < 8; n++ {
		switch token := input.LA(i); token {
		case KotlinParserLCURL:
			return true
		case KotlinParserIdentifierAt:
			next := skipNewlines(input, i+1)
			return next == 0 || input.LA(next) == KotlinParserLCURL
		default:
			if !annotatedLambdaStarts(token) {
				return false
			}
			i = annotationEnd(input, i)
		}
	}
	return true
}

func classBodyAlternative(ctx antlr.ParserRuleContext, input antlr.TokenStream) int {
	i := skipNewlines(input, 1)
	if i == 0 {
		return 0
	}
	if input.LA(i) != KotlinParserLCURL {
		return 3
	}
	start := skipNewlines(input, i+1)
	if start == 0 {
		return 0
	}
	if input.LA(start) == KotlinParserRCURL || classMemberPrefix(input, start) {
		return 1
	}
	// A newline in a statement list can leave a separate lambda after
	// the declaration. In a declaration list the braces belong to the class.
	if i != 1 && !inDeclarationList(ctx) {
		return 0
	}
	switch input.LA(start) {
	case KotlinParserSEMICOLON, KotlinParserIdentifier:
		return 2
	}
	return 0
}

// Both classBody and enumClassBody start with a brace. A hard declaration
// keyword cannot be an enum entry's simpleIdentifier. The soft modifier
// "fun" needs an additional token that only a function declaration accepts.
func classMemberPrefix(input antlr.TokenStream, i int) bool {
	i = modifierPrefixEnd(input, i)
	if i == 0 {
		return false
	}
	if declarationKeyword(input.LA(i)) || input.LA(i) == KotlinParserOBJECT {
		return true
	}
	if input.LA(i) != KotlinParserFUN {
		return false
	}
	name := skipNewlines(input, i+1)
	if name == 0 || !kotlinIdentifier(input.LA(name)) {
		return false
	}
	args := skipNewlines(input, name+1)
	if args == 0 || input.LA(args) != KotlinParserLPAREN {
		return false
	}
	first := skipNewlines(input, args+1)
	if first == 0 {
		return false
	}
	next := skipNewlines(input, first+1)
	if next != 0 {
		if input.LA(first) == KotlinParserRPAREN {
			return input.LA(next) == KotlinParserASSIGNMENT || input.LA(next) == KotlinParserCOLON
		}
		return kotlinIdentifier(input.LA(first)) && input.LA(next) == KotlinParserCOLON
	}
	return false
}
