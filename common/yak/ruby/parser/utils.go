package rubyparser

import "github.com/yaklang/antlr/v4"

func GetRubyLexerSerializedATN() []int32 {
	RubyLexerInit()
	return RubyLexerLexerStaticData.serializedATN
}

func GetRubyLexerATN() *antlr.ATN {
	RubyLexerInit()
	return RubyLexerLexerStaticData.atn
}

func GetRubyParserSerializedATN() []int32 {
	RubyParserInit()
	return RubyParserParserStaticData.serializedATN
}

func GetRubyParserATN() *antlr.ATN {
	RubyParserInit()
	return RubyParserParserStaticData.atn
}

func (l *RubyLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *RubyParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

func (p *RubyParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
