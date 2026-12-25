package swiftparser

import "github.com/yaklang/antlr/v4"

// GetSwiftLexerSerializedATN returns the lexer grammar serialized ATN.
func GetSwiftLexerSerializedATN() []int32 {
	SwiftLexerInit()
	return SwiftLexerLexerStaticData.serializedATN
}

// GetSwiftLexerATN returns the lexer grammar's shared, initialized ATN.
func GetSwiftLexerATN() *antlr.ATN {
	SwiftLexerInit()
	return SwiftLexerLexerStaticData.atn
}

// GetSwiftParserSerializedATN returns the parser grammar serialized ATN.
func GetSwiftParserSerializedATN() []int32 {
	SwiftParserInit()
	return SwiftParserParserStaticData.serializedATN
}

// GetSwiftParserATN returns the parser grammar's shared, initialized ATN.
func GetSwiftParserATN() *antlr.ATN {
	SwiftParserInit()
	return SwiftParserParserStaticData.atn
}

func (l *SwiftLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *SwiftParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// ReleaseParseState drops parser-owned input after the tree has been built.
// Tokens in the tree still carry their source and position information.
func (p *SwiftParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
