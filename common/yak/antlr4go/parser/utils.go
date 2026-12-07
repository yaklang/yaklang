package gol

import "github.com/yaklang/antlr/v4"

func GetGoParserSerializedATN() []int32 {
	GoParserInit()
	return GoParserParserStaticData.serializedATN
}

// GetGoParserATN returns the grammar's shared, initialized ATN.
func GetGoParserATN() *antlr.ATN {
	GoParserInit()
	return GoParserParserStaticData.atn
}

func GetGoLexerSerializedATN() []int32 {
	GoLexerInit()
	return GoLexerLexerStaticData.serializedATN
}

// GetGoLexerATN returns the grammar's shared, initialized ATN.
func GetGoLexerATN() *antlr.ATN {
	GoLexerInit()
	return GoLexerLexerStaticData.atn
}

func (l *GoLexer) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	// do nothing, just to override the method
	l.Interpreter = antlr.NewLexerATNSimulator(l, atn, decisionToDFA, predictionContextCache)
}

func (p *GoParser) SetInterpreter(atn *antlr.ATN, decisionToDFA []*antlr.DFA, predictionContextCache *antlr.PredictionContextCache) {
	// do nothing, just to override the method
	p.Interpreter = antlr.NewParserATNSimulator(p, atn, decisionToDFA, predictionContextCache)
}

// ReleaseParseState drops parser-owned input after the tree has been built.
// Tokens in the tree still carry their source and position information.
func (p *GoParser) ReleaseParseState() {
	p.SetTokenStream(nil)
	p.SetError(nil)
	p.RemoveErrorListeners()
	listeners := p.GetParseListeners()
	for i := len(listeners) - 1; i >= 0; i-- {
		p.RemoveParseListener(listeners[i])
	}
	p.Interpreter = nil
}

func IdentifierName(id IIdentifierContext) string {
	if id == nil {
		return ""
	}
	return id.GetText()
}

func IdentifierListNames(list *IdentifierListContext) []string {
	if list == nil {
		return nil
	}
	ids := list.AllIdentifier()
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, IdentifierName(id))
	}
	return names
}
