package cppparser

import "github.com/yaklang/antlr/v4"

// GetCPPLexerSerializedATN returns the lexer ATN for the shared ANTLR cache.
func GetCPPLexerSerializedATN() []int32 {
	CPPLexerInit()
	return CPPLexerLexerStaticData.serializedATN
}

// GetCPPLexerATN returns the grammar's shared, initialized ATN.
func GetCPPLexerATN() *antlr.ATN {
	CPPLexerInit()
	return CPPLexerLexerStaticData.atn
}

// GetCPPParserSerializedATN returns the parser ATN for the shared ANTLR cache.
func GetCPPParserSerializedATN() []int32 {
	CPPParserInit()
	return CPPParserParserStaticData.serializedATN
}

// GetCPPParserATN returns the grammar's shared, initialized ATN.
func GetCPPParserATN() *antlr.ATN {
	CPPParserInit()
	return CPPParserParserStaticData.atn
}

func (l *CPPLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *CPPParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// ReleaseParseState drops parser-owned input after the tree has been built.
// Tokens in the tree still carry their source and position information.
func (p *CPPParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
