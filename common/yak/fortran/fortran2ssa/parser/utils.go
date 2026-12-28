package fortranparser

import "github.com/yaklang/antlr/v4"

func GetFortranLexerSerializedATN() []int32 {
	FortranLexerInit()
	return FortranLexerLexerStaticData.serializedATN
}

func GetFortranLexerATN() *antlr.ATN {
	FortranLexerInit()
	return FortranLexerLexerStaticData.atn
}

func GetFortranParserSerializedATN() []int32 {
	FortranParserInit()
	return FortranParserStaticData.serializedATN
}

func GetFortranParserATN() *antlr.ATN {
	FortranParserInit()
	return FortranParserStaticData.atn
}

func (l *FortranLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *FortranParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

func (p *FortranParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
