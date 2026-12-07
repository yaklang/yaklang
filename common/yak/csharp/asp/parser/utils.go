package aspparser

import "github.com/yaklang/antlr/v4"

func GetASPParserSerializedATN() []int32 {
	ASPParserInit()
	return ASPParserParserStaticData.serializedATN
}

// GetASPParserATN returns the grammar's shared, initialized ATN.
func GetASPParserATN() *antlr.ATN {
	ASPParserInit()
	return ASPParserParserStaticData.atn
}

func GetASPLexerSerializedATN() []int32 {
	ASPLexerInit()
	return ASPLexerLexerStaticData.serializedATN
}

// GetASPLexerATN returns the grammar's shared, initialized ATN.
func GetASPLexerATN() *antlr.ATN {
	ASPLexerInit()
	return ASPLexerLexerStaticData.atn
}

func (l *ASPLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *ASPParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}
