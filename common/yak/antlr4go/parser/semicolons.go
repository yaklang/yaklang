package gol

import (
	"strings"
	"unicode/utf8"

	"github.com/yaklang/antlr/v4"
)

// BaseLexer defaults to calling its own NextToken in GetAllTokens.
func (l *GoLexer) GetAllTokens() []antlr.Token {
	l.Virt = l
	return l.BaseLexer.GetAllTokens()
}

func (l *GoLexer) Reset() {
	l.insertSemi, l.pendingSemi = false, nil
	l.BaseLexer.Reset()
}

func (l *GoLexer) SetInputStream(input antlr.CharStream) {
	l.insertSemi, l.pendingSemi = false, nil
	l.BaseLexer.SetInputStream(input)
}

// NextToken emits EOS only after a token that can end a statement.
// Newlines after an operator, keyword or explicit semicolon are whitespace.
// The source file rule also permits a final declaration ending at EOF.
func (l *GoLexer) NextToken() antlr.Token {
	if l.pendingSemi != nil {
		tok := l.pendingSemi
		l.pendingSemi = nil
		return tok
	}
	for {
		tok := l.BaseLexer.NextToken()
		switch tok.GetTokenType() {
		case GoLexerCOMMENT:
			// Keep comments on their original channel. A multiline comment
			// additionally acts like a newline at the first LF.
			if l.insertSemi {
				text := tok.GetText()
				if at := strings.IndexByte(text, '\n'); at >= 0 {
					offset := utf8.RuneCountInString(text[:at])
					start := tok.GetStart() + offset
					l.pendingSemi = l.GetTokenFactory().Create(tok.GetSource(), GoLexerEOS, "\n", antlr.TokenDefaultChannel, start, start, tok.GetLine(), tok.GetColumn()+offset)
					l.insertSemi = false
				}
			}
		case GoLexerLINE_COMMENT:
		case GoLexerEOS:
			if !l.insertSemi {
				continue
			}
			l.insertSemi = false
		default:
			l.insertSemi = canEndStatement(tok.GetTokenType())
		}
		return tok
	}
}

func canEndStatement(t int) bool {
	switch t {
	case GoLexerIDENTIFIER, GoLexerNIL_LIT,
		GoLexerDECIMAL_LIT, GoLexerBINARY_LIT, GoLexerOCTAL_LIT, GoLexerHEX_LIT, GoLexerFLOAT_LIT, GoLexerIMAGINARY_LIT,
		GoLexerRAW_CHAR_LIT, GoLexerRAW_STRING_LIT, GoLexerINTERPRETED_STRING_LIT,
		GoLexerBREAK, GoLexerCONTINUE, GoLexerFALLTHROUGH, GoLexerRETURN,
		GoLexerPLUS_PLUS, GoLexerMINUS_MINUS, GoLexerR_PAREN, GoLexerR_BRACKET, GoLexerR_CURLY:
		return true
	}
	return false
}

// RecoverStatementSeparators identifies the boundaries of statements lost
// during error recovery. Only insert a separator before a discarded token,
// leaving the source and all token positions intact.
func RecoverStatementSeparators(tree *SourceFileContext) func(antlr.TokenSource) antlr.TokenSource {
	stream := tree.GetParser().GetTokenStream()
	if stream == nil {
		return nil
	}
	var positions map[int]struct{}
	var visit func(antlr.Tree)
	visit = func(t antlr.Tree) {
		if n, ok := t.(antlr.ErrorNode); ok {
			tok := n.GetSymbol()
			i := tok.GetTokenIndex()
			if i <= 0 || !canEndStatement(stream.Get(i-1).GetTokenType()) {
				return
			}
			switch tok.GetTokenType() {
			case GoLexerIDENTIFIER, GoLexerRETURN, GoLexerBREAK, GoLexerCONTINUE, GoLexerIF, GoLexerFOR, GoLexerSWITCH, GoLexerSELECT, GoLexerDEFER, GoLexerGO, GoLexerGOTO, GoLexerVAR, GoLexerCONST:
				if positions == nil {
					positions = make(map[int]struct{})
				}
				positions[tok.GetStart()] = struct{}{}
			}
			return
		}
		for _, ch := range t.GetChildren() {
			visit(ch)
		}
	}
	visit(tree)
	if len(positions) == 0 {
		return nil
	}
	return func(src antlr.TokenSource) antlr.TokenSource {
		return &recoveredSeparators{TokenSource: src, positions: positions}
	}
}

type recoveredSeparators struct {
	antlr.TokenSource
	positions map[int]struct{}
	pending   antlr.Token
}

func (s *recoveredSeparators) NextToken() antlr.Token {
	if t := s.pending; t != nil {
		s.pending = nil
		return t
	}
	t := s.TokenSource.NextToken()
	if _, ok := s.positions[t.GetStart()]; !ok {
		return t
	}
	s.pending = t
	return s.GetTokenFactory().Create(t.GetSource(), GoLexerSEMI, ";", antlr.TokenDefaultChannel, t.GetStart(), t.GetStart()-1, t.GetLine(), t.GetColumn())
}
