package rparser

import "github.com/yaklang/antlr/v4"

func GetRLexerSerializedATN() []int32 {
	RLexerInit()
	return RLexerLexerStaticData.serializedATN
}

func GetRLexerATN() *antlr.ATN {
	RLexerInit()
	return RLexerLexerStaticData.atn
}

func GetRParserSerializedATN() []int32 {
	RParserInit()
	return RParserStaticData.serializedATN
}

func GetRParserATN() *antlr.ATN {
	RParserInit()
	return RParserStaticData.atn
}

func (l *RLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *RParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

func (p *RParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
