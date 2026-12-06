package rustparser

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

const (
	predictStatements uint8 = iota + 1
	predictMoreStatements
	predictStatement
	predictExpressionStatement
	predictExpression
	predictExpressionLoop
	predictExpressionOperator
	predictPattern
	predictPatternAlternation
	predictType
	predictTypeNoBounds
	predictTypePathSegment
	predictTypePathLoop
	predictPathInExpression
	predictPathExprSegment
	predictMatchArms
)

var predictionDispatch [350]uint8

func init() {
	RustParserInit()
	atn := RustParserParserStaticData.atn
	if len(atn.DecisionToState) != len(predictionDispatch) {
		panic("Rust prediction dispatch needs regeneration")
	}
	bind := func(code uint8, rule, kind, alts int, match func(*antlr.IntervalSet) bool) {
		antlr4util.BindPredictionDecisions(predictionDispatch[:], atn, code, rule, kind, alts, 1, match)
	}
	bind(predictStatements, RustParserRULE_statements, antlr.ATNStateBlockStart, 2, antlr4util.PredictionStartsWith(RustParserSEMI))
	bind(predictMoreStatements, RustParserRULE_statements, antlr.ATNStatePlusLoopBack, 2, nil)
	bind(predictStatement, RustParserRULE_statement, antlr.ATNStateBlockStart, 5, nil)
	bind(predictExpressionStatement, RustParserRULE_expressionStatement, antlr.ATNStateBlockStart, 2, antlr4util.PredictionStartsWith(RustParserKW_IF))
	bind(predictExpression, RustParserRULE_expression, antlr.ATNStateBlockStart, 20, nil)
	bind(predictExpressionLoop, RustParserRULE_expression, antlr.ATNStateStarLoopEntry, 2, antlr4util.PredictionStartsWith(RustParserDOT))
	bind(predictExpressionOperator, RustParserRULE_expression, antlr.ATNStateStarBlockStart, 21, nil)
	bind(predictPattern, RustParserRULE_patternWithoutRange, antlr.ATNStateBlockStart, 12, nil)
	bind(predictPatternAlternation, RustParserRULE_pattern, antlr.ATNStateStarLoopEntry, 2, nil)
	bind(predictType, RustParserRULE_type_, antlr.ATNStateBlockStart, 3, nil)
	bind(predictTypeNoBounds, RustParserRULE_typeNoBounds, antlr.ATNStateBlockStart, 14, nil)
	bind(predictTypePathSegment, RustParserRULE_typePathSegment, antlr.ATNStateBlockStart, 2, antlr4util.PredictionStartsWith(antlr.TokenEpsilon))
	bind(predictTypePathLoop, RustParserRULE_typePath, antlr.ATNStateStarLoopEntry, 2, nil)
	bind(predictPathInExpression, RustParserRULE_pathInExpression, antlr.ATNStateStarLoopEntry, 2, nil)
	bind(predictPathExprSegment, RustParserRULE_pathExprSegment, antlr.ATNStateBlockStart, 2, nil)
	bind(predictMatchArms, RustParserRULE_matchArms, antlr.ATNStateStarLoopEntry, 2, nil)
}

// SetFastPrediction enables bounded lookahead for SLL passes that cancel on error.
func (p *RustParser) SetFastPrediction(enabled bool) { p.disableFastPrediction = !enabled }

