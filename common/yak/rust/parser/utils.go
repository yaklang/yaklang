package rustparser

import "github.com/yaklang/antlr/v4"

func GetRustLexerSerializedATN() []int32 {
	RustLexerInit()
	return RustLexerLexerStaticData.serializedATN
}

// GetRustLexerATN returns the grammar's shared, initialized ATN.
func GetRustLexerATN() *antlr.ATN {
	RustLexerInit()
	return RustLexerLexerStaticData.atn
}

func GetRustParserSerializedATN() []int32 {
	RustParserInit()
	return RustParserParserStaticData.serializedATN
}

// GetRustParserATN returns the grammar's shared, initialized ATN.
func GetRustParserATN() *antlr.ATN {
	RustParserInit()
	return RustParserParserStaticData.atn
}

func (l *RustLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *RustParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// ReleaseParseState drops parser-owned input after the tree has been built.
// Tokens in the tree still carry their source and position information.
func (p *RustParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
