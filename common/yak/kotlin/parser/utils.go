package kotlinparser

import "github.com/yaklang/antlr/v4"

func GetKotlinLexerSerializedATN() []int32 {
	KotlinLexerInit()
	return KotlinLexerLexerStaticData.serializedATN
}

// GetKotlinLexerATN returns the grammar's shared, initialized ATN.
func GetKotlinLexerATN() *antlr.ATN {
	KotlinLexerInit()
	return KotlinLexerLexerStaticData.atn
}

func GetKotlinParserSerializedATN() []int32 {
	KotlinParserInit()
	return KotlinParserParserStaticData.serializedATN
}

// GetKotlinParserATN returns the grammar's shared, initialized ATN.
func GetKotlinParserATN() *antlr.ATN {
	KotlinParserInit()
	return KotlinParserParserStaticData.atn
}

func (l *KotlinLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *KotlinParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// ReleaseParseState drops parser-owned input after the tree has been built.
// Tokens in the tree still carry their source and position information.
func (p *KotlinParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
