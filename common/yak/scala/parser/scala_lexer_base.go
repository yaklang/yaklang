package scalaparser

import "github.com/yaklang/antlr/v4"

// ScalaLexerBase injects INDENT/DEDENT for indentation-sensitive Scala 3.
// Ported from grammars-v4 scala/scala3/Java/Scala3LexerBase.java.
type scalaRegion int

const (
	scalaRegionTopLevel scalaRegion = iota
	scalaRegionIndented
	scalaRegionInBraces
	scalaRegionForBraces
	scalaRegionInParens
)

func (r scalaRegion) braced() bool {
	return r == scalaRegionInBraces || r == scalaRegionForBraces
}

type ScalaLexerBase struct {
	*antlr.BaseLexer

	regionStack              []scalaRegion
	closedFor                bool
	interpolation            bool
	braces                   int
	blankLine                bool
	indentLengthStack        []int
	pendingTokens            []antlr.Token
	previousPendingTokenType int
	lastNonHiddenType        int
	curToken                 antlr.Token
	ffgToken                 antlr.Token
}

func (l *ScalaLexerBase) initScalaState() {
	l.regionStack = nil
	l.closedFor = false
	l.interpolation = false
	l.braces = 0
	l.blankLine = false
	l.indentLengthStack = nil
	l.pendingTokens = nil
	l.previousPendingTokenType = 0
	l.lastNonHiddenType = 0
	l.curToken = nil
	l.ffgToken = nil
}

func (l *ScalaLexerBase) Reset() {
	l.initScalaState()
	l.BaseLexer.Reset()
}

func (l *ScalaLexerBase) NextToken() antlr.Token {
	l.checkNextToken()
	token := l.pendingTokens[0]
	l.pendingTokens = l.pendingTokens[1:]
	return token
}

func (l *ScalaLexerBase) checkNextToken() {
	if l.previousPendingTokenType == antlr.TokenEOF {
		return
	}
	if len(l.regionStack) == 0 {
		l.regionStack = append(l.regionStack, scalaRegionTopLevel)
		l.indentLengthStack = append(l.indentLengthStack, 0)
		l.setCurrentAndFollowingTokens()
		l.handleStartOfInput()
	} else {
		l.setCurrentAndFollowingTokens()
	}

	tokenType := l.curToken.GetTokenType()
	switch tokenType {
	case ScalaLexerNEWLINE:
		l.handleNewlineToken()
	case ScalaLexerLPAREN, ScalaLexerLBRACKET:
		l.regionStack = append(l.regionStack, scalaRegionInParens)
		l.addPendingToken(l.curToken)
	case ScalaLexerCOMMA:
		l.handleComma()
	case ScalaLexerRPAREN, ScalaLexerRBRACKET:
		for len(l.regionStack) > 0 && l.peekRegion() == scalaRegionIndented {
			l.popIndent()
			l.createAndAddPendingToken(ScalaLexerDEDENT, antlr.TokenDefaultChannel, "<DEDENT>", l.curToken)
		}
		if len(l.regionStack) > 0 && l.peekRegion() == scalaRegionInParens {
			l.regionStack = l.regionStack[:len(l.regionStack)-1]
		}
		l.addPendingToken(l.curToken)
	case ScalaLexerLBRACE:
		region := scalaRegionInBraces
		// The close of a for-enumerator group can introduce an indented body.
		if l.lastNonHiddenType == ScalaLexerFOR {
			region = scalaRegionForBraces
		}
		l.regionStack = append(l.regionStack, region)
		l.addPendingToken(l.curToken)
	case ScalaLexerRBRACE:
		l.insertDedentTokens(0, l.curToken)
		l.closedFor = l.peekRegion() == scalaRegionForBraces
		if l.peekRegion().braced() {
			l.regionStack = l.regionStack[:len(l.regionStack)-1]
		}
		l.addPendingToken(l.curToken)
	case antlr.TokenEOF:
		l.handleEofToken()
	default:
		l.addPendingToken(l.curToken)
	}
}

// StopAfterBlock makes the matching brace the last token of a string
// interpolation. The normal lexer handles comments, nested blocks and
// quotes. Its one-token lookahead must not tokenize the literal suffix.
func (l *ScalaLexerBase) StopAfterBlock() { l.interpolation = true }

func (l *ScalaLexerBase) setCurrentAndFollowingTokens() {
	if l.ffgToken != nil {
		l.curToken = l.ffgToken
	} else {
		l.curToken = l.BaseLexer.NextToken()
	}
	if l.interpolation {
		switch l.curToken.GetTokenType() {
		case ScalaLexerLBRACE:
			l.braces++
		case ScalaLexerRBRACE:
			l.braces--
			if l.braces == 0 {
				end := l.curToken.GetStop()
				l.ffgToken = antlr.NewCommonToken(l.curToken.GetSource(), antlr.TokenEOF, antlr.TokenDefaultChannel, end+1, end)
				return
			}
		}
	}
	if l.curToken.GetTokenType() == antlr.TokenEOF {
		l.ffgToken = l.curToken
	} else {
		l.ffgToken = l.BaseLexer.NextToken()
	}
}

