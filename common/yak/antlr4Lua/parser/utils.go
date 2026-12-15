package parser

import "github.com/yaklang/antlr/v4"

func GetLuaLexerSerializedATN() []int32 {
	LuaLexerInit()
	return LuaLexerLexerStaticData.serializedATN
}

// GetLuaLexerATN returns the grammar's shared, initialized ATN.
func GetLuaLexerATN() *antlr.ATN {
	LuaLexerInit()
	return LuaLexerLexerStaticData.atn
}

func GetLuaParserSerializedATN() []int32 {
	LuaParserInit()
	return LuaParserParserStaticData.serializedATN
}

// GetLuaParserATN returns the grammar's shared, initialized ATN.
func GetLuaParserATN() *antlr.ATN {
	LuaParserInit()
	return LuaParserParserStaticData.atn
}

func (l *LuaLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *LuaParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// ReleaseParseState drops parser-owned input after the tree has been built.
// Tokens in the tree still carry their source and position information.
func (p *LuaParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}

func (l *LuaLexer) startsLineComment() bool {
	input := l.GetInputStream()
	if input.LA(1) != '[' {
		return true
	}
	i := 2
	for input.LA(i) == '=' {
		i++
	}
	return input.LA(i) != '['
}
