package c

import "github.com/yaklang/antlr/v4"

func GetParserSerializedATN() []int32 {
	staticData := &CParserParserStaticData
	staticData.once.Do(cparserParserInit)
	return staticData.serializedATN
}

// GetParserATN returns the grammar's shared, initialized ATN.
func GetParserATN() *antlr.ATN {
	staticData := &CParserParserStaticData
	staticData.once.Do(cparserParserInit)
	return staticData.atn
}

func GetLexerSerializedATN() []int32 {
	staticData := &CLexerLexerStaticData
	staticData.once.Do(clexerLexerInit)
	return staticData.serializedATN
}

// GetLexerATN returns the grammar's shared, initialized ATN.
func GetLexerATN() *antlr.ATN {
	staticData := &CLexerLexerStaticData
	staticData.once.Do(clexerLexerInit)
	return staticData.atn
}

func (l *CLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	// do nothing, just to override the method
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *CParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	// do nothing, just to override the method
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// ReleaseParseState drops parser-owned input after the tree has been built.
// Tokens in the tree still carry their source and position information.
func (p *CParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	p.Interpreter = nil
}
