package objcparser

import "github.com/yaklang/antlr/v4"

// GetObjCLexerATN returns the lexer grammar's shared, initialized ATN.
func GetObjCLexerATN() *antlr.ATN {
	ObjCLexerInit()
	return ObjCLexerLexerStaticData.atn
}

// GetObjCParserSerializedATN returns the parser ATN for the shared ANTLR cache.
func GetObjCParserSerializedATN() []int32 {
	ObjCParserInit()
	return ObjCParserParserStaticData.serializedATN
}

// GetObjCParserATN returns the parser grammar's shared, initialized ATN.
func GetObjCParserATN() *antlr.ATN {
	ObjCParserInit()
	return ObjCParserParserStaticData.atn
}

func (l *ObjCLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *ObjCParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// ReleaseParseState drops parser-owned input after the tree has been built.
// Tokens in the tree still carry their source and position information.
func (p *ObjCParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