// Only a comma inside an argument list can close the indentation
// region of an argument. In particular, enum cases and val bindings
// separated by commas do not close their enclosing template.
func (l *ScalaLexerBase) handleComma() {
	outer := len(l.regionStack) - 1
	for outer >= 0 && l.regionStack[outer] == scalaRegionIndented {
		outer--
	}
	if outer >= 0 && l.regionStack[outer] == scalaRegionInParens {
		for l.peekRegion() == scalaRegionIndented {
			l.popIndent()
			l.createAndAddPendingToken(ScalaLexerDEDENT, antlr.TokenDefaultChannel, "<DEDENT>", l.curToken)
		}
	}
	// SIP-27 allows the final separator before a closing delimiter on
	// a later line. Preserve the token and source offsets as trivia.
	comma := l.curToken
	previous := l.lastNonHiddenType
	pos := len(l.pendingTokens)
	l.addPendingToken(comma)
	switch previous {
	case ScalaLexerCOMMA, ScalaLexerLPAREN, ScalaLexerLBRACKET, ScalaLexerLBRACE:
		return
	}
	if l.peekRegion() != scalaRegionInParens && l.peekRegion() != scalaRegionInBraces {
		return
	}
	for l.ffgToken.GetTokenType() == ScalaLexerWS || l.ffgToken.GetTokenType() == ScalaLexerNEWLINE {
		l.setCurrentAndFollowingTokens()
		if l.curToken.GetTokenType() == ScalaLexerNEWLINE {
			l.handleNewlineToken()
		} else {
			l.addPendingToken(l.curToken)
		}
	}
	switch l.ffgToken.GetTokenType() {
	case ScalaLexerRPAREN, ScalaLexerRBRACKET, ScalaLexerRBRACE:
		if l.ffgToken.GetLine() > comma.GetLine() {
			l.pendingTokens[pos] = cloneScalaTokenWithChannel(comma, antlr.TokenHiddenChannel)
		}
	}
}

func (l *ScalaLexerBase) handleStartOfInput() {
	for l.curToken.GetTokenType() == ScalaLexerNEWLINE {
		l.hideAndAddPendingToken(l.curToken)
		l.setCurrentAndFollowingTokens()
	}
}

func (l *ScalaLexerBase) leadingInfix() bool {
	if l.ffgToken.GetTokenType() != ScalaLexerOp {
		return false
	}
	i := l.ffgToken.GetStop() + 1
	stream := l.GetInputStream()
	if i >= stream.Size() {
		return false
	}
	c := stream.GetText(i, i)
	return c == " " || c == "\t"
}

