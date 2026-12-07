package phpparser

import "github.com/yaklang/antlr/v4"

func GetPHPParserSerializedATN() []int32 {
	PHPParserInit()
	return PHPParserParserStaticData.serializedATN
}

// GetPHPParserATN returns the grammar's shared, initialized ATN.
func GetPHPParserATN() *antlr.ATN {
	PHPParserInit()
	return PHPParserParserStaticData.atn
}

func GetPHPLexerSerializedATN() []int32 {
	PHPLexerInit()
	return PHPLexerLexerStaticData.serializedATN
}

// GetPHPLexerATN returns the grammar's shared, initialized ATN.
func GetPHPLexerATN() *antlr.ATN {
	PHPLexerInit()
	return PHPLexerLexerStaticData.atn
}

func (l *PHPLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	// do nothing, just to override the method
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *PHPParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	// do nothing, just to override the method
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// ReleaseParseState drops parser-owned input after the tree has been built.
// Tokens in the tree still carry their source and position information.
func (p *PHPParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
