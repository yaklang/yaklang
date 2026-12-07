package csharpparser

import "github.com/yaklang/antlr/v4"

func GetCSharpParserSerializedATN() []int32 {
	// Use the generated sync.Once wrapper. Calling the raw initializer races
	// when project parsing creates multiple AST workers concurrently.
	CSharpParserInit()
	return CSharpParserParserStaticData.serializedATN
}

// GetCSharpParserATN returns the grammar's shared, initialized ATN.
func GetCSharpParserATN() *antlr.ATN {
	// Use the generated sync.Once wrapper. Calling the raw initializer races
	// when project parsing creates multiple AST workers concurrently.
	CSharpParserInit()
	return CSharpParserParserStaticData.atn
}

func GetCSharpLexerSerializedATN() []int32 {
	CSharpLexerInit()
	return CSharpLexerLexerStaticData.serializedATN
}

// GetCSharpLexerATN returns the grammar's shared, initialized ATN.
func GetCSharpLexerATN() *antlr.ATN {
	CSharpLexerInit()
	return CSharpLexerLexerStaticData.atn
}

func (l *CSharpLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *CSharpParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// ReleaseParseState drops parser-owned input and symbols after parsing.
func (p *CSharpParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	p.Interpreter = nil
	p.symTable = nil
	p.pendingVarType = ""
}