func (l *ScalaLexerBase) handleNewlineToken() {
	nlToken := cloneScalaToken(l.curToken)
	blankLine := l.blankLine
	l.blankLine = false
	hasLeadingWS := l.ffgToken.GetTokenType() == ScalaLexerWS
	if hasLeadingWS {
		l.setCurrentAndFollowingTokens()
	}
	if l.ffgToken.GetTokenType() == ScalaLexerNEWLINE {
		l.blankLine = true
		l.hideAndAddPendingToken(nlToken)
		if hasLeadingWS {
			l.hideAndAddPendingToken(l.curToken)
		}
		return
	}

	top := l.peekRegion()
	newIndent := 0
	if l.ffgToken.GetTokenType() == antlr.TokenEOF {
		newIndent = 0
	} else if hasLeadingWS {
		newIndent = scalaIndentLength(l.curToken.GetText())
	}
	next := l.ffgToken.GetTokenType()
	// A leading infix operator continues the previous expression even
	// in braces, where a newline usually separates statements.
	infix := !blankLine && scalaCanEndStat(l.lastNonHiddenType) && l.leadingInfix()
	continued := next == ScalaLexerDOT || infix
	curIndent := 0
	depth := len(l.indentLengthStack)
	if depth > 0 {
		curIndent = l.indentLengthStack[depth-1]
	}

	// A leading operator may outdent inside an expression, but not past
	// the enclosing region. It needs whitespace before its operand.
	if top == scalaRegionIndented && newIndent < curIndent && depth >= 2 &&
		newIndent > l.indentLengthStack[depth-2] && infix {
		newIndent = curIndent
		continued = true
	}
	afterParams := l.lastNonHiddenType == ScalaLexerRPAREN && top != scalaRegionInParens &&
		!top.braced() && next != ScalaLexerEXTENDS && next != ScalaLexerWITH
	afterFor := l.lastNonHiddenType == ScalaLexerRBRACE && l.closedFor
	closing := next == ScalaLexerRBRACE || next == ScalaLexerRPAREN || next == ScalaLexerRBRACKET
	willIndent := newIndent > curIndent && !continued && !closing &&
		(scalaCanStartIndent(l.lastNonHiddenType) || afterParams || afterFor)

	// Indentation between statements in braces is insignificant.
	boundary := !continued && scalaCanStartStat(next) && !scalaIsStatContinuation(next)
	surfaceNewline := false
	if newIndent >= curIndent && !willIndent && top != scalaRegionInParens && boundary {
		switch {
		case top.braced():
			surfaceNewline = scalaCanEndStat(l.lastNonHiddenType)
		case newIndent > curIndent:
			surfaceNewline = top == scalaRegionTopLevel && l.lastNonHiddenType == ScalaLexerRBRACE
		default:
			surfaceNewline = next != antlr.TokenEOF && next != ScalaLexerRBRACE && scalaCanEndStat(l.lastNonHiddenType)
		}
	}

	if surfaceNewline {
		l.addPendingToken(nlToken)
	} else {
		l.hideAndAddPendingToken(nlToken)
	}
	if hasLeadingWS {
		l.hideAndAddPendingToken(l.curToken)
	}

	if newIndent < curIndent {
		l.insertDedentTokens(newIndent, l.ffgToken)
		newTop := l.peekRegion()
		if newTop != scalaRegionInParens && boundary && next != antlr.TokenEOF &&
			next != ScalaLexerRBRACE && scalaCanEndStat(l.lastNonHiddenType) {
			l.addPendingToken(cloneScalaToken(nlToken))
		}
	} else if willIndent {
		l.indentLengthStack = append(l.indentLengthStack, newIndent)
		l.regionStack = append(l.regionStack, scalaRegionIndented)
		l.createAndAddPendingToken(ScalaLexerINDENT, antlr.TokenDefaultChannel, "<INDENT>", l.ffgToken)
	}
}

func (l *ScalaLexerBase) insertDedentTokens(newIndent int, anchor antlr.Token) {
	for len(l.regionStack) > 0 && l.peekRegion() == scalaRegionIndented {
		if l.indentLengthStack[len(l.indentLengthStack)-1] <= newIndent {
			break
		}
		l.popIndent()
		l.createAndAddPendingToken(ScalaLexerDEDENT, antlr.TokenDefaultChannel, "<DEDENT>", anchor)
	}
}

func (l *ScalaLexerBase) handleEofToken() {
	for len(l.regionStack) > 0 && l.peekRegion() == scalaRegionIndented {
		l.popIndent()
		l.createAndAddPendingToken(ScalaLexerDEDENT, antlr.TokenDefaultChannel, "<DEDENT>", l.curToken)
	}
	l.addPendingToken(l.curToken)
}

func (l *ScalaLexerBase) peekRegion() scalaRegion {
	if len(l.regionStack) == 0 {
		return scalaRegionTopLevel
	}
	return l.regionStack[len(l.regionStack)-1]
}

func (l *ScalaLexerBase) popIndent() {
	if len(l.indentLengthStack) > 0 {
		l.indentLengthStack = l.indentLengthStack[:len(l.indentLengthStack)-1]
	}
	if len(l.regionStack) > 0 {
		l.regionStack = l.regionStack[:len(l.regionStack)-1]
	}
}

func (l *ScalaLexerBase) addPendingToken(token antlr.Token) {
	l.previousPendingTokenType = token.GetTokenType()
	if token.GetChannel() == antlr.TokenDefaultChannel {
		l.lastNonHiddenType = token.GetTokenType()
	}
	l.pendingTokens = append(l.pendingTokens, token)
}

func (l *ScalaLexerBase) hideAndAddPendingToken(token antlr.Token) {
	l.addPendingToken(cloneScalaTokenWithChannel(token, antlr.TokenHiddenChannel))
}

func (l *ScalaLexerBase) createAndAddPendingToken(tokenType, channel int, text string, anchor antlr.Token) {
	token := antlr.NewCommonToken(anchor.GetSource(), tokenType, channel, anchor.GetStart(), anchor.GetStart()-1)
	token.SetText(text)
	l.addPendingToken(token)
}

func cloneScalaToken(token antlr.Token) *antlr.CommonToken {
	return cloneScalaTokenWithChannel(token, token.GetChannel())
}

func cloneScalaTokenWithChannel(token antlr.Token, channel int) *antlr.CommonToken {
	clone := antlr.NewCommonToken(token.GetSource(), token.GetTokenType(), channel, token.GetStart(), token.GetStop())
	clone.SetText(token.GetText())
	return clone
}