func (p *RustParser) AdaptivePredict(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := p.GetInterpreter()
	strategy, ok := p.GetErrorHandler().(interface{ BailsOnSyntaxError() bool })
	if p.disableFastPrediction || interpreter.GetPredictionMode() != antlr.PredictionModeSLL || !ok || !strategy.BailsOnSyntaxError() {
		return interpreter.AdaptivePredict(base, input, decision, ctx)
	}
	switch predictionDispatch[decision] {
	case predictStatements, predictMoreStatements:
		if predictionDispatch[decision] == predictMoreStatements && input.LA(1) == RustParserRCURLYBRACE {
			return 2
		}
		if alt := statementsPrefix(ctx, input); alt != 0 {
			return alt
		}
	case predictStatement:
		switch input.LA(1) {
		case RustParserSEMI:
			return 1
		case RustParserKW_LET:
			return 3
		}
		if macroIsItem(input) {
			return 2
		}
	case predictExpressionStatement:
		if alt := expressionStatementPrefix(input); alt != 0 {
			return alt
		}
	case predictExpression:
		if i := pathEnd(input); i != 0 {
			switch input.LA(i) {
			case RustParserNOT:
				if macroDelimiter(input.LA(i+1)) != 0 && simpleMacroPath(input, i) {
					if inLetInitializer(ctx) {
						// A let with an optional semicolon can end at
						// the path, leaving a separate negation.
						return antlr4util.PredictInContext(base, input, decision, ctx)
					}
					return 20
				}
			case RustParserLCURLYBRACE:
				if !inLetInitializer(ctx) {
					if rustIdentifier(input.LA(i + 1)) {
						switch input.LA(i + 2) {
						case RustParserCOLON:
							return 16
						case RustParserCOMMA, RustParserRCURLYBRACE:
						default:
							return 3
						}
					} else {
						switch input.LA(i + 1) {
						case RustParserPOUND, RustParserDOTDOT, RustParserINTEGER_LITERAL, RustParserRCURLYBRACE:
						default:
							// No struct or enum field can start here.
							return 3
						}
					}
				}
				return antlr4util.PredictInContext(base, input, decision, ctx)
			case RustParserSEMI, RustParserCOMMA, RustParserRPAREN, RustParserRSQUAREBRACKET,
				RustParserRCURLYBRACE, RustParserDOT, RustParserEQ, RustParserFATARROW:
				return 3
			}
		}
	case predictExpressionLoop:
		switch input.LA(1) {
		case RustParserSEMI, RustParserCOMMA, RustParserRPAREN, RustParserRSQUAREBRACKET,
			RustParserRCURLYBRACE, RustParserFATARROW, RustParserCOLON, RustParserKW_ELSE, antlr.TokenEOF:
			return 2
		}
	case predictExpressionOperator:
		switch input.LA(1) {
		case RustParserLPAREN:
			if p.Precpred(ctx, 34) {
				return 17
			}
		case RustParserLSQUAREBRACKET:
			if p.Precpred(ctx, 33) {
				return 18
			}
		case RustParserQUESTION:
			if p.Precpred(ctx, 32) {
				return 19
			}
		}
	case predictPatternAlternation:
		if input.LA(1) != RustParserOR {
			return 2
		}
		if _, ok := ctx.GetParent().(*ClosureParamContext); ok {
			if closurePipeEndsParameters(input) {
				return 2
			}
			return antlr4util.PredictInContext(base, input, decision, ctx)
		}
	case predictPattern:
		if alt := pathPatternAlternative(input); alt != 0 {
			return alt
		}
	case predictType:
		if alt := explicitBoundType(input); alt != 0 {
			return alt
		}
		if input.LA(1) == RustParserKW_DYN || input.LA(1) == RustParserKW_IMPL {
			return antlr4util.PredictInContext(base, input, decision, ctx)
		}
	case predictTypeNoBounds:
		switch input.LA(1) {
		case RustParserKW_IMPL:
			return 2
		case RustParserKW_DYN:
			return 3
		}
	case predictTypePathSegment:
		switch input.LA(1) {
		case RustParserLT, RustParserLPAREN:
			if typeSegmentRequiresSuffix(ctx) {
				return 1
			}
		case RustParserPATHSEP:
			switch input.LA(2) {
			case RustParserLT, RustParserLPAREN:
				return 1
			}
			return 2
		default:
			return 2
		}
	case predictPathExprSegment:
		if input.LA(1) != RustParserPATHSEP || input.LA(2) != RustParserLT {
			return 2
		}
	case predictPathInExpression:
		if input.LA(1) == RustParserPATHSEP && pathIdentifier(input.LA(2)) {
			// letStatement's semicolon is optional. Before a struct or
			// macro, LL can end the initializer and use this absolute
			// path to start the next statement.
			if path, ok := ctx.GetParent().(*PathExpressionContext); ok {
				if expr, ok := path.GetParent().(*PathExpression_Context); ok && inLetInitializer(expr) {
					if end := pathEnd(input); end == 0 || input.LA(end) == RustParserLCURLYBRACE || input.LA(end) == RustParserNOT {
						return antlr4util.PredictInContext(base, input, decision, ctx)
					}
				}
			}
			return 1
		}
		return 2
	case predictTypePathLoop:
		if input.LA(1) != RustParserPATHSEP {
			return 2
		}
	case predictMatchArms:
		if alt := matchArmsPrefix(input); alt != 0 {
			return alt
		}
	}
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

func inLetInitializer(ctx antlr.ParserRuleContext) bool {
	for parent := ctx.GetParent(); parent != nil; parent = parent.GetParent() {
		rule, ok := parent.(antlr.RuleContext)
		if !ok {
			return false
		}
		switch rule.GetRuleIndex() {
		case RustParserRULE_letStatement:
			return true
		case RustParserRULE_expression, RustParserRULE_closureExpression:
		default:
			return false
		}
	}
	return false
}

// In these rules a type must reach a delimiter before any outer expression
// can use the opening parenthesis or angle bracket.
func typeSegmentRequiresSuffix(ctx antlr.ParserRuleContext) bool {
	for parent := ctx.GetParent(); parent != nil; parent = parent.GetParent() {
		switch parent.(type) {
		case *TypePathContext, *TypeNoBoundsContext, *Type_Context, *TraitBoundContext,
			*TraitObjectTypeOneBoundContext, *ImplTraitTypeOneBoundContext, *TypeParamBoundContext,
			*TypeParamBoundsContext, *TraitObjectTypeContext, *ImplTraitTypeContext, *ReferenceTypeContext,
			*RawPointerTypeContext, *BareFunctionTypeContext, *BareFunctionReturnTypeContext, *TypePathFnContext:
		case *GenericArgsTypesContext, *GenericArgContext, *GenericArgsBindingContext,
			*ParenthesizedTypeContext, *TupleTypeContext, *ArrayTypeContext, *SliceTypeContext,
			*QualifiedPathTypeContext, *FunctionReturnTypeContext, *TypeAliasContext,
			*FunctionParamPatternContext, *FunctionParamContext, *TypedSelfContext, *TypePathInputsContext,
			*StructFieldContext, *TupleFieldContext, *ConstantItemContext, *StaticItemContext,
			*TypeParamContext, *ConstParamContext, *TypeBoundWhereClauseItemContext, *ClosureParamContext,
			*TraitImplContext, *InherentImplContext, *MaybeNamedParamContext:
			return true
		default:
			return false
		}
	}
	return false
}

// A closure parameter alternation must reach a second pipe. Top-level
// expression-only tokens and the end of the enclosing expression rule it out.
func closurePipeEndsParameters(input antlr.TokenStream) bool {
	stream, ok := input.(*antlr.CommonTokenStream)
	if !ok {
		return false
	}
	cursor := antlr4util.NewPredictionCursor(stream, input.LT(2))
	for i := 0; i < 64; i++ {
		token := cursor.Next()
		if close := macroDelimiter(token); close != 0 {
			if !cursor.SkipGroup(token, close, 256) {
				return false
			}
			continue
		}
		switch token {
		case RustParserOR, RustParserCOMMA, RustParserCOLON, RustParserLT:
			return false
		case RustParserSEMI, RustParserRPAREN, RustParserRSQUAREBRACKET, RustParserRCURLYBRACE,
			RustParserDOT, RustParserQUESTION, RustParserPLUS, RustParserRARROW, antlr.TokenEOF:
			return true
		}
	}
	return false
}

func rustIdentifier(token int) bool {
	switch token {
	case RustParserNON_KEYWORD_IDENTIFIER, RustParserRAW_IDENTIFIER, RustParserKW_UNION, RustParserKW_MACRORULES:
		return true
	}
	return false
}

func pathIdentifier(token int) bool {
	switch token {
	case RustParserKW_SUPER, RustParserKW_SELFVALUE, RustParserKW_SELFTYPE, RustParserKW_CRATE, RustParserKW_DOLLARCRATE:
		return true
	}
	return rustIdentifier(token)
}

// pathEnd recognizes paths without turbofish arguments.
func pathEnd(input antlr.TokenStream) int {
	i := 1
	if input.LA(i) == RustParserPATHSEP {
		i++
	}
	for i < 32 && pathIdentifier(input.LA(i)) {
		i++
		if input.LA(i) != RustParserPATHSEP {
			return i
		}
		i++
	}
	return 0
}

func simpleMacroPath(input antlr.TokenStream, end int) bool {
	for i := 1; i < end; i++ {
		if input.LA(i) == RustParserKW_SELFTYPE {
			return false
		}
	}
	return true
}

func macroDelimiter(token int) int {
	switch token {
	case RustParserLPAREN:
		return RustParserRPAREN
	case RustParserLSQUAREBRACKET:
		return RustParserRSQUAREBRACKET
	case RustParserLCURLYBRACE:
		return RustParserRCURLYBRACE
	}
	return 0
}

func macroIsItem(input antlr.TokenStream) bool {
	i := pathEnd(input)
	if i == 0 || input.LA(i) != RustParserNOT || !simpleMacroPath(input, i) {
		return false
	}
	open := input.LA(i + 1)
	close := macroDelimiter(open)
	stream, ok := input.(*antlr.CommonTokenStream)
	if !ok || close == 0 {
		return false
	}
	cursor := antlr4util.NewPredictionCursor(stream, input.LT(i+1))
	cursor.Next()
	if !cursor.SkipGroup(open, close, 512) {
		return false
	}
	switch cursor.Next() {
	case RustParserSEMI:
		return true
	case RustParserRCURLYBRACE, antlr.TokenEOF:
		return open == RustParserLCURLYBRACE
	}
	return false
}

func pathPatternAlternative(input antlr.TokenStream) int {
	i := pathEnd(input)
	if i == 0 {
		return 0
	}
	switch input.LA(i) {
	case RustParserLCURLYBRACE:
		return 6
	case RustParserLPAREN:
		return 7
	case RustParserNOT:
		if simpleMacroPath(input, i) && macroDelimiter(input.LA(i+1)) != 0 {
			return 12
		}
	case RustParserEQ, RustParserCOLON, RustParserCOMMA, RustParserFATARROW, RustParserKW_IF,
		RustParserRPAREN, RustParserRSQUAREBRACKET, RustParserRCURLYBRACE, RustParserOR, RustParserAT:
		if i == 2 && rustIdentifier(input.LA(1)) {
			return 2
		}
		return 11
	}
	return 0
}

func explicitBoundType(input antlr.TokenStream) int {
	prefix := input.LA(1)
	if prefix != RustParserKW_DYN && prefix != RustParserKW_IMPL {
		return 0
	}
	stream, ok := input.(*antlr.CommonTokenStream)
	if !ok {
		return 0
	}
	cursor := antlr4util.NewPredictionCursor(stream, input.LT(2))
	token := cursor.Next()
	for i := 0; i < 32 && pathIdentifier(token); i++ {
		token = cursor.Next()
		if token == RustParserLT {
			if !cursor.SkipGroup(RustParserLT, RustParserGT, 256) {
				return 0
			}
			token = cursor.Next()
		}
		if token == RustParserLPAREN {
			if !cursor.SkipGroup(RustParserLPAREN, RustParserRPAREN, 256) {
				return 0
			}
			token = cursor.Next()
		}
		switch token {
		case RustParserPATHSEP:
			token = cursor.Next()
		case RustParserPLUS:
			if prefix == RustParserKW_IMPL {
				return 2
			}
			return 3
		case RustParserCOMMA, RustParserGT, RustParserRPAREN, RustParserRSQUAREBRACKET, RustParserSEMI, RustParserLCURLYBRACE:
			return 1
		default:
			return 0
		}
	}
	return 0
}

func statementsPrefix(ctx antlr.ParserRuleContext, input antlr.TokenStream) int {
	first := input.LA(1)
	if statementKeyword(first, input.LA(2)) {
		return 1
	}
	if _, ok := ctx.GetParent().(*BlockExpressionContext); !ok {
		return 0
	}
	stream, ok := input.(*antlr.CommonTokenStream)
	if !ok {
		return 0
	}
	cursor := antlr4util.NewPredictionCursor(stream, input.LT(1))
	first = skipOuterAttributes(&cursor)
	next := cursor
	second := next.Next()
	if statementKeyword(first, second) ||
		(first == RustParserKW_MACRORULES && second == RustParserNOT && rustIdentifier(next.Next())) {
		return 1
	}
	follower := 0
	withBlock := blockExpressionStart(first)
	if withBlock {
		follower = blockExpressionFollower(cursor, first)
	} else {
		follower = braceMacroFollower(cursor, first)
	}
	if follower != 0 && !expressionContinuation(follower) {
		return 1
	}
	switch statementBoundary(cursor, first) {
	case RustParserSEMI:
		return 1
	case RustParserRCURLYBRACE:
		// Some operators can also start the next expression after a
		// block statement. Let the ATN resolve that overlap.
		if withBlock || follower != 0 {
			switch follower {
			case RustParserDOT, RustParserQUESTION, RustParserKW_AS, RustParserPLUS,
				RustParserSLASH, RustParserPERCENT, RustParserCARET, RustParserEQEQ, RustParserNE,
				RustParserEQ, RustParserGT, RustParserLE, RustParserGE:
				return 2
			}
			return 0
		}
		return 2
	}
	return 0
}

func expressionStatementPrefix(input antlr.TokenStream) int {
	first := input.LA(1)
	if first != RustParserPOUND && !blockExpressionStart(first) {
		return 1
	}
	stream, ok := input.(*antlr.CommonTokenStream)
	if !ok {
		return 0
	}
	cursor := antlr4util.NewPredictionCursor(stream, input.LT(1))
	first = skipOuterAttributes(&cursor)
	if first == 0 {
		return 0
	}
	if !blockExpressionStart(first) {
		return 1
	}
	if follower := blockExpressionFollower(cursor, first); follower != 0 {
		if follower == RustParserSEMI {
			// LL prefers expression SEMI when both alternatives fit.
			return 1
		}
		if !expressionContinuation(follower) {
			return 2
		}
	}
	if statementBoundary(cursor, first) == RustParserSEMI {
		return 1
	}
	return 0
}

func statementKeyword(first, next int) bool {
	switch first {
	case RustParserSEMI, RustParserKW_LET, RustParserKW_USE, RustParserKW_PUB, RustParserKW_STRUCT,
		RustParserKW_TRAIT, RustParserKW_ENUM, RustParserKW_IMPL, RustParserKW_MOD, RustParserKW_TYPE,
		RustParserKW_FN, RustParserKW_CONST, RustParserKW_STATIC, RustParserKW_EXTERN:
		return true
	case RustParserKW_UNION:
		return rustIdentifier(next)
	case RustParserKW_UNSAFE, RustParserKW_ASYNC:
		switch next {
		case RustParserKW_FN, RustParserKW_TRAIT, RustParserKW_IMPL, RustParserKW_EXTERN,
			RustParserKW_ASYNC, RustParserKW_UNSAFE:
			return true
		}
	}
	return false
}

func blockExpressionStart(token int) bool {
	switch token {
	case RustParserLCURLYBRACE, RustParserKW_ASYNC, RustParserKW_UNSAFE, RustParserKW_LOOP,
		RustParserKW_WHILE, RustParserKW_FOR, RustParserLIFETIME_OR_LABEL, RustParserKW_IF, RustParserKW_MATCH:
		return true
	}
	return false
}

func expressionContinuation(token int) bool {
	switch token {
	case RustParserDOT, RustParserLPAREN, RustParserLSQUAREBRACKET, RustParserQUESTION, RustParserKW_AS,
		RustParserSTAR, RustParserSLASH, RustParserPERCENT, RustParserPLUS, RustParserMINUS,
		RustParserLT, RustParserGT, RustParserAND, RustParserCARET, RustParserOR, RustParserEQEQ, RustParserNE,
		RustParserGE, RustParserLE, RustParserANDAND, RustParserOROR, RustParserDOTDOT, RustParserDOTDOTEQ,
		RustParserEQ, RustParserPLUSEQ, RustParserMINUSEQ, RustParserSTAREQ, RustParserSLASHEQ,
		RustParserPERCENTEQ, RustParserANDEQ, RustParserOREQ, RustParserCARETEQ, RustParserSHLEQ, RustParserSHREQ:
		return true
	}
	return false
}

func skipOuterAttributes(cursor *antlr4util.PredictionCursor) int {
	for i := 0; i < 8; i++ {
		token := cursor.Next()
		if token != RustParserPOUND {
			return token
		}
		if cursor.Next() != RustParserLSQUAREBRACKET ||
			!skipRustGroup(cursor, RustParserRSQUAREBRACKET, 256) {
			break
		}
	}
	return 0
}

// The cursor is positioned just after first. Keep it by value when several
// decisions may need to inspect the same tokens.
func statementBoundary(cursor antlr4util.PredictionCursor, first int) int {
	for token, i := first, 0; i < 128; token, i = cursor.Next(), i+1 {
		switch token {
		case RustParserSEMI, RustParserRCURLYBRACE:
			return token
		case 0, RustParserRPAREN, RustParserRSQUAREBRACKET, antlr.TokenEOF:
			return 0
		}
		if close := macroDelimiter(token); close != 0 && !skipRustGroup(&cursor, close, 512) {
			return 0
		}
	}
	return 0
}

func braceMacroFollower(cursor antlr4util.PredictionCursor, first int) int {
	if first == RustParserPATHSEP {
		first = cursor.Next()
	}
	for i := 0; i < 32 && pathIdentifier(first) && first != RustParserKW_SELFTYPE; i++ {
		switch cursor.Next() {
		case RustParserPATHSEP:
			first = cursor.Next()
		case RustParserNOT:
			if cursor.Next() == RustParserLCURLYBRACE &&
				skipRustGroup(&cursor, RustParserRCURLYBRACE, 512) {
				return cursor.Next()
			}
			return 0
		default:
			return 0
		}
	}
	return 0
}

func blockExpressionFollower(cursor antlr4util.PredictionCursor, first int) int {
	if first == RustParserLIFETIME_OR_LABEL {
		if cursor.Next() != RustParserCOLON {
			return 0
		}
		first = cursor.Next()
	}
	token := first
	switch first {
	case RustParserKW_ASYNC:
		token = cursor.Next()
		if token == RustParserKW_MOVE {
			token = cursor.Next()
		}
	case RustParserKW_LOOP, RustParserKW_UNSAFE:
		token = cursor.Next()
	}
	for i := 0; i < 128; i++ {
		switch token {
		case RustParserLCURLYBRACE:
			if !skipRustGroup(&cursor, RustParserRCURLYBRACE, 1024) {
				return 0
			}
			token = cursor.Next()
			if first == RustParserKW_IF && token == RustParserKW_ELSE {
				token = cursor.Next()
				continue
			}
			// A brace in the condition, subject or pattern may belong
			// to that header when another group or an operator follows.
			switch first {
			case RustParserKW_IF, RustParserKW_MATCH, RustParserKW_WHILE, RustParserKW_FOR:
				if token == RustParserLCURLYBRACE || token == RustParserNOT {
					return 0
				}
			}
			return token
		case RustParserLPAREN, RustParserLSQUAREBRACKET:
			if !skipRustGroup(&cursor, macroDelimiter(token), 512) {
				return 0
			}
		case RustParserSEMI, RustParserRCURLYBRACE, RustParserRPAREN, RustParserRSQUAREBRACKET, antlr.TokenEOF:
			return 0
		}
		token = cursor.Next()
	}
	return 0
}

func matchArmsPrefix(input antlr.TokenStream) int {
	stream, ok := input.(*antlr.CommonTokenStream)
	if !ok {
		return 0
	}
	cursor := antlr4util.NewPredictionCursor(stream, input.LT(1))
	seenArrow := false
	for i := 0; i < 256; i++ {
		token := cursor.Next()
		switch token {
		case RustParserFATARROW:
			if seenArrow {
				return 1
			}
			seenArrow = true
		case RustParserRCURLYBRACE:
			// The mandatory final arm is parsed after the loop.
			return 2
		case RustParserRPAREN, RustParserRSQUAREBRACKET, antlr.TokenEOF:
			return 0
		}
		if close := macroDelimiter(token); close != 0 && !skipRustGroup(&cursor, close, 1024) {
			return 0
		}
	}
	return 0
}

func skipRustGroup(cursor *antlr4util.PredictionCursor, close, limit int) bool {
	var closing [32]int
	closing[0] = close
	depth := 1
	for i := 0; i < limit; i++ {
		token := cursor.Next()
		if token == closing[depth-1] {
			depth--
			if depth == 0 {
				return true
			}
			continue
		}
		switch token {
		case antlr.TokenEOF, RustParserRPAREN, RustParserRSQUAREBRACKET, RustParserRCURLYBRACE:
			return false
		}
		if nested := macroDelimiter(token); nested != 0 {
			if depth == len(closing) {
				return false
			}
			closing[depth] = nested
			depth++
		}
	}
	return false
}
