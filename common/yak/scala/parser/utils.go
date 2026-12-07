package scalaparser

import "github.com/yaklang/antlr/v4"

func GetScalaLexerSerializedATN() []int32 {
	ScalaLexerInit()
	return ScalaLexerLexerStaticData.serializedATN
}

// GetScalaLexerATN returns the grammar's shared, initialized ATN.
func GetScalaLexerATN() *antlr.ATN {
	ScalaLexerInit()
	return ScalaLexerLexerStaticData.atn
}

func GetScalaParserSerializedATN() []int32 {
	ScalaParserInit()
	return ScalaParserParserStaticData.serializedATN
}

// GetScalaParserATN returns the grammar's shared, initialized ATN.
func GetScalaParserATN() *antlr.ATN {
	ScalaParserInit()
	return ScalaParserParserStaticData.atn
}

func (l *ScalaLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *ScalaParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// ReleaseParseState drops parser-owned input after the tree has been built.
// Tokens in the tree still carry their source and position information.
func (p *ScalaParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
