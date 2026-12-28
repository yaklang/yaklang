package perlparser

import "github.com/yaklang/antlr/v4"

func GetPerlLexerSerializedATN() []int32 {
	PerlLexerInit()
	return PerlLexerLexerStaticData.serializedATN
}

func GetPerlLexerATN() *antlr.ATN {
	PerlLexerInit()
	return PerlLexerLexerStaticData.atn
}

func GetPerlParserSerializedATN() []int32 {
	PerlParserInit()
	return PerlParserStaticData.serializedATN
}

func GetPerlParserATN() *antlr.ATN {
	PerlParserInit()
	return PerlParserStaticData.atn
}

func (l *PerlLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *PerlParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// Let the full-context parser disambiguate brace and list expressions before
// invoking token insertion/deletion. Statement recovery is part of the grammar.
func (*PerlParser) SupportsFastLL() bool { return true }

func (p *PerlParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}
