package erlangparser

import "github.com/yaklang/antlr/v4"

func GetErlangLexerSerializedATN() []int32 {
	ErlangLexerInit()
	return ErlangLexerLexerStaticData.serializedATN
}

func GetErlangLexerATN() *antlr.ATN {
	ErlangLexerInit()
	return ErlangLexerLexerStaticData.atn
}

func GetErlangParserSerializedATN() []int32 {
	ErlangParserInit()
	return ErlangParserStaticData.serializedATN
}

func GetErlangParserATN() *antlr.ATN {
	ErlangParserInit()
	return ErlangParserStaticData.atn
}

func (l *ErlangLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *ErlangParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

func (p *ErlangParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