func scalaIndentLength(text string) int {
	length := 0
	for _, c := range text {
		switch c {
		case ' ':
			length++
		case '\t':
			length = (length/8 + 1) * 8
		case '\f':
			length = 0
		}
	}
	return length
}

func scalaCanEndStat(tokenType int) bool {
	switch tokenType {
	case ScalaLexerId, ScalaLexerVarid, ScalaLexerBacktickId, ScalaLexerOp,
		ScalaLexerIntegerLiteral, ScalaLexerFloatingPointLiteral, ScalaLexerBooleanLiteral,
		ScalaLexerCharacterLiteral, ScalaLexerStringLiteral, ScalaLexerInterpolatedStringLiteral,
		ScalaLexerSymbolLiteral, ScalaLexerNullLiteral, ScalaLexerQuoteId, ScalaLexerUSCORE,
		ScalaLexerTHIS, ScalaLexerSUPER, ScalaLexerRETURN, ScalaLexerTYPE, ScalaLexerGIVEN,
		ScalaLexerRPAREN, ScalaLexerRBRACE, ScalaLexerRBRACKET, ScalaLexerDEDENT,
		ScalaLexerNEWLINE, ScalaLexerIF, ScalaLexerWHILE, ScalaLexerFOR, ScalaLexerMATCH,
		ScalaLexerTRY, ScalaLexerVAL, ScalaLexerNEW, ScalaLexerEXTENSION, ScalaLexerEND:
		return true
	default:
		return false
	}
}

func scalaIsStatContinuation(tokenType int) bool {
	switch tokenType {
	case ScalaLexerTHEN, ScalaLexerELSE, ScalaLexerDO, ScalaLexerCATCH,
		ScalaLexerFINALLY, ScalaLexerYIELD, ScalaLexerMATCH:
		return true
	default:
		return false
	}
}

func scalaCanStartStat(tokenType int) bool {
	switch tokenType {
	case ScalaLexerId, ScalaLexerVarid, ScalaLexerBacktickId, ScalaLexerOp,
		ScalaLexerIntegerLiteral, ScalaLexerFloatingPointLiteral, ScalaLexerBooleanLiteral,
		ScalaLexerCharacterLiteral, ScalaLexerStringLiteral, ScalaLexerInterpolatedStringLiteral,
		ScalaLexerSymbolLiteral, ScalaLexerNullLiteral, ScalaLexerQuoteId, ScalaLexerUSCORE,
		ScalaLexerTHIS, ScalaLexerSUPER, ScalaLexerNEW, ScalaLexerRETURN, ScalaLexerTHROW,
		ScalaLexerIF, ScalaLexerWHILE, ScalaLexerFOR, ScalaLexerTRY, ScalaLexerLBRACE,
		ScalaLexerLPAREN, ScalaLexerLBRACKET, ScalaLexerQUOTE, ScalaLexerINDENT, ScalaLexerAT,
		ScalaLexerCASE, ScalaLexerEND, ScalaLexerDEF, ScalaLexerVAL, ScalaLexerVAR, ScalaLexerTYPE,
		ScalaLexerGIVEN, ScalaLexerABSTRACT, ScalaLexerFINAL, ScalaLexerPRIVATE, ScalaLexerPROTECTED,
		ScalaLexerOVERRIDE, ScalaLexerSEALED, ScalaLexerCLASS, ScalaLexerTRAIT, ScalaLexerOBJECT,
		ScalaLexerENUM, ScalaLexerIMPORT, ScalaLexerEXPORT, ScalaLexerPACKAGE, ScalaLexerINLINE,
		ScalaLexerLAZY, ScalaLexerIMPLICIT, ScalaLexerEXTENSION, ScalaLexerOPEN, ScalaLexerINFIX,
		ScalaLexerTRANSPARENT, ScalaLexerOPAQUE, ScalaLexerAS, ScalaLexerDERIVES, ScalaLexerUSING:
		return true
	default:
		return false
	}
}

func scalaCanStartIndent(tokenType int) bool {
	switch tokenType {
	case ScalaLexerTHEN, ScalaLexerELSE, ScalaLexerDO, ScalaLexerCATCH, ScalaLexerFINALLY,
		ScalaLexerYIELD, ScalaLexerMATCH, ScalaLexerCOLON, ScalaLexerWITH, ScalaLexerASSIGN,
		ScalaLexerARROW, ScalaLexerCTXARROW, ScalaLexerLARROW, ScalaLexerWHILE, ScalaLexerTRY,
		ScalaLexerFOR, ScalaLexerIF, ScalaLexerTHROW, ScalaLexerRETURN:
		return true
	default:
		return false
	}
}
